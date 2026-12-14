package comparison

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

// ValidatePortableSettings checks the same private DTOs and normalizers used by
// the settings stores, without opening files, starting services or changing state.
// Importers must first rebase machine-specific directories to the destination.
func ValidatePortableSettings(name string, data []byte) error {
	if len(data) > 16384 || !utf8.Valid(data) {
		return errors.New("invalid portable Comparison settings size or encoding")
	}
	decode := func(value any) error {
		decoder := json.NewDecoder(bytes.NewReader(data))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(value); err != nil {
			return err
		}
		if decoder.Decode(new(any)) != io.EOF {
			return errors.New("unexpected trailing Comparison settings")
		}
		return nil
	}
	switch name {
	case "comparison-view.json":
		var value savedView
		if err := decode(&value); err != nil {
			return err
		}
		if value.Version != 1 && value.Version != 2 {
			return errors.New("unsupported Comparison view version")
		}
		if value.Version == 1 {
			for _, selection := range value.View.Assets {
				if strings.Contains(selection, "|") {
					return errors.New("legacy Comparison view cannot contain explicit sources")
				}
			}
		}
		_, err := normalizeView(value.View)
		return err
	case "comparison-snapshots.json":
		var value snapshotSettings
		if err := decode(&value); err != nil {
			return err
		}
		if value.Version != 1 || !filepath.IsAbs(value.Directory) || strings.ContainsRune(value.Directory, 0) {
			return errors.New("invalid Comparison snapshot settings")
		}
		return nil
	default:
		return errors.New("unsupported portable Comparison settings file")
	}
}
