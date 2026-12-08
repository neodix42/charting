package freecryptoapi

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestSettingsPrivateRoundTripNeverReturnsAPIKey(t *testing.T) {
	directory := t.TempDir()
	s := New(directory)
	if info, err := s.Settings(); err != nil || info.Configured {
		t.Fatal(info, err)
	}
	const key = "explicit-test-key-do-not-return"
	info, err := s.Configure("  " + key + "\n")
	if err != nil || !info.Configured {
		t.Fatal(info, err)
	}
	encoded, _ := json.Marshal(info)
	if strings.Contains(string(encoded), key) {
		t.Fatal("settings reply leaked the credential")
	}
	stat, err := os.Stat(filepath.Join(directory, "freecryptoapi.json"))
	if err != nil || runtime.GOOS != "windows" && stat.Mode().Perm() != 0600 {
		t.Fatal("private settings permissions", stat, err)
	}
	restarted := New(directory)
	if info, err := restarted.Settings(); err != nil || !info.Configured {
		t.Fatal("settings did not survive restart", info, err)
	}
	if _, err := restarted.Configure("invalid internal\nkey"); err == nil {
		t.Fatal("header control character accepted")
	}
	if info, err := restarted.Configure(""); err != nil || info.Configured {
		t.Fatal("explicit removal failed", info, err)
	}
	if info, err := New(directory).Settings(); err != nil || info.Configured {
		t.Fatal("removed key was restored", info, err)
	}
}

func TestSettingsInvalidFutureOrSymlinkedFilesRemainUntouched(t *testing.T) {
	for _, original := range []string{`{"version":2,"apiKey":"future-test-key"}`, `{"version":1,"apiKey":"key","unknown":true}`, "not JSON", strings.Repeat(" ", settingsBytes+1)} {
		t.Run(original[:min(24, len(original))], func(t *testing.T) {
			directory := t.TempDir()
			path := filepath.Join(directory, "freecryptoapi.json")
			if err := os.WriteFile(path, []byte(original), 0600); err != nil {
				t.Fatal(err)
			}
			s := New(directory)
			if _, err := s.Settings(); err == nil {
				t.Fatal("invalid saved state was accepted")
			}
			if _, err := s.Configure("replacement"); err == nil {
				t.Fatal("invalid saved state was overwritten")
			}
			actual, err := os.ReadFile(path)
			if err != nil || string(actual) != original {
				t.Fatal("original settings changed", err)
			}
		})
	}
	directory := t.TempDir()
	target := filepath.Join(directory, "original.json")
	if err := os.WriteFile(target, []byte(`{"version":1,"apiKey":"fixture"}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(directory, "freecryptoapi.json")); err != nil {
		t.Skip("symlinks unavailable", err)
	}
	if _, err := New(directory).Configure("replacement"); err == nil {
		t.Fatal("symlinked credentials accepted")
	}
}
