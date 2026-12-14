package predictions

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"unicode/utf8"
)

// ValidatePortableSettings checks the supported model and saved controls without
// starting or preparing a model runtime. Call after rebasing modelDirectory to
// a path on the receiving computer when importing between operating systems.
func ValidatePortableSettings(data []byte) error {
	invalid := errors.New("Invalid saved prediction settings")
	trimmed := bytes.TrimSpace(data)
	if len(data) > 64*1024 || len(trimmed) == 0 || trimmed[0] != '{' || !utf8.Valid(data) {
		return invalid
	}
	var saved savedSettings
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&saved) != nil || decoder.Decode(new(any)) != io.EOF || saved.Version != 1 {
		return invalid
	}
	if validateSettings(saved.Settings) != nil || validateSelection(saved.Selection, false) != nil {
		return invalid
	}
	return nil
}
