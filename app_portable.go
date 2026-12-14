package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"cryptodesk/internal/portable"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

type PortableWorkspaceImportSelection struct {
	Token            string `json:"token"`
	Filename         string `json:"filename"`
	PasswordRequired bool   `json:"passwordRequired"`
}

type PortableWorkspaceImportResult struct {
	Imported        bool `json:"imported"`
	RestartRequired bool `json:"restartRequired"`
}

// Only opaque, random selection tokens cross the webview boundary. Imported
// documents cannot choose filesystem destinations or invoke a path-based API.
type portableImportFile struct {
	token            string
	path             string
	passwordRequired bool
}

// Per-instance dialog injection keeps the production facade testable without
// a desktop and without global hooks shared by parallel tests.
type portableWorkspaceDialogs struct {
	open    func(context.Context, runtime.OpenDialogOptions) (string, error)
	save    func(context.Context, runtime.SaveDialogOptions) (string, error)
	confirm func(context.Context, runtime.MessageDialogOptions) (string, error)
}

func (a *App) workspaceDialogs() portableWorkspaceDialogs {
	if a.portableDialogs != nil {
		return *a.portableDialogs
	}
	return portableWorkspaceDialogs{
		open: runtime.OpenFileDialog, save: runtime.SaveFileDialog,
		confirm: runtime.MessageDialog,
	}
}

func (a *App) portableContext() context.Context {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.ctx != nil {
		return a.ctx
	}
	return context.Background()
}

func (a *App) GetPortableWorkspaceEstimate(includeData bool) (portable.SizeEstimate, error) {
	if err := a.awaitBootstrap(false); err != nil {
		return portable.SizeEstimate{}, err
	}
	a.portableMu.Lock()
	defer a.portableMu.Unlock()
	workspace, err := a.store.Export()
	if err != nil {
		return portable.SizeEstimate{}, errors.New("Could not read the saved workspace. Save your changes and try again.")
	}
	estimate, err := portable.Estimate(a.portableContext(), a.store.Directory(), workspace, includeData)
	if err != nil {
		return portable.SizeEstimate{}, errors.New("Could not estimate workspace size. Check that saved data folders are accessible.")
	}
	return estimate, nil
}

// The frontend flushes workspace and settings saves before invoking this method.
// Credentials stay in Go: only the password and include-data choice arrive from
// the webview; no credential payload is returned to it.
func (a *App) ExportPortableWorkspace(password string, includeData bool) (string, error) {
	if err := a.awaitBootstrap(false); err != nil {
		return "", err
	}
	if utf8.RuneCountInString(password) < 8 || len(password) > 1024 || !utf8.ValidString(password) || strings.TrimSpace(password) == "" {
		return "", errors.New("Choose a password with at least 8 characters.")
	}
	a.portableMu.Lock()
	defer a.portableMu.Unlock()
	workspace, err := a.store.Export()
	if err != nil {
		return "", errors.New("Could not read the saved workspace. Save your changes and try again.")
	}
	ctx := a.portableContext()
	path, err := a.workspaceDialogs().save(ctx, runtime.SaveDialogOptions{
		Title: "Export encrypted CryptoDesk workspace", DefaultFilename: "cryptodesk-workspace.zip",
		Filters: []runtime.FileFilter{{DisplayName: "Password-protected workspace ZIP", Pattern: "*.zip"}},
	})
	if err != nil {
		return "", errors.New("Could not open the export file dialog. Try again.")
	}
	if path == "" {
		return "", nil
	}
	if !strings.EqualFold(filepath.Ext(path), ".zip") {
		return "", errors.New("Choose a filename ending in .zip.")
	}
	if err = portable.Export(ctx, a.store.Directory(), workspace, path, password, includeData); err != nil {
		return "", errors.New("Could not export workspace. Check the destination and saved data folders.")
	}
	return path, nil
}

func (a *App) ChoosePortableWorkspaceImport() (PortableWorkspaceImportSelection, error) {
	if err := a.awaitBootstrap(false); err != nil {
		return PortableWorkspaceImportSelection{}, err
	}
	a.portableMu.Lock()
	defer a.portableMu.Unlock()
	a.portableSelected = nil
	path, err := a.workspaceDialogs().open(a.portableContext(), runtime.OpenDialogOptions{
		Title:   "Import CryptoDesk workspace",
		Filters: []runtime.FileFilter{{DisplayName: "Workspace ZIP or legacy JSON", Pattern: "*.zip;*.json"}},
	})
	if err != nil {
		return PortableWorkspaceImportSelection{}, errors.New("Could not open the import file dialog. Try again.")
	}
	if path == "" {
		return PortableWorkspaceImportSelection{}, nil
	}
	inspection, err := portable.Inspect(path)
	if err != nil {
		return PortableWorkspaceImportSelection{}, errors.New("Could not import workspace. The file may be invalid, damaged, or too large.")
	}
	var random [24]byte
	if _, err = rand.Read(random[:]); err != nil {
		return PortableWorkspaceImportSelection{}, errors.New("Could not prepare the import. Try again.")
	}
	token := hex.EncodeToString(random[:])
	a.portableSelected = &portableImportFile{token: token, path: path, passwordRequired: inspection.PasswordRequired}
	return PortableWorkspaceImportSelection{Token: token, Filename: filepath.Base(path), PasswordRequired: inspection.PasswordRequired}, nil
}

func (a *App) CancelPortableWorkspaceImport(token string) {
	a.portableMu.Lock()
	defer a.portableMu.Unlock()
	if a.portableSelected != nil && a.portableSelected.token == token {
		a.portableSelected = nil
	}
}

func (a *App) ImportPortableWorkspace(token, password string) (PortableWorkspaceImportResult, error) {
	if err := a.awaitBootstrap(false); err != nil {
		return PortableWorkspaceImportResult{}, err
	}
	a.portableMu.Lock()
	defer a.portableMu.Unlock()
	selected := a.portableSelected
	if selected == nil || token == "" || token != selected.token {
		return PortableWorkspaceImportResult{}, errors.New("Choose the workspace file again.")
	}
	ctx := a.portableContext()
	prepared, err := portable.PrepareImport(ctx, a.store.Directory(), selected.path, password)
	if err != nil {
		if errors.Is(err, portable.ErrPending) {
			return PortableWorkspaceImportResult{}, portable.ErrPending
		}
		if errors.Is(err, portable.ErrPassword) || errors.Is(err, portable.ErrPasswordRequired) {
			return PortableWorkspaceImportResult{}, errors.New("Incorrect password or damaged archive.")
		}
		return PortableWorkspaceImportResult{}, errors.New("Could not import workspace. The file may be invalid, damaged, or too large.")
	}
	defer prepared.Close()
	preview := prepared.Preview()
	dataDescription := "Downloaded data is not included."
	if preview.IncludesData {
		dataDescription = "Downloaded data is included and will be restored into a new local folder."
	}
	message := fmt.Sprintf("Import %d tabs with %d charts? Saved settings and credentials included in this file will replace their existing values when CryptoDesk restarts. A backup of the current settings will be kept. %s Close and reopen CryptoDesk to apply the import.", preview.Tabs, preview.Charts, dataDescription)
	answer, err := a.workspaceDialogs().confirm(ctx, runtime.MessageDialogOptions{
		Type: runtime.WarningDialog, Title: "Import workspace on restart?", Message: message,
		Buttons: []string{"Cancel", "Import"}, DefaultButton: "Cancel", CancelButton: "Cancel",
	})
	if err != nil {
		return PortableWorkspaceImportResult{}, errors.New("Could not confirm the workspace import. Try again.")
	}
	if answer != "Import" {
		return PortableWorkspaceImportResult{}, nil
	}
	if err = prepared.Commit(); err != nil {
		if errors.Is(err, portable.ErrPending) {
			return PortableWorkspaceImportResult{}, portable.ErrPending
		}
		return PortableWorkspaceImportResult{}, errors.New("Could not save the pending import. Check available disk space and try again.")
	}
	a.portableSelected = nil
	return PortableWorkspaceImportResult{Imported: true, RestartRequired: true}, nil
}
