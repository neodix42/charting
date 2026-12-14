package portable

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"strings"

	"cryptodesk/internal/comparison"
	"cryptodesk/internal/freecryptoapi"
	"cryptodesk/internal/hyperliquid"
	"cryptodesk/internal/jforex"
	"cryptodesk/internal/predictions"
	"cryptodesk/internal/screener"
	"cryptodesk/internal/telegram"
	"cryptodesk/internal/trading"
)

// Reuse the owners' production parsers and normalization rules. None of these
// validators constructs a service, executes code, logs in or makes a request.
func validateSetting(name string, data []byte) error {
	if err := validateSettingSyntax(name, data); err != nil {
		return err
	}
	switch name {
	case "freecryptoapi.json":
		return freecryptoapi.ValidatePortableSettings(data)
	case "hyperliquid.json":
		return hyperliquid.ValidatePortableSettings(data)
	case "dukascopy-jforex.json":
		return jforex.ValidatePortableSettings(data)
	case "telegram-bot.json":
		return telegram.ValidatePortableSettings(data)
	case "predictions.json":
		return predictions.ValidatePortableSettings(data)
	case "trades.json":
		return trading.ValidatePortableSettings(data)
	case "comparison-view.json", "comparison-snapshots.json":
		return comparison.ValidatePortableSettings(name, data)
	case "screener.json", "screener-view.json", "screener-analysis.json", "screener-saved-conditions.json", "screener-live-alerts.json", "screener-downloads.json":
		return screener.ValidatePortableSettings(name, data)
	case "candle-storage.json":
		var value struct {
			Enabled   *bool  `json:"enabled"`
			Directory string `json:"directory"`
		}
		decoder := json.NewDecoder(bytes.NewReader(data))
		decoder.DisallowUnknownFields()
		if decoder.Decode(&value) != nil || value.Enabled == nil || value.Directory == "" || !filepath.IsAbs(value.Directory) || filepath.Clean(value.Directory) != value.Directory || strings.ContainsRune(value.Directory, 0) {
			return ErrInvalidArchive
		}
	}
	return nil
}

func (p *PreparedImport) validateConfiguration() error {
	for _, item := range p.manifest.Files {
		if !strings.HasPrefix(item.Path, "settings/") {
			continue
		}
		name := strings.TrimPrefix(item.Path, "settings/")
		data, _, err := readRegular(filepath.Join(p.directory, "files", filepath.FromSlash(item.Path)), settingLimits[name])
		if err != nil {
			return err
		}
		data, err = p.rewriteSetting(name, data)
		if err != nil {
			return err
		}
		if err = validateSetting(name, data); err != nil {
			return ErrInvalidArchive
		}
	}
	return nil
}
