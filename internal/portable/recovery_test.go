package portable

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"

	"cryptodesk/internal/domain"
	"cryptodesk/internal/predictions"
	"github.com/yeka/zip"
)

// Archive fixtures deliberately bypass Export's validation to exercise the
// importer against hostile or damaged containers with valid AES passwords.
func fixtureArchive(t *testing.T, files map[string][]byte, roots []root, includesData bool, alter func(*manifest)) string {
	t.Helper()
	filename := filepath.Join(t.TempDir(), "fixture.zip")
	f, err := os.Create(filename)
	if err != nil {
		t.Fatal(err)
	}
	w := zip.NewWriter(f)
	m := manifest{Format: archiveFormat, Version: archiveVersion, CompleteSettings: true, IncludesData: includesData, Roots: roots}
	keys := make([]string, 0, len(files))
	for key := range files {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	buffer := make([]byte, chunkBytes)
	count := 0
	for _, name := range keys {
		item, err := writeFileChunks(context.Background(), w, name, bytes.NewReader(files[name]), testPassword, buffer, &count)
		if err != nil {
			t.Fatal(err)
		}
		m.Files = append(m.Files, item)
	}
	if alter != nil {
		alter(&m)
	}
	data, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	entry, err := w.Encrypt(manifestName, testPassword, zip.AES256Encryption)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = entry.Write(data); err != nil {
		t.Fatal(err)
	}
	if err = w.Close(); err != nil {
		t.Fatal(err)
	}
	if err = f.Close(); err != nil {
		t.Fatal(err)
	}
	return filename
}

func TestCrossOSPathsAreRebasedWithoutTouchingCredentialStrings(t *testing.T) {
	roots := []root{{ID: "screener", Source: `C:\Users\Alex\quotes`}, {ID: "candles", Source: `D:\candles`}, {ID: "models", Source: `D:\models`}, {ID: "snapshots", Source: `C:\Users\Alex\snapshots`}}
	encode := func(value any) []byte {
		data, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	files := map[string][]byte{
		"workspace.json":                     testWorkspace(t, "From another operating system"),
		"settings/screener.json":             encode(map[string]any{"directory": roots[0].Source, "concurrency": 2, "overnightDownloads": false}),
		"settings/candle-storage.json":       encode(map[string]any{"directory": roots[1].Source, "enabled": true}),
		"settings/predictions.json":          encode(map[string]any{"version": 1, "settings": map[string]any{"model": predictions.DefaultModel, "modelDirectory": roots[2].Source}, "selection": map[string]any{"period": "w1", "contextLength": 1024, "horizon": 10}}),
		"settings/comparison-snapshots.json": encode(map[string]any{"version": 1, "directory": roots[3].Source}),
		"settings/dukascopy-jforex.json":     encode(map[string]any{"version": 1, "username": "offline-user", "password": `C:\Users\Alex\quotes\secret`, "environment": "demo"}),
	}
	filename := fixtureArchive(t, files, roots, false, nil)
	target := t.TempDir()
	s := openWorkspace(t, target)
	p := staged(t, target, filename)
	applyTest(t, p, s)
	for _, name := range []string{"screener.json", "candle-storage.json", "comparison-snapshots.json"} {
		value, err := jsonObject(readTest(t, filepath.Join(target, name)))
		if err != nil {
			t.Fatal(err)
		}
		directory, _ := value["directory"].(string)
		if !filepath.IsAbs(directory) || !within(target, directory) || strings.Contains(directory, `C:\`) {
			t.Fatal("foreign path was not portably rebased", name)
		}
	}
	value, _ := jsonObject(readTest(t, filepath.Join(target, "dukascopy-jforex.json")))
	if value["password"] != `C:\Users\Alex\quotes\secret` {
		t.Fatal("path rebasing modified a password")
	}
	prediction, _ := jsonObject(readTest(t, filepath.Join(target, "predictions.json")))
	if !within(target, nestedString(prediction, "settings", "modelDirectory")) {
		t.Fatal("model directory was not rebased")
	}
}

func TestRejectsUnsafeManifestAndInvalidSettingsBeforeCommit(t *testing.T) {
	cases := []struct {
		name    string
		path    string
		content []byte
		alter   func(*manifest)
	}{
		{"traversal", "data/screener/../../escape", []byte("bad"), nil},
		{"absolute", "/outside.txt", []byte("bad"), nil},
		{"windows-traversal", `data/screener/..\outside.txt`, []byte("bad"), nil},
		{"runtime-code", "data/screener/worker.py", []byte("bad"), nil},
		{"unrecognized-setting", "settings/future-provider.json", []byte(`{}`), nil},
		{"invalid-key-type", "settings/freecryptoapi.json", []byte(`{"version":1,"apiKey":23}`), nil},
		{"invalid-strategy", "settings/comparison-view.json", []byte(`{"version":2,"view":{"weeks":4,"assets":[],"strategies":{"strategy":"dual","startMonth":"bogus","universeSize":20,"startingCapital":10000,"portfolioMode":"single","dailyDefense":false}}}`), nil},
		{"future-setting", "settings/freecryptoapi.json", []byte(`{"version":12,"apiKey":"test"}`), nil},
		{"future-archive", "data/screener/quotes.csv", []byte("test"), func(m *manifest) { m.Version++ }},
		{"oversized-file", "data/screener/quotes.csv", []byte("test"), func(m *manifest) { m.Files[0].Size = maxFileBytes + 1 }},
		{"wrong-digest", "data/screener/quotes.csv", []byte("test"), func(m *manifest) { m.Files[0].SHA256 = strings.Repeat("0", 64) }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			files := map[string][]byte{"workspace.json": testWorkspace(t, "Not accepted"), tc.path: tc.content}
			filename := fixtureArchive(t, files, []root{{ID: "screener", Source: "/source/quotes"}}, true, tc.alter)
			target := t.TempDir()
			s := openWorkspace(t, target)
			before, _ := s.Export()
			if p, err := PrepareImport(context.Background(), target, filename, testPassword); err == nil {
				_ = p.Close()
				t.Fatal("unsafe archive was accepted")
			}
			if after, _ := s.Export(); !bytes.Equal(before, after) {
				t.Fatal("invalid import changed profile")
			}
			entries, _ := os.ReadDir(target)
			for _, entry := range entries {
				if strings.HasPrefix(entry.Name(), ".portable-") {
					t.Fatal("invalid import retained a partial staging directory")
				}
			}
		})
	}
	filename := fixtureArchive(t, map[string][]byte{"workspace.json": testWorkspace(t, "Case collision"), "data/screener/Quotes.csv": []byte("a"), "data/screener/quotes.csv": []byte("b")}, []root{{ID: "screener", Source: "/source/quotes"}}, true, nil)
	if p, err := PrepareImport(context.Background(), t.TempDir(), filename, testPassword); err == nil {
		_ = p.Close()
		t.Fatal("case-insensitive duplicate paths were accepted")
	}
}

func TestInterruptedInstallRestoresThenRetriesFromAuthenticatedStaging(t *testing.T) {
	source := t.TempDir()
	writeTest(t, filepath.Join(source, "freecryptoapi.json"), []byte(`{"version":1,"apiKey":"new-key"}`))
	target := t.TempDir()
	s := openWorkspace(t, target)
	original := []byte(`{"version":1,"apiKey":"before-crash"}`)
	writeTest(t, filepath.Join(target, "freecryptoapi.json"), original)
	p := staged(t, target, exported(t, source, testWorkspace(t, "After recovery"), false))
	if err := p.Commit(); err != nil {
		t.Fatal(err)
	}
	ops, err := p.buildInstallation(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for i := range ops {
		if ops[i].Target == "freecryptoapi.json" {
			ops[i].Existed = true
		}
	}
	journal := installJournal{Version: 1, ID: p.id, Operations: ops}
	writeJSONTest(t, filepath.Join(p.directory, "transaction.json"), journal)
	old := filepath.Join(target, "portable-backups", p.id, "before", "freecryptoapi.json")
	if err = os.MkdirAll(filepath.Dir(old), 0700); err != nil {
		t.Fatal(err)
	}
	if err = os.Rename(filepath.Join(target, "freecryptoapi.json"), old); err != nil {
		t.Fatal(err)
	}
	if err = os.Rename(filepath.Join(p.directory, "install", "settings", "freecryptoapi.json"), filepath.Join(target, "freecryptoapi.json")); err != nil {
		t.Fatal(err)
	}
	// This is the on-disk boundary left by a process death after one file was
	// installed but before the atomic workspace+import-marker transaction.
	if applied, err := ApplyPending(context.Background(), s); err != nil || !applied {
		t.Fatal("interrupted import did not recover", applied, err)
	}
	if !bytes.Equal(readTest(t, old), original) {
		t.Fatal("recovery backed up partially imported state instead of the original")
	}
	if !bytes.Contains(readTest(t, filepath.Join(target, "freecryptoapi.json")), []byte("new-key")) {
		t.Fatal("recovery did not install validated incoming state")
	}
}

func TestCommittedMarkerPreventsRollbackAfterInterruptedCleanup(t *testing.T) {
	target := t.TempDir()
	s := openWorkspace(t, target)
	incoming := testWorkspace(t, "Committed before crash")
	legacy := filepath.Join(t.TempDir(), "legacy.json")
	writeTest(t, legacy, incoming)
	p, err := PrepareImport(context.Background(), target, legacy, "")
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	if err = p.Commit(); err != nil {
		t.Fatal(err)
	}
	w, err := domain.DecodeWorkspace(incoming)
	if err != nil {
		t.Fatal(err)
	}
	loaded, _ := s.Load()
	if _, err = s.ImportPortable(loaded.Revision, w, p.id); err != nil {
		t.Fatal(err)
	}
	// A committed marker is authoritative even when the process stopped while
	// deleting staging files; it must never replay or roll back the workspace.
	if err = os.Remove(filepath.Join(p.directory, "manifest.json")); err != nil {
		t.Fatal(err)
	}
	before, _ := s.Load()
	if applied, err := ApplyPending(context.Background(), s); err != nil || !applied {
		t.Fatal("committed cleanup was not recovered", applied, err)
	}
	after, _ := s.Load()
	if after.Revision != before.Revision || after.Workspace.Tabs[0].Name != "Committed before crash" {
		t.Fatal("committed transaction was reapplied")
	}
}

func TestCorruptedStagingAndSymlinkDestinationsPreserveOriginalProfile(t *testing.T) {
	t.Run("corrupted-stage", func(t *testing.T) {
		source := t.TempDir()
		writeTest(t, filepath.Join(source, "freecryptoapi.json"), []byte(`{"version":1,"apiKey":"new-key"}`))
		target := t.TempDir()
		s := openWorkspace(t, target)
		before, _ := s.Export()
		p := staged(t, target, exported(t, source, testWorkspace(t, "Invalid staged state"), false))
		if err := p.Commit(); err != nil {
			t.Fatal(err)
		}
		writeTest(t, filepath.Join(p.directory, "files", "workspace.json"), testWorkspace(t, "Changed after authentication"))
		if _, err := ApplyPending(context.Background(), s); err == nil {
			t.Fatal("altered staged plaintext was applied")
		}
		if after, _ := s.Export(); !bytes.Equal(before, after) {
			t.Fatal("corrupt staging changed original workspace")
		}
	})
	t.Run("symlink-parent", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("symlink creation requires Windows privileges")
		}
		target := t.TempDir()
		s := openWorkspace(t, target)
		outside := t.TempDir()
		writeTest(t, filepath.Join(outside, "keep.txt"), []byte("keep"))
		if err := os.Symlink(outside, filepath.Join(target, "predictions")); err != nil {
			t.Fatal(err)
		}
		p := staged(t, target, exported(t, t.TempDir(), testWorkspace(t, "Unsafe destination"), false))
		if err := p.Commit(); err != nil {
			t.Fatal(err)
		}
		if _, err := ApplyPending(context.Background(), s); err == nil {
			t.Fatal("symlink destination was followed")
		}
		if string(readTest(t, filepath.Join(outside, "keep.txt"))) != "keep" {
			t.Fatal("import modified symlink target")
		}
	})
}

func TestCancelledImportAndFailedExportLeaveNoPublishedState(t *testing.T) {
	source := t.TempDir()
	workspace := testWorkspace(t, "Cancel")
	filename := exported(t, source, workspace, false)
	target := t.TempDir()
	p := staged(t, target, filename)
	if err := p.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(target, pendingName)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("cancelled import published pending state")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	destination := filepath.Join(t.TempDir(), "existing.zip")
	writeTest(t, destination, []byte("original"))
	if err := Export(ctx, source, workspace, destination, testPassword, false); !errors.Is(err, context.Canceled) {
		t.Fatal("cancelled export was accepted", err)
	}
	if string(readTest(t, destination)) != "original" {
		t.Fatal("cancelled export overwrote destination")
	}
	unsafeDestination := filepath.Join(t.TempDir(), "workspace.sqlite")
	writeTest(t, unsafeDestination, []byte("database placeholder"))
	if err := Export(context.Background(), source, workspace, unsafeDestination, testPassword, false); err == nil {
		t.Fatal("non-ZIP destination was accepted")
	}
	if string(readTest(t, unsafeDestination)) != "database placeholder" {
		t.Fatal("non-ZIP destination was overwritten")
	}
}

func TestSettingsOnlyDoesNotReadBroadDataFoldersAndDataExportReportsMissingFolders(t *testing.T) {
	parent := t.TempDir()
	source := filepath.Join(parent, "profile")
	if err := os.Mkdir(source, 0700); err != nil {
		t.Fatal(err)
	}
	workspace := testWorkspace(t, "Settings only")
	writeJSONTest(t, filepath.Join(source, "screener.json"), map[string]any{"directory": parent, "concurrency": 2})
	if _, err := Estimate(context.Background(), source, workspace, false); err != nil {
		t.Fatal("settings-only estimate read a broad data root", err)
	}
	if _, err := Estimate(context.Background(), source, workspace, true); err == nil {
		t.Fatal("data export recursively scanned the whole profile ancestor")
	}
	writeJSONTest(t, filepath.Join(source, "screener.json"), map[string]any{"directory": filepath.Join(parent, "missing-quotes"), "concurrency": 2})
	if _, err := Estimate(context.Background(), source, workspace, true); err == nil {
		t.Fatal("missing configured data directory was silently omitted")
	}
}
