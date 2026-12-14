package freecryptoapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"unicode/utf8"
)

// ValidatePortableSettings validates a saved credential document without reading
// or changing the active profile and without contacting the provider.
func ValidatePortableSettings(data []byte) error {
	invalid := errors.New("Invalid saved FreeCryptoAPI settings")
	trimmed := bytes.TrimSpace(data)
	if len(data) > settingsBytes || len(trimmed) == 0 || trimmed[0] != '{' || !utf8.Valid(data) {
		return invalid
	}
	var saved configuration
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&saved) != nil || decoder.Decode(new(any)) != io.EOF || saved.Version != 1 {
		return invalid
	}
	key, err := normalizeKey(saved.APIKey)
	if err != nil || key != saved.APIKey {
		return invalid
	}
	return nil
}
