package screener

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"math"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"
)

// ValidatePortableSettings performs typed, side-effect-free validation. It uses
// the stores' actual DTOs and existing semantic validators; no worker, provider,
// filesystem recovery or alert delivery starts. Paths must already be rebased.
func ValidatePortableSettings(name string, data []byte) error {
	limits := map[string]int{
		"screener.json":                  16384,
		"screener-view.json":             viewStateBytes,
		"screener-analysis.json":         1 << 20,
		"screener-saved-conditions.json": savedConditionsBytes,
		"screener-live-alerts.json":      liveAlertsStateBytes,
		"screener-downloads.json":        16 << 20,
	}
	limit, supported := limits[name]
	if !supported || len(data) > limit || !utf8.Valid(data) {
		return errors.New("invalid portable Screener settings file, size or encoding")
	}
	switch name {
	case "screener.json":
		var value struct {
			Directory          string          `json:"directory"`
			Concurrency        json.RawMessage `json:"concurrency"`
			OvernightDownloads json.RawMessage `json:"overnightDownloads"`
		}
		if err := decodeState(data, &value); err != nil {
			return err
		}
		if _, err := normalizeDirectory(value.Directory); err != nil {
			return err
		}
		if len(value.Concurrency) > 0 {
			var count *int
			if json.Unmarshal(value.Concurrency, &count) != nil || count == nil || *count < 1 || *count > MaxConcurrency {
				return errors.New("invalid saved Screener parallel workers")
			}
		}
		if len(value.OvernightDownloads) > 0 {
			var enabled *bool
			if json.Unmarshal(value.OvernightDownloads, &enabled) != nil || enabled == nil {
				return errors.New("invalid saved overnight downloads preference")
			}
		}
		return nil
	case "screener-view.json":
		var value savedView
		if err := decodeState(data, &value); err != nil {
			return err
		}
		if value.Version != 1 {
			return errors.New("unsupported Screener view version")
		}
		return validateView(value.View)
	case "screener-analysis.json":
		var value struct {
			Version int             `json:"version"`
			Request AnalysisRequest `json:"request"`
		}
		if err := decodeState(data, &value); err != nil {
			return err
		}
		if value.Version != 1 {
			return errors.New("unsupported Screener analysis version")
		}
		return validateAnalysisRequest(value.Request, true)
	case "screener-saved-conditions.json":
		var value savedAnalysisConditions
		if err := decodeState(data, &value); err != nil {
			return err
		}
		_, err := validatedSavedConditions(value)
		return err
	case "screener-live-alerts.json":
		var value liveAlertsState
		if err := decodeState(data, &value); err != nil {
			return err
		}
		return validateLiveAlertsState(value)
	case "screener-downloads.json":
		var value savedDownloads
		if err := decodeState(data, &value); err != nil {
			return err
		}
		if _, err := validateSavedDownloads(value); err != nil {
			return err
		}
		// Friendly provider aliases are checked against their metadata when the
		// restored store opens. Here check their format without touching a folder
		// that may not exist yet, including for settings-only archives.
		for _, job := range value.Jobs {
			if job.OutputPath == "" {
				continue
			}
			name := strings.ToLower(filepath.Base(job.OutputPath))
			match := downloadFilename.FindStringSubmatch(name)
			if match == nil || match[2] != job.Timeframe {
				return errors.New("invalid portable download output filename")
			}
			if match[1] == job.Symbol {
				continue
			}
			source := normalizeDataSource(job.DataSource)
			if source == "hyperliquid" && strings.HasPrefix(match[1], "hyperliquid_") || source == freeCryptoAPISource && strings.HasPrefix(match[1], "freecryptoapi_") {
				continue
			}
			return errors.New("portable download output does not match its provider")
		}
		return nil
	}
	return errors.New("unsupported portable Screener settings file")
}

// Shared by the real queue loader and portable validation. Alias files and
// interrupted publication recovery belong to the loader, after these checks.
func validateSavedDownloads(saved savedDownloads) (string, error) {
	if saved.Version != 1 && saved.Version != 2 && saved.Version != 3 {
		return "", errors.New("unsupported download queue version; original file preserved")
	}
	directory, err := normalizeDirectory(saved.Directory)
	if err != nil || directory != saved.Directory {
		return "", errors.New("invalid saved download directory")
	}
	if len(saved.Jobs) == 0 || len(saved.Jobs) > 40000 || saved.Concurrency < 1 || saved.Concurrency > legacyMaxConcurrency {
		return "", errors.New("invalid saved download queue limits")
	}
	if saved.Version == 3 {
		if err := validateOvernightState(saved.Overnight, saved.Jobs, directory); err != nil {
			return "", err
		}
	} else if saved.Overnight != nil {
		return "", errors.New("legacy queue contains overnight metadata")
	}
	if saved.Version == 2 || saved.Version == 3 && len(saved.SourceOrder) > 0 {
		if err := validateSequentialQueue(saved.Jobs, saved.SourceOrder, saved.Concurrency); err != nil {
			return "", err
		}
	} else {
		if len(saved.SourceOrder) != 0 {
			return "", errors.New("legacy queue contains a sequential source marker")
		}
		request, err := downloadBatchRequest(saved.Jobs, saved.Concurrency)
		if err != nil {
			return "", err
		}
		if err = validateRequest(request, time.Now()); err != nil {
			return "", err
		}
	}
	ids := map[string]bool{}
	for _, job := range saved.Jobs {
		if !validSyntheticSource(job.SyntheticSource) {
			return "", errors.New("unsupported saved synthetic job source")
		}
		id, err := hex.DecodeString(job.ID)
		if err != nil || len(id) != 16 || ids[job.ID] || len(job.Message) > 4000 || math.IsNaN(job.Progress) || math.IsInf(job.Progress, 0) || job.Progress < 0 || job.Progress > 100 || job.AsOf < 0 || job.AsOf > time.Now().Add(time.Minute).UnixMilli() {
			return "", errors.New("invalid saved download job")
		}
		ids[job.ID] = true
		switch job.Status {
		case "queued", "running", "completed", "failed", "cancelled":
		default:
			return "", errors.New("invalid saved job status")
		}
		if normalizeDataSource(job.DataSource) == freeCryptoAPISource && !validFreeCryptoAPIJob(job) {
			return "", errors.New("invalid saved FreeCryptoAPI job")
		}
		if normalizeDataSource(job.DataSource) == "hyperliquid" && !validHyperliquidJob(job) {
			return "", errors.New("invalid saved Hyperliquid job")
		}
		if job.OutputPath != "" && (filepath.Dir(job.OutputPath) != directory || strings.ContainsRune(job.OutputPath, 0)) {
			return "", errors.New("invalid saved output path")
		}
	}
	for id, name := range saved.Publication {
		if !ids[id] || filepath.Base(name) != name || name == "." || name == ".." || !strings.EqualFold(filepath.Ext(name), ".csv") {
			return "", errors.New("invalid saved publication name")
		}
	}
	return directory, nil
}
