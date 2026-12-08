// Package freecryptoapi integrates the provider's authenticated OHLC endpoints.
// It owns no GUI state and never exposes an API key through its public settings.
package freecryptoapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"
)

type SettingsInfo struct {
	Configured bool   `json:"configured"`
	Message    string `json:"message,omitempty"`
}

type configuration struct {
	Version int    `json:"version"`
	APIKey  string `json:"apiKey"`
}

const settingsBytes = 16 * 1024

func normalizeKey(value string) (string, error) {
	value = strings.TrimSpace(value)
	if len(value) > 4096 || !utf8.ValidString(value) || strings.ContainsFunc(value, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) {
		return "", errors.New("FreeCryptoAPI key must contain at most 4096 bytes without internal whitespace or control characters")
	}
	return value, nil
}

func (s *Service) readSettingsLocked() (configuration, error) {
	var value configuration
	info, err := os.Lstat(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return configuration{Version: 1}, nil
	}
	if err != nil || !info.Mode().IsRegular() || info.Size() > settingsBytes {
		return value, errors.New("FreeCryptoAPI settings cannot be read safely; the original file was preserved")
	}
	f, err := os.Open(s.path)
	if err != nil {
		return value, errors.New("FreeCryptoAPI settings could not be opened; the original file was preserved")
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, settingsBytes+1))
	if err != nil || len(data) > settingsBytes {
		return value, errors.New("FreeCryptoAPI settings exceed the supported size; the original file was preserved")
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&value) != nil || decoder.Decode(new(any)) != io.EOF || value.Version != 1 {
		return value, errors.New("FreeCryptoAPI settings are invalid or from a newer version; the original file was preserved")
	}
	key, err := normalizeKey(value.APIKey)
	if err != nil || key != value.APIKey {
		return value, errors.New("FreeCryptoAPI settings contain an invalid key; the original file was preserved")
	}
	return value, nil
}

func (s *Service) Settings() (SettingsInfo, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	value, err := s.readSettingsLocked()
	return SettingsInfo{Configured: value.APIKey != "" && err == nil}, err
}

// Configure with an empty string explicitly removes the saved key. Invalid or
// future saved files are never silently overwritten, even by this operation.
func (s *Service) Configure(apiKey string) (SettingsInfo, error) {
	key, err := normalizeKey(apiKey)
	if err != nil {
		return SettingsInfo{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.readSettingsLocked(); err != nil {
		return SettingsInfo{}, err
	}
	data, err := json.Marshal(configuration{Version: 1, APIKey: key})
	if err != nil {
		return SettingsInfo{}, errors.New("FreeCryptoAPI settings could not be encoded")
	}
	if err = os.MkdirAll(filepath.Dir(s.path), 0700); err != nil {
		return SettingsInfo{}, errors.New("FreeCryptoAPI settings directory could not be created")
	}
	f, err := os.CreateTemp(filepath.Dir(s.path), ".freecryptoapi-settings-*")
	if err != nil {
		return SettingsInfo{}, errors.New("FreeCryptoAPI settings could not be staged")
	}
	name := f.Name()
	defer os.Remove(name)
	if err = f.Chmod(0600); err == nil {
		_, err = f.Write(append(data, '\n'))
	}
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err == nil {
		err = closeErr
	}
	if err == nil {
		err = os.Rename(name, s.path)
	}
	if err != nil {
		return SettingsInfo{}, errors.New("FreeCryptoAPI settings could not be saved; the previous file was preserved")
	}
	if directory, openErr := os.Open(filepath.Dir(s.path)); openErr == nil {
		_ = directory.Sync()
		_ = directory.Close()
	}
	s.replaceKeyLocked(key)
	message := "FreeCryptoAPI key saved on this computer"
	if key == "" {
		message = "FreeCryptoAPI key removed"
	}
	return SettingsInfo{Configured: key != "", Message: message}, nil
}
