package portable

import (
	"bytes"
	"compress/flate"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"cryptodesk/internal/domain"
)

// Every persisted settings store is explicit. Never enumerate arbitrary files
// in the profile: it also contains lock files, browser profiles and executables.
// Add new application settings here when introducing another persisted store.
var settingLimits = map[string]int64{
	"candle-storage.json":            16 << 10,
	"comparison-view.json":           16 << 10,
	"comparison-snapshots.json":      16 << 10,
	"dukascopy-jforex.json":          16 << 10,
	"hyperliquid.json":               16 << 10,
	"hyperliquid-nonce.json":         16 << 10,
	"freecryptoapi.json":             16 << 10,
	"telegram-bot.json":              32 << 10,
	"predictions.json":               64 << 10,
	"screener.json":                  16 << 10,
	"screener-view.json":             4 << 20,
	"screener-analysis.json":         1 << 20,
	"screener-saved-conditions.json": 128 << 20,
	"screener-live-alerts.json":      64 << 20,
	"screener-downloads.json":        16 << 20,
	"trades.json":                    32 << 20,
}

var settingVersions = map[string]int{
	"comparison-view.json": 2, "comparison-snapshots.json": 1,
	"dukascopy-jforex.json": 1, "freecryptoapi.json": 1,
	"predictions.json": 1, "screener-view.json": 1,
	"screener-analysis.json": 1, "screener-saved-conditions.json": 1,
	"screener-live-alerts.json": 7, "screener-downloads.json": 3,
	"trades.json": 2,
}

var artifactRoots = map[string]string{
	"forecasts":              "predictions/forecasts",
	"hyperliquid-orders":     "hyperliquid-orders",
	"hyperliquid-transfers":  "hyperliquid-transfers",
	"dukascopy-trade-claims": "dukascopy-trade-claims",
	"trade-screens":          "trade-screens",
}

var fixedDataRoots = map[string]string{
	"chart-history":           "chart-history",
	"jforex-cache":            "jforex-cache",
	"screener-public-history": "screener-public-history",
	"screener-provider":       "screener-provider",
}

var defaultDataRoots = map[string]string{
	"candles-default":   "candles",
	"screener-default":  "screener",
	"models-default":    "predictions/models",
	"snapshots-default": "snapshots",
}

func settingsNames() []string {
	names := make([]string, 0, len(settingLimits))
	for name := range settingLimits {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func readRegular(filename string, limit int64) ([]byte, os.FileInfo, error) {
	before, err := os.Lstat(filename)
	if err != nil {
		return nil, nil, err
	}
	if !before.Mode().IsRegular() || before.Size() > limit || before.Size() < 0 {
		return nil, nil, ErrInvalidArchive
	}
	f, err := os.Open(filename)
	if err != nil {
		return nil, nil, err
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil || !os.SameFile(before, opened) {
		return nil, nil, ErrInvalidArchive
	}
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, nil, err
	}
	after, err := f.Stat()
	if err != nil || int64(len(data)) > limit || int64(len(data)) != before.Size() || !sameFileVersion(before, after) {
		return nil, nil, ErrInvalidArchive
	}
	return data, before, nil
}

func sameFileVersion(a, b os.FileInfo) bool {
	return a != nil && b != nil && os.SameFile(a, b) && a.Size() == b.Size() && a.ModTime().Equal(b.ModTime())
}

func jsonObject(data []byte) (map[string]any, error) {
	if !utf8.Valid(data) {
		return nil, ErrInvalidArchive
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var result map[string]any
	if dec.Decode(&result) != nil || result == nil || dec.Decode(new(any)) != io.EOF {
		return nil, ErrInvalidArchive
	}
	return result, nil
}

func validateSettingSyntax(name string, data []byte) error {
	limit, ok := settingLimits[name]
	if !ok || int64(len(data)) > limit {
		return ErrInvalidArchive
	}
	if name == "hyperliquid-nonce.json" {
		var nonce uint64
		if json.Unmarshal(data, &nonce) != nil {
			return ErrInvalidArchive
		}
		return nil
	}
	value, err := jsonObject(data)
	if err != nil {
		return err
	}
	if maxVersion, ok := settingVersions[name]; ok {
		version, ok := value["version"].(json.Number)
		if !ok {
			return ErrInvalidArchive
		}
		n, err := version.Int64()
		if err != nil || n < 1 || n > int64(maxVersion) {
			return ErrInvalidArchive
		}
	}
	return nil
}

func nestedString(value map[string]any, keys ...string) string {
	var current any = value
	for _, key := range keys {
		object, ok := current.(map[string]any)
		if !ok {
			return ""
		}
		current = object[key]
	}
	text, _ := current.(string)
	return text
}

func buildPlan(ctx context.Context, profile string, workspace []byte, includeData bool) (exportPlan, error) {
	var plan exportPlan
	if _, err := domain.DecodeWorkspace(workspace); err != nil {
		return plan, err
	}
	profile, err := filepath.Abs(profile)
	if err != nil {
		return plan, err
	}
	plan.manifest = manifest{Format: archiveFormat, Version: archiveVersion, CompleteSettings: true, IncludesData: includeData, Roots: []root{}, Files: []entry{}}
	plan.files = []sourceFile{{logical: "workspace.json", data: append([]byte(nil), workspace...)}}
	configs := map[string]map[string]any{}
	for _, name := range settingsNames() {
		if err := ctx.Err(); err != nil {
			return plan, err
		}
		filename := filepath.Join(profile, name)
		data, info, err := readRegular(filename, settingLimits[name])
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return plan, fmt.Errorf("Cannot read saved %s safely; no archive was exported", name)
		}
		if err := validateSetting(name, data); err != nil {
			return plan, fmt.Errorf("Saved %s is invalid or from a newer version; original settings were preserved", name)
		}
		plan.files = append(plan.files, sourceFile{logical: "settings/" + name, path: filename, info: info})
		// Only these small configuration documents contain filesystem roots. Large
		// saved analyses and credentials are not retained in the inventory heap.
		switch name {
		case "candle-storage.json", "screener.json", "screener-downloads.json", "predictions.json", "comparison-snapshots.json":
			configs[name], _ = jsonObject(data)
		}
	}
	addRoot := func(id, directory string, custom bool) error {
		if directory == "" {
			return errors.New("A configured data directory is empty")
		}
		absolute, err := filepath.Abs(directory)
		if err != nil {
			return err
		}
		absolute = filepath.Clean(absolute)
		if len(plan.manifest.Roots) >= maxRoots {
			return errors.New("The workspace refers to too many folders for one archive")
		}
		plan.manifest.Roots = append(plan.manifest.Roots, root{ID: id, Source: absolute})
		_, artifact := artifactRoots[id]
		if !includeData && !artifact {
			return nil
		}
		if custom && (absolute == profile || within(absolute, profile)) {
			return errors.New("Choose a dedicated data folder before exporting downloaded data")
		}
		st, err := os.Lstat(absolute)
		if errors.Is(err, os.ErrNotExist) {
			if custom && includeData {
				return fmt.Errorf("The configured %s data folder is missing; restore it or export without downloaded data", id)
			}
			return nil
		}
		if err != nil || !st.IsDir() || st.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("The %s data folder cannot be read safely", id)
		}
		prefix := "data/" + id
		if artifact {
			prefix = "artifacts/" + id
		}
		return filepath.WalkDir(absolute, func(filename string, item fs.DirEntry, walkErr error) error {
			if err := ctx.Err(); err != nil {
				return err
			}
			if walkErr != nil {
				return fmt.Errorf("Cannot read all files in the %s data folder", id)
			}
			if filename == absolute {
				return nil
			}
			relative, err := filepath.Rel(absolute, filename)
			if err != nil {
				return err
			}
			relative = filepath.ToSlash(relative)
			if ignoredDataPath(id, relative, item.IsDir()) {
				if item.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			if item.Type()&os.ModeSymlink != 0 {
				return fmt.Errorf("The %s data folder contains a symbolic link; export requires regular data files", id)
			}
			if item.IsDir() {
				return nil
			}
			info, err := item.Info()
			if err != nil || !info.Mode().IsRegular() {
				return fmt.Errorf("The %s data folder contains an unreadable or nonregular file", id)
			}
			if !safeRelative(relative) || info.Size() > maxFileBytes {
				return errors.New("A data filename or file size exceeds portable archive limits")
			}
			plan.files = append(plan.files, sourceFile{logical: prefix + "/" + relative, path: filename, info: info, sqlite: isSQLite(filename)})
			if len(plan.files) > maxFiles {
				return errors.New("The workspace contains too many files for one archive")
			}
			return nil
		})
	}
	keys := func(values map[string]string) []string {
		r := make([]string, 0, len(values))
		for key := range values {
			r = append(r, key)
		}
		sort.Strings(r)
		return r
	}
	for _, id := range keys(artifactRoots) {
		if err := addRoot(id, filepath.Join(profile, filepath.FromSlash(artifactRoots[id])), false); err != nil {
			return plan, err
		}
	}
	for _, id := range keys(fixedDataRoots) {
		if err := addRoot(id, filepath.Join(profile, filepath.FromSlash(fixedDataRoots[id])), false); err != nil {
			return plan, err
		}
	}
	for _, spec := range []struct {
		id, file string
		keys     []string
		fallback string
	}{
		{"candles", "candle-storage.json", []string{"directory"}, "candles"},
		{"screener", "screener.json", []string{"directory"}, "screener"},
		{"models", "predictions.json", []string{"settings", "modelDirectory"}, "predictions/models"},
		{"snapshots", "comparison-snapshots.json", []string{"directory"}, "snapshots"},
	} {
		value := nestedString(configs[spec.file], spec.keys...)
		fallback := filepath.Join(profile, filepath.FromSlash(spec.fallback))
		custom := value != "" && filepath.Clean(value) != fallback
		if value == "" {
			value = fallback
		}
		if err := addRoot(spec.id, value, custom); err != nil {
			return plan, err
		}
	}
	// An unfinished batch can refer to a previously selected download folder.
	// Include it as well as today's folder, without scanning unrelated paths.
	batch := nestedString(configs["screener-downloads.json"], "directory")
	if batch != "" {
		absolute, err := filepath.Abs(batch)
		if err != nil {
			return plan, err
		}
		duplicate := false
		for _, r := range plan.manifest.Roots {
			if r.ID == "screener" && r.Source == absolute {
				duplicate = true
			}
		}
		if !duplicate {
			if err := addRoot("screener-batch", absolute, true); err != nil {
				return plan, err
			}
		}
	}
	// Retain older default-folder downloads after a user selected a custom
	// destination. Existing settings/queue references additionally identify the
	// historical batch directories that the application still knows about.
	for _, id := range keys(defaultDataRoots) {
		candidate := filepath.Join(profile, filepath.FromSlash(defaultDataRoots[id]))
		duplicate := false
		for _, r := range plan.manifest.Roots {
			duplicate = duplicate || r.Source == candidate
		}
		if duplicate {
			continue
		}
		if st, err := os.Lstat(candidate); errors.Is(err, os.ErrNotExist) {
			continue
		} else if err != nil || !st.IsDir() {
			return plan, errors.New("An existing default data folder cannot be inspected safely")
		}
		if err := addRoot(id, candidate, false); err != nil {
			return plan, err
		}
	}
	directories := map[string]bool{}
	var referencedDirectories func(any)
	referencedDirectories = func(value any) {
		switch value := value.(type) {
		case map[string]any:
			for key, child := range value {
				if key == "directory" {
					if directory, ok := child.(string); ok && directory != "" {
						directories[directory] = true
					}
				}
				referencedDirectories(child)
			}
		case []any:
			for _, child := range value {
				referencedDirectories(child)
			}
		}
	}
	referencedDirectories(configs["screener-downloads.json"])
	additional := make([]string, 0, len(directories))
	for directory := range directories {
		additional = append(additional, directory)
	}
	sort.Strings(additional)
	next := 0
	for _, directory := range additional {
		candidate, err := filepath.Abs(directory)
		if err != nil {
			return plan, err
		}
		duplicate := false
		for _, r := range plan.manifest.Roots {
			duplicate = duplicate || r.Source == candidate
		}
		if duplicate {
			continue
		}
		if next >= 16 {
			return plan, errors.New("The download history refers to too many distinct folders for one archive")
		}
		if err := addRoot("screener-extra-"+strconv.Itoa(next), candidate, true); err != nil {
			return plan, err
		}
		next++
	}
	var total int64
	for _, file := range plan.files {
		size := int64(len(file.data))
		if file.info != nil {
			size = file.info.Size()
		}
		if size < 0 || size > maxFileBytes || total > maxTotalBytes-size {
			return plan, errors.New("The workspace exceeds the portable archive size limit")
		}
		total += size
	}
	sort.Slice(plan.files, func(i, j int) bool { return plan.files[i].logical < plan.files[j].logical })
	return plan, nil
}

func isSQLite(filename string) bool {
	ext := strings.ToLower(filepath.Ext(filename))
	return ext == ".sqlite3" || ext == ".sqlite" || ext == ".db"
}

func ignoredDataPath(id, relative string, directory bool) bool {
	name := strings.ToLower(path.Base(relative))
	if directory {
		switch name {
		case "node_modules", ".git", "__pycache__", "venv", ".venv", "runtime", "python", "jforex-runtime", "screener-runtime":
			return true
		}
		return strings.HasSuffix(name, ".lock") || strings.HasPrefix(name, ".cryptodesk-history-publication-")
	}
	if strings.HasSuffix(name, "-wal") || strings.HasSuffix(name, "-shm") || strings.HasSuffix(name, ".lock") || strings.HasSuffix(name, ".tmp") {
		return true
	}
	if id == "screener-provider" && (name == "waf-token.json" || name == "rate-limit.json") {
		return true
	}
	switch name {
	case "node", "python", "python3", "java":
		return true
	}
	switch strings.ToLower(path.Ext(name)) {
	case ".exe", ".dll", ".so", ".dylib", ".jar", ".class", ".whl", ".py", ".pyc", ".sh", ".bash", ".js", ".cjs", ".mjs", ".bat", ".cmd", ".ps1", ".vbs", ".desktop", ".appimage", ".zip", ".tar":
		return true
	}
	if id == "models" || id == "models-default" {
		switch strings.ToLower(path.Ext(name)) {
		case ".safetensors", ".json", ".txt", ".part":
			return false
		default:
			return true
		}
	}
	return false
}

func safeRelative(name string) bool {
	if name == "" || len(name) > 2048 || !utf8.ValidString(name) || strings.ContainsAny(name, "\\:\x00<>\"|?*") || strings.HasPrefix(name, "/") || path.Clean(name) != name || strings.ContainsFunc(name, unicode.IsControl) {
		return false
	}
	parts := strings.Split(name, "/")
	if len(parts) > 40 {
		return false
	}
	for _, part := range parts {
		if part == "" || part == "." || part == ".." || strings.HasSuffix(part, ".") || strings.HasSuffix(part, " ") {
			return false
		}
		base := strings.ToUpper(strings.SplitN(part, ".", 2)[0])
		switch base {
		case "CON", "PRN", "AUX", "NUL", "COM1", "COM2", "COM3", "COM4", "COM5", "COM6", "COM7", "COM8", "COM9", "LPT1", "LPT2", "LPT3", "LPT4", "LPT5", "LPT6", "LPT7", "LPT8", "LPT9":
			return false
		}
	}
	return true
}

func within(parent, child string) bool {
	rel, err := filepath.Rel(parent, child)
	return err == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

// Estimate samples up to 16 MiB spread across the inventory. It never writes a
// plaintext export or reads every gigabyte just to display a size in Settings.
func Estimate(ctx context.Context, profile string, workspace []byte, includeData bool) (SizeEstimate, error) {
	plan, err := buildPlan(ctx, profile, workspace, includeData)
	if err != nil {
		return SizeEstimate{}, err
	}
	result := SizeEstimate{FileCount: len(plan.files)}
	var rawSample, compressedSample int64
	stride := max(1, len(plan.files)/64)
	for index, file := range plan.files {
		if err := ctx.Err(); err != nil {
			return SizeEstimate{}, err
		}
		size := int64(len(file.data))
		if file.info != nil {
			size = file.info.Size()
		}
		if strings.HasPrefix(file.logical, "data/") {
			result.DataBytes += size
		} else {
			result.SettingsBytes += size
		}
		if index%stride != 0 || rawSample >= 16<<20 || size == 0 {
			continue
		}
		var reader io.Reader = bytes.NewReader(file.data)
		var f *os.File
		if file.path != "" {
			f, err = os.Open(file.path)
			if err != nil {
				return SizeEstimate{}, errors.New("A workspace data file could not be read for the size estimate")
			}
			reader = f
		}
		var buffer bytes.Buffer
		compressor, _ := flate.NewWriter(&buffer, flate.DefaultCompression)
		n, copyErr := io.Copy(compressor, io.LimitReader(reader, min(size, 256<<10)))
		closeErr := compressor.Close()
		if f != nil {
			_ = f.Close()
		}
		if copyErr != nil || closeErr != nil {
			return SizeEstimate{}, errors.New("Could not estimate workspace compression")
		}
		rawSample += n
		compressedSample += int64(buffer.Len())
	}
	ratio := 1.0
	if rawSample > 0 {
		ratio = math.Min(1.05, float64(compressedSample)/float64(rawSample))
	}
	total := result.SettingsBytes + result.DataBytes
	// ZIP salt/HMAC/headers, chunk names and encrypted inventory metadata.
	result.EstimatedZipBytes = int64(math.Ceil(float64(total)*ratio)) + int64(result.FileCount)*450 + (total/chunkBytes+1)*200 + 1024
	return result, nil
}
