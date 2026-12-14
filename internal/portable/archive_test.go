package portable

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"cryptodesk/internal/candlecache"
	"cryptodesk/internal/comparison"
	"cryptodesk/internal/domain"
	"cryptodesk/internal/predictions"
	"cryptodesk/internal/storage"
	"github.com/yeka/zip"
)

const testPassword = "offline portable password"

func testWorkspace(t *testing.T, name string) []byte {
	t.Helper()
	w := domain.NewWorkspace()
	w.Tabs[0].Name = name
	w.DisplayTimezone = "Asia/Dubai"
	font := 17
	w.FontSize = &font
	data, err := json.Marshal(w)
	if err != nil {
		t.Fatal(err)
	}
	return data
}
func writeTest(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
}
func writeJSONTest(t *testing.T, path string, value any) {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	writeTest(t, path, data)
}
func openWorkspace(t *testing.T, profile string) *storage.Store {
	t.Helper()
	s, err := storage.Open(filepath.Join(profile, "workspace.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	if _, err = s.Load(); err != nil {
		t.Fatal(err)
	}
	return s
}
func readTest(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}
func exported(t *testing.T, profile string, workspace []byte, data bool) string {
	t.Helper()
	filename := filepath.Join(t.TempDir(), "workspace.zip")
	if err := Export(context.Background(), profile, workspace, filename, testPassword, data); err != nil {
		t.Fatal(err)
	}
	return filename
}
func staged(t *testing.T, profile, filename string) *PreparedImport {
	t.Helper()
	p, err := PrepareImport(context.Background(), profile, filename, testPassword)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = p.Close() })
	return p
}
func applyTest(t *testing.T, p *PreparedImport, s *storage.Store) {
	t.Helper()
	if err := p.Commit(); err != nil {
		t.Fatal(err)
	}
	if applied, err := ApplyPending(context.Background(), s); err != nil || !applied {
		t.Fatalf("apply pending = %v, %v", applied, err)
	}
}

func TestCredentialsAndUIRoundTripOnlyAfterRestartWithLatestBackup(t *testing.T) {
	source := t.TempDir()
	workspace := testWorkspace(t, "Imported layout")
	settings := map[string]any{
		"freecryptoapi.json":             map[string]any{"version": 1, "apiKey": "offline-freecrypto-secret"},
		"dukascopy-jforex.json":          map[string]any{"version": 1, "username": "offline-user", "password": " private jforex password ", "environment": "demo"},
		"hyperliquid.json":               map[string]any{"network": "testnet", "accountAddress": "0x1111111111111111111111111111111111111111", "privateKey": "0x0000000000000000000000000000000000000000000000000000000000000001", "clearPrivateKey": false},
		"hyperliquid-nonce.json":         uint64(123456789),
		"telegram-bot.json":              map[string]any{"apiToken": "offline-telegram-secret", "recipient": "@alice", "resolvedRecipients": []any{map[string]any{"recipient": "@alice", "chatId": 42, "botId": 10}}},
		"comparison-view.json":           map[string]any{"version": 2, "view": comparison.DefaultView()},
		"screener-saved-conditions.json": map[string]any{"version": 1, "conditions": []any{}},
		"trades.json":                    map[string]any{"version": 2, "trades": map[string]any{"hyperliquid:11111111111111111111111111111111": map[string]any{"entryCondition": "Three completed higher closes"}}},
	}
	for name, value := range settings {
		writeJSONTest(t, filepath.Join(source, name), value)
	}
	filename := exported(t, source, workspace, false)
	archive := readTest(t, filename)
	if !bytes.HasPrefix(archive, []byte("PK")) {
		t.Fatal("not a ZIP container")
	}
	for _, plaintext := range []string{"offline-freecrypto-secret", "offline-telegram-secret", "private jforex password", "dukascopy-jforex.json", source} {
		if bytes.Contains(archive, []byte(plaintext)) {
			t.Fatal("private archive content leaked without password")
		}
	}
	target := t.TempDir()
	store := openWorkspace(t, target)
	before, _ := store.Export()
	writeJSONTest(t, filepath.Join(target, "freecryptoapi.json"), map[string]any{"version": 1, "apiKey": "old-local-key"})
	p := staged(t, target, filename)
	if p.Preview().Tabs != 1 || p.Preview().Charts != 1 || p.Preview().IncludesData {
		t.Fatal("incorrect preview", p.Preview())
	}
	if err := p.Commit(); err != nil {
		t.Fatal(err)
	}
	if after, _ := store.Export(); !bytes.Equal(before, after) {
		t.Fatal("staging changed the running workspace")
	}
	if !bytes.Contains(readTest(t, filepath.Join(target, "freecryptoapi.json")), []byte("old-local-key")) {
		t.Fatal("staging changed live credentials")
	}
	// Changes made between confirmation and normal exit must be backed up at
	// apply time, rather than copying the stale state observed at staging.
	writeJSONTest(t, filepath.Join(target, "freecryptoapi.json"), map[string]any{"version": 1, "apiKey": "latest-local-key"})
	applyTest(t, p, store)
	for name, want := range settings {
		var got any
		if err := json.Unmarshal(readTest(t, filepath.Join(target, name)), &got); err != nil {
			t.Fatal(err)
		}
		expected, _ := json.Marshal(want)
		var normalized any
		_ = json.Unmarshal(expected, &normalized)
		if !reflect.DeepEqual(got, normalized) {
			t.Errorf("settings did not roundtrip: %s", name)
		}
	}
	loaded, err := store.Load()
	if err != nil || loaded.Workspace.Tabs[0].Name != "Imported layout" || loaded.Workspace.DisplayTimezone != "Asia/Dubai" || loaded.Workspace.FontSize == nil || *loaded.Workspace.FontSize != 17 {
		t.Fatal("UI settings did not roundtrip", err)
	}
	backup := readTest(t, filepath.Join(target, "portable-backups", p.id, "before", "freecryptoapi.json"))
	if !bytes.Contains(backup, []byte("latest-local-key")) {
		t.Fatal("backup did not retain the last committed settings")
	}
	if applied, err := ApplyPending(context.Background(), store); err != nil || applied {
		t.Fatal("import reapplied", applied, err)
	}
	if _, err := os.Stat(p.directory); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("plaintext staging directory survived successful import")
	}
}

func TestDownloadedDataChunkingSQLiteWALCustomFoldersAndMetadata(t *testing.T) {
	source := t.TempDir()
	workspace := testWorkspace(t, "With downloaded data")
	screenerDir := t.TempDir()
	candleDir := t.TempDir()
	modelsDir := t.TempDir()
	snapshotsDir := t.TempDir()
	writeJSONTest(t, filepath.Join(source, "screener.json"), map[string]any{"directory": screenerDir, "concurrency": 3, "overnightDownloads": false})
	writeJSONTest(t, filepath.Join(source, "candle-storage.json"), map[string]any{"directory": candleDir, "enabled": true})
	writeJSONTest(t, filepath.Join(source, "predictions.json"), map[string]any{"version": 1, "settings": map[string]any{"model": predictions.DefaultModel, "modelDirectory": modelsDir}, "selection": map[string]any{"period": "d1", "contextLength": 512, "horizon": 20}})
	writeJSONTest(t, filepath.Join(source, "comparison-snapshots.json"), map[string]any{"version": 1, "directory": snapshotsDir})
	const csvName = "eurusd-d1-2020-01-01-2020-01-03.csv"
	csv := []byte("timestamp,open,high,low,close,volume\n1577836800000,1.1,1.2,1.0,1.15,10\n")
	writeTest(t, filepath.Join(screenerDir, csvName), csv)
	modified := time.Unix(1600000000, 123456700)
	if err := os.Chtimes(filepath.Join(screenerDir, csvName), modified, modified); err != nil {
		t.Fatal(err)
	}
	oldID := sha256.Sum256([]byte(filepath.Join(screenerDir, csvName)))
	writeJSONTest(t, filepath.Join(screenerDir, ".cryptodesk-screener-metadata", hex.EncodeToString(oldID[:])+".json"), map[string]any{"version": 1, "filename": csvName, "recipes": []any{}, "verified": true, "bytes": len(csv), "modified": modified.UnixNano()})
	weights := bytes.Repeat([]byte{0x83, 0x24, 0x37, 0x56}, int(chunkBytes/4)+57)
	writeTest(t, filepath.Join(modelsDir, "model.safetensors"), weights)
	writeTest(t, filepath.Join(modelsDir, "run.py"), []byte("must not be exported"))
	writeTest(t, filepath.Join(snapshotsDir, "comparison.txt"), []byte("saved comparison\n"))
	writeTest(t, filepath.Join(source, "chart-history", "retained.json"), []byte("{\"source\":\"retained\"}"))
	writeTest(t, filepath.Join(source, "jforex-cache", "demo", "account", "history.bin"), []byte{1, 2, 3, 4})
	writeTest(t, filepath.Join(source, "screener-public-history", "freecryptoapi", "raw", "btc.csv"), csv)
	writeTest(t, filepath.Join(source, "screener-provider", "synthetic-hourly-v1", "data.csv"), csv)
	writeTest(t, filepath.Join(source, "screener-provider", "waf-token.json"), []byte("session data is not a downloaded quote"))
	// Exercise a real still-open WAL database: exported bars must include the
	// latest committed row without independently copying WAL/SHM sidecars.
	cache, err := candlecache.Open(candleDir)
	if err != nil {
		t.Fatal(err)
	}
	defer cache.Close()
	key := domain.FeedKey{Exchange: "binance", Market: "spot", Instrument: "BTCUSDT", Timeframe: "1m"}
	bar := domain.Candle{Time: 1700000040, Open: 100, High: 102, Low: 99, Close: 101.25, Volume: 1.75, Closed: true, Quality: "authoritative", SourceRevision: 1}
	if err = cache.Upsert(key, []domain.Candle{bar}); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(filepath.Join(candleDir, candlecache.DatabaseFilename+"-wal")); err != nil {
		t.Fatal("test did not keep a WAL database open", err)
	}
	without, err := Estimate(context.Background(), source, workspace, false)
	if err != nil {
		t.Fatal(err)
	}
	with, err := Estimate(context.Background(), source, workspace, true)
	if err != nil {
		t.Fatal(err)
	}
	if without.DataBytes != 0 || with.DataBytes <= int64(len(weights)) || with.EstimatedZipBytes <= 0 || with.FileCount <= without.FileCount {
		t.Fatal("size estimate omitted downloaded data", without, with)
	}
	filename := exported(t, source, workspace, true)
	target := t.TempDir()
	store := openWorkspace(t, target)
	p := staged(t, target, filename)
	if !p.Preview().IncludesData {
		t.Fatal("data was not declared")
	}
	parts := 0
	for _, file := range p.manifest.Files {
		if strings.HasSuffix(file.Path, "model.safetensors") {
			parts = len(file.Chunks)
		}
		if strings.HasSuffix(file.Path, "-wal") || strings.HasSuffix(file.Path, "-shm") || strings.HasSuffix(file.Path, "run.py") || strings.HasSuffix(file.Path, "waf-token.json") {
			t.Fatal("runtime or transient file entered archive")
		}
	}
	if parts != 2 {
		t.Fatal("large model file was not bounded into authenticated chunks", parts)
	}
	applyTest(t, p, store)
	var storageSettings struct {
		Directory string `json:"directory"`
	}
	if err = json.Unmarshal(readTest(t, filepath.Join(target, "candle-storage.json")), &storageSettings); err != nil {
		t.Fatal(err)
	}
	if !within(target, storageSettings.Directory) || storageSettings.Directory == candleDir {
		t.Fatal("source-machine candle path was not rebased")
	}
	restored, err := candlecache.Open(storageSettings.Directory)
	if err != nil {
		t.Fatal(err)
	}
	defer restored.Close()
	bars, err := restored.Range(key, bar.Time, bar.Time+60, 10)
	if err != nil || len(bars) != 1 || !reflect.DeepEqual(bars[0], bar) {
		t.Fatal("committed candle did not survive SQLite snapshot", bars, err)
	}
	var screenerSettings struct {
		Directory string `json:"directory"`
	}
	_ = json.Unmarshal(readTest(t, filepath.Join(target, "screener.json")), &screenerSettings)
	if got := readTest(t, filepath.Join(screenerSettings.Directory, csvName)); !bytes.Equal(got, csv) {
		t.Fatal("native downloaded data bytes changed")
	}
	newID := sha256.Sum256([]byte(filepath.Join(screenerSettings.Directory, csvName)))
	if _, err = os.Stat(filepath.Join(screenerSettings.Directory, ".cryptodesk-screener-metadata", hex.EncodeToString(newID[:])+".json")); err != nil {
		t.Fatal("path-derived metadata identity was not rebased", err)
	}
	info, _ := os.Stat(filepath.Join(screenerSettings.Directory, csvName))
	if !info.ModTime().Equal(modified) {
		t.Fatal("download metadata timestamp changed")
	}
	if got := readTest(t, filepath.Join(target, "imported-data", p.id, "models", "model.safetensors")); !bytes.Equal(got, weights) {
		t.Fatal("chunk reassembly changed model data")
	}
	if _, err = os.Stat(filepath.Join(target, "imported-data", p.id, "models", "run.py")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("runtime code was imported")
	}
	if !bytes.Equal(readTest(t, filepath.Join(target, "jforex-cache", "demo", "account", "history.bin")), []byte{1, 2, 3, 4}) {
		t.Fatal("JForex history was omitted")
	}
}

func TestPasswordAndDamagedAuthenticationNeverStageOrChangeProfile(t *testing.T) {
	source := t.TempDir()
	filename := exported(t, source, testWorkspace(t, "Private layout"), false)
	target := t.TempDir()
	store := openWorkspace(t, target)
	before, _ := store.Export()
	if _, err := PrepareImport(context.Background(), target, filename, ""); !errors.Is(err, ErrPasswordRequired) {
		t.Fatal("empty password accepted", err)
	}
	if _, err := PrepareImport(context.Background(), target, filename, "incorrect-password"); !errors.Is(err, ErrPassword) {
		t.Fatal("wrong password accepted", err)
	}
	r, err := zip.OpenReader(filename)
	if err != nil {
		t.Fatal(err)
	}
	f := r.File[0]
	offset, err := f.DataOffset()
	if err != nil {
		t.Fatal(err)
	}
	tag := offset + int64(f.CompressedSize64) - 1
	_ = r.Close()
	corrupt := readTest(t, filename)
	corrupt[tag] ^= 0x40
	damaged := filepath.Join(t.TempDir(), "tampered.zip")
	writeTest(t, damaged, corrupt)
	if _, err = PrepareImport(context.Background(), target, damaged, testPassword); !errors.Is(err, ErrPassword) {
		t.Fatal("altered authentication tag accepted", err)
	}
	if after, _ := store.Export(); !bytes.Equal(before, after) {
		t.Fatal("invalid password or archive changed workspace")
	}
	files, _ := os.ReadDir(target)
	for _, file := range files {
		if strings.HasPrefix(file.Name(), ".portable-") {
			t.Fatal("failed import leaked plaintext staging or pending state")
		}
	}
}

func TestLegacyImportPreservesAllLocalCredentialsAndData(t *testing.T) {
	target := t.TempDir()
	store := openWorkspace(t, target)
	credential := []byte(`{"version":1,"apiKey":"existing-local-key"}`)
	writeTest(t, filepath.Join(target, "freecryptoapi.json"), credential)
	writeTest(t, filepath.Join(target, "screener", "original.csv"), []byte("original"))
	filename := filepath.Join(t.TempDir(), "legacy.json")
	writeTest(t, filename, testWorkspace(t, "Legacy imported"))
	p, err := PrepareImport(context.Background(), target, filename, "")
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	applyTest(t, p, store)
	if !bytes.Equal(readTest(t, filepath.Join(target, "freecryptoapi.json")), credential) || string(readTest(t, filepath.Join(target, "screener", "original.csv"))) != "original" {
		t.Fatal("legacy JSON import replaced unrelated profile state")
	}
	loaded, _ := store.Load()
	if loaded.Workspace.Tabs[0].Name != "Legacy imported" {
		t.Fatal("legacy workspace was not installed")
	}
}

func TestSQLCommitFailureRollsBackFilesAndCanRetry(t *testing.T) {
	source := t.TempDir()
	writeTest(t, filepath.Join(source, "freecryptoapi.json"), []byte(`{"version":1,"apiKey":"incoming-key"}`))
	filename := exported(t, source, testWorkspace(t, "Incoming"), false)
	target := t.TempDir()
	store := openWorkspace(t, target)
	before, _ := store.Export()
	original := []byte(`{"version":1,"apiKey":"original-key"}`)
	writeTest(t, filepath.Join(target, "freecryptoapi.json"), original)
	p := staged(t, target, filename)
	if err := p.Commit(); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", filepath.Join(target, "workspace.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec("CREATE TRIGGER portable_test_failure BEFORE UPDATE ON workspace_state BEGIN SELECT RAISE(FAIL,'simulated workspace commit failure'); END"); err != nil {
		t.Fatal(err)
	}
	if applied, err := ApplyPending(context.Background(), store); err == nil || applied {
		t.Fatal("failed workspace transaction reported success", applied, err)
	}
	if after, _ := store.Export(); !bytes.Equal(before, after) {
		t.Fatal("failed transaction changed workspace")
	}
	if !bytes.Equal(readTest(t, filepath.Join(target, "freecryptoapi.json")), original) {
		t.Fatal("credential replacement did not roll back")
	}
	if _, err = db.Exec("DROP TRIGGER portable_test_failure"); err != nil {
		t.Fatal(err)
	}
	if applied, err := ApplyPending(context.Background(), store); err != nil || !applied {
		t.Fatal("recovered import could not retry", applied, err)
	}
	if !bytes.Contains(readTest(t, filepath.Join(target, "freecryptoapi.json")), []byte("incoming-key")) {
		t.Fatal("retried import did not publish")
	}
}
