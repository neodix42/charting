package hyperliquid

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"unicode/utf8"
)

// ValidatePortableSettings reuses the trading account/key validation without
// constructing a store, querying the account or exposing the private key.
func ValidatePortableSettings(data []byte) error {
	invalid := errors.New("Invalid saved Hyperliquid settings")
	trimmed := bytes.TrimSpace(data)
	if len(data) > 16384 || len(trimmed) == 0 || trimmed[0] != '{' || !utf8.Valid(data) {
		return invalid
	}
	var saved Settings
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&saved) != nil || decoder.Decode(new(any)) != io.EOF || saved.ClearPrivateKey {
		return invalid
	}
	if _, err := normalize(saved); err != nil {
		return invalid
	}
	return nil
}
