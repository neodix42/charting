package telegram

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"unicode/utf8"
)

// ValidatePortableSettings checks saved recipients and their resolution records
// locally. Import validation never sends a Telegram message or calls its API.
func ValidatePortableSettings(data []byte) error {
	invalid := errors.New("Invalid saved Telegram settings")
	trimmed := bytes.TrimSpace(data)
	if len(data) > 32*1024 || len(trimmed) == 0 || trimmed[0] != '{' || !utf8.Valid(data) {
		return invalid
	}
	var saved configuration
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&saved) != nil || decoder.Decode(new(any)) != io.EOF {
		return invalid
	}
	var err error
	if saved.APIToken, err = normalize(saved.APIToken); err != nil {
		return invalid
	}
	if saved.Recipient, err = normalizeRecipient(saved.Recipient); err != nil || len(saved.Resolved) > maxRecipients {
		return invalid
	}
	seen := map[string]bool{}
	for _, target := range saved.Resolved {
		value, err := normalizeRecipientValue(target.Recipient)
		key := strings.ToLower(value)
		selected := false
		for _, recipient := range recipientValues(saved.Recipient) {
			selected = selected || strings.EqualFold(value, recipient)
		}
		if err != nil || value != target.Recipient || !selected || seen[key] || target.ChatID <= 0 || target.ChatID >= 1<<52 || target.BotID <= 0 {
			return invalid
		}
		seen[key] = true
	}
	return nil
}
