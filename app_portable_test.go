package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"cryptodesk/internal/domain"
	"cryptodesk/internal/freecryptoapi"
	"cryptodesk/internal/portable"
	"cryptodesk/internal/storage"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

func portableFacade(t *testing.T) *App {
	t.Helper()
	store, err := storage.Open(filepath.Join(t.TempDir(), "workspace.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	loaded, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	return &App{ctx: context.Background(), store: store, revision: loaded.Revision,
		window: loaded.Workspace.Window,
		portableDialogs: &portableWorkspaceDialogs{
			open:    func(context.Context, runtime.OpenDialogOptions) (string, error) { return "", nil },
			save:    func(context.Context, runtime.SaveDialogOptions) (string, error) { return "", nil },
			confirm: func(context.Context, runtime.MessageDialogOptions) (string, error) { return "Cancel", nil },
		},
	}
}

func TestPortableExportRequiresPasswordAndNeverExposesSavedCredentials(t *testing.T) {
	a := portableFacade(t)
	const key = "offline-private-export-test-key"
	if _, err := freecryptoapi.New(a.store.Directory()).Configure(key); err != nil {
		t.Fatal(err)
	}
	dialogs := 0
	path := filepath.Join(t.TempDir(), "workspace.zip")
	a.portableDialogs.save = func(_ context.Context, options runtime.SaveDialogOptions) (string, error) {
		dialogs++
		if options.DefaultFilename != "cryptodesk-workspace.zip" {
			t.Fatal("export did not propose a ZIP archive")
		}
		return path, nil
	}
	for _, password := range []string{"short", "        "} {
		if _, err := a.ExportPortableWorkspace(password, false); err == nil || dialogs != 0 {
			t.Fatal("weak password reached the save dialog", err)
		}
	}
	estimate, err := a.GetPortableWorkspaceEstimate(false)
	if err != nil {
		t.Fatal(err)
	}
	encoded, _ := json.Marshal(estimate)
	if strings.Contains(string(encoded), key) || estimate.SettingsBytes <= 0 || estimate.EstimatedZipBytes <= 0 {
		t.Fatal("size estimate exposed contents or omitted settings")
	}
	saved, err := a.ExportPortableWorkspace("offline-export-password", false)
	if err != nil || saved != path || dialogs != 1 {
		t.Fatal("encrypted export failed", err)
	}
	data, err := os.ReadFile(path)
	if err != nil || len(data) < 4 || string(data[:2]) != "PK" || strings.Contains(string(data), key) {
		t.Fatal("export was not an encrypted ZIP", err)
	}
	inspection, err := portable.Inspect(path)
	if err != nil || !inspection.PasswordRequired {
		t.Fatal("export did not require a password", err)
	}
}

func TestPortableExportRejectsNonZIPDestinationWithoutReplacingWorkspace(t *testing.T) {
	a := portableFacade(t)
	before, err := a.store.Export()
	if err != nil {
		t.Fatal(err)
	}
	a.portableDialogs.save = func(context.Context, runtime.SaveDialogOptions) (string, error) {
		return filepath.Join(a.store.Directory(), "workspace.sqlite"), nil
	}
	if _, err = a.ExportPortableWorkspace("valid-test-password", false); err == nil || err.Error() != "Choose a filename ending in .zip." {
		t.Fatal("export accepted an application database as its destination", err)
	}
	after, err := a.store.Export()
	if err != nil || string(before) != string(after) {
		t.Fatal("rejected export changed the workspace", err)
	}
}

func TestPortableImportTokenPasswordCancelAndRestartLifecycle(t *testing.T) {
	source := portableFacade(t)
	workspace := domain.NewWorkspace()
	workspace.Theme = "dark"
	workspace.Tabs[0].Name = "Portable custom layout"
	encoded, err := json.Marshal(workspace)
	if err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(t.TempDir(), "workspace.zip")
	const password = "offline-import-password"
	if err := portable.Export(context.Background(), source.store.Directory(), encoded, archive, password, false); err != nil {
		t.Fatal(err)
	}
	target := portableFacade(t)
	before, _ := target.store.Export()
	confirmations := 0
	answer := "Cancel"
	target.portableDialogs.open = func(context.Context, runtime.OpenDialogOptions) (string, error) { return archive, nil }
	target.portableDialogs.confirm = func(_ context.Context, options runtime.MessageDialogOptions) (string, error) {
		confirmations++
		if !strings.Contains(options.Message, "restarts") || strings.Contains(options.Message, password) {
			t.Fatal("confirmation omitted restart or exposed the password")
		}
		return answer, nil
	}
	selection, err := target.ChoosePortableWorkspaceImport()
	if err != nil || selection.Token == "" || selection.Filename != "workspace.zip" || !selection.PasswordRequired {
		t.Fatal("native file selection failed", err)
	}
	selectionJSON, _ := json.Marshal(selection)
	if strings.Contains(string(selectionJSON), filepath.Dir(archive)) || strings.Contains(string(selectionJSON), password) {
		t.Fatal("selection leaked a filesystem path or password")
	}
	if _, err = target.ImportPortableWorkspace(archive, password); err == nil {
		t.Fatal("arbitrary path was accepted instead of the native selection token")
	}
	if _, err = target.ImportPortableWorkspace(selection.Token, "wrong-password"); err == nil || err.Error() != "Incorrect password or damaged archive." || confirmations != 0 {
		t.Fatal("wrong password was not rejected before confirmation", err)
	}
	result, err := target.ImportPortableWorkspace(selection.Token, password)
	if err != nil || result.Imported || result.RestartRequired || confirmations != 1 {
		t.Fatal("cancelled native confirmation changed state", result, err)
	}
	after, _ := target.store.Export()
	if string(before) != string(after) {
		t.Fatal("failed or cancelled import changed the live workspace")
	}
	answer = "Import"
	result, err = target.ImportPortableWorkspace(selection.Token, password)
	if err != nil || !result.Imported || !result.RestartRequired || confirmations != 2 {
		t.Fatal("confirmed import was not staged", result, err)
	}
	after, _ = target.store.Export()
	if string(before) != string(after) {
		t.Fatal("staged import changed the running workspace before restart")
	}
	if _, err = target.ImportPortableWorkspace(selection.Token, password); err == nil {
		t.Fatal("consumed import token was reusable")
	}
	if applied, err := portable.ApplyPending(context.Background(), target.store); err != nil || !applied {
		t.Fatal("restart did not apply pending workspace", applied, err)
	}
	loaded, err := target.store.Load()
	if err != nil || loaded.Workspace.Theme != "dark" || loaded.Workspace.Tabs[0].Name != "Portable custom layout" {
		t.Fatal("workspace changed during transfer", err)
	}
	if applied, err := portable.ApplyPending(context.Background(), target.store); err != nil || applied {
		t.Fatal("pending import was applied more than once", applied, err)
	}
}

func TestPortableImportCancellationInvalidatesOnlyMatchingSelection(t *testing.T) {
	a := portableFacade(t)
	workspace, _ := a.store.Export()
	path := filepath.Join(t.TempDir(), "legacy.json")
	if err := os.WriteFile(path, workspace, 0600); err != nil {
		t.Fatal(err)
	}
	a.portableDialogs.open = func(context.Context, runtime.OpenDialogOptions) (string, error) { return path, nil }
	first, err := a.ChoosePortableWorkspaceImport()
	if err != nil || first.PasswordRequired {
		t.Fatal("legacy JSON selection failed", err)
	}
	second, err := a.ChoosePortableWorkspaceImport()
	if err != nil || second.Token == first.Token {
		t.Fatal("file selection reused an old token", err)
	}
	a.CancelPortableWorkspaceImport(first.Token)
	if a.portableSelected == nil || a.portableSelected.token != second.Token {
		t.Fatal("stale cancellation removed the new selection")
	}
	a.CancelPortableWorkspaceImport(second.Token)
	if _, err := a.ImportPortableWorkspace(second.Token, ""); err == nil {
		t.Fatal("cancelled selection remained importable")
	}
}

func TestPortableFacadeSanitizesNativeDialogFailures(t *testing.T) {
	a := portableFacade(t)
	const secret = "private-value-not-for-errors"
	a.portableDialogs.save = func(context.Context, runtime.SaveDialogOptions) (string, error) { return "", errors.New(secret) }
	a.portableDialogs.open = func(context.Context, runtime.OpenDialogOptions) (string, error) { return "", errors.New(secret) }
	if _, err := a.ExportPortableWorkspace("valid-test-password", false); err == nil || strings.Contains(err.Error(), secret) {
		t.Fatal("export leaked native error contents")
	}
	if _, err := a.ChoosePortableWorkspaceImport(); err == nil || strings.Contains(err.Error(), secret) {
		t.Fatal("import leaked native error contents")
	}
}
