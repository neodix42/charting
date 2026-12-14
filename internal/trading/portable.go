package trading

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"unicode/utf8"
)

// ValidatePortableSettings validates saved trade annotations only. Reading this
// document never restores a trading session or submits an exchange operation.
func ValidatePortableSettings(raw []byte) error {
	invalid := errors.New("Invalid saved trade annotations")
	trimmed := bytes.TrimSpace(raw)
	if len(raw) > 2*1024*1024 || len(trimmed) == 0 || trimmed[0] != '{' || !utf8.Valid(raw) {
		return invalid
	}
	var saved tradeAnnotations
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&saved) != nil || decoder.Decode(new(any)) != io.EOF || (saved.Version != 1 && saved.Version != 2) || saved.Trades == nil || len(saved.Trades) > 20000 {
		return invalid
	}
	for id, note := range saved.Trades {
		if !validAnnotatedTrade(id) || ValidateEntryCondition(note.EntryCondition) != nil {
			return invalid
		}
		seen := map[string]bool{}
		for _, screen := range note.Screens {
			if !validTradeScreen(screen, id) || seen[screen.ID] {
				return invalid
			}
			seen[screen.ID] = true
		}
	}
	return nil
}
