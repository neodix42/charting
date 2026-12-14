package jforex

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"unicode/utf8"
)

// ValidatePortableSettings uses the same normalization as saved configuration
// reads. It neither creates a bridge nor logs in to the imported account.
func ValidatePortableSettings(data []byte) error {
	invalid := errors.New("Invalid saved Dukascopy settings")
	trimmed := bytes.TrimSpace(data)
	if len(data) > 16*1024 || len(trimmed) == 0 || trimmed[0] != '{' || !utf8.Valid(data) {
		return invalid
	}
	var saved configuration
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&saved) != nil || decoder.Decode(new(any)) != io.EOF || saved.Version != 1 {
		return invalid
	}
	normalized, err := normalizeSettings(Settings{Username: saved.Username, Password: saved.Password, Environment: saved.Environment, ClearPassword: saved.Password == ""}, defaultConfiguration())
	if err != nil || normalized != saved {
		return invalid
	}
	return nil
}
