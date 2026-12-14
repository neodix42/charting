package portable

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"cryptodesk/internal/domain"
	"cryptodesk/internal/storage"
)

type installOperation struct {
	Target  string `json:"target"`
	Source  string `json:"source"`
	Existed bool   `json:"existed"`
}
type installJournal struct {
	Version    int                `json:"version"`
	ID         string             `json:"id"`
	Operations []installOperation `json:"operations"`
}

// ApplyPending must run while the Store holds the single-instance lock, before
// constructing any managers or starting autosave/download/feed workers.
func ApplyPending(ctx context.Context, store *storage.Store) (bool, error) {
	profile := store.Directory()
	data, _, err := readRegular(filepath.Join(profile, pendingName), 4096)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	var descriptor pending
	if err = decodeStrict(data, &descriptor); err != nil || descriptor.Version != 1 || !validID(descriptor.ID) {
		return false, ErrInvalidArchive
	}
	p := PreparedImport{profile: profile, id: descriptor.ID, directory: filepath.Join(profile, ".portable-stage-"+descriptor.ID), committed: true}
	applied, err := store.PortableImportApplied(p.id)
	if err != nil {
		return false, err
	}
	if applied {
		return true, p.finish()
	}
	if st, err := os.Lstat(p.directory); err != nil || !st.IsDir() || st.Mode()&os.ModeSymlink != 0 {
		return false, ErrInvalidArchive
	}
	manifestData, _, err := readRegular(filepath.Join(p.directory, "manifest.json"), manifestBytes)
	if err != nil {
		return false, err
	}
	if err = decodeStrict(manifestData, &p.manifest); err != nil {
		return false, ErrInvalidArchive
	}
	if err = validateManifest(p.manifest, false); err != nil {
		return false, err
	}
	if !p.manifest.CompleteSettings && (len(p.manifest.Files) != 1 || p.manifest.Files[0].Path != "workspace.json" || p.manifest.IncludesData || len(p.manifest.Roots) != 0) {
		return false, ErrInvalidArchive
	}
	if err = p.recoverInterrupted(); err != nil {
		return false, err
	}
	if err = p.verifyStaged(ctx); err != nil {
		return false, err
	}
	workspaceData, _, err := readRegular(filepath.Join(p.directory, "files", "workspace.json"), domain.MaxImportBytes)
	if err != nil {
		return false, err
	}
	workspace, err := domain.DecodeWorkspace(workspaceData)
	if err != nil {
		return false, ErrInvalidArchive
	}
	loaded, err := store.Load()
	if err != nil {
		var recovery *storage.RecoveryError
		if !errors.As(err, &recovery) || loaded.Revision < 1 {
			return false, err
		}
	}
	operations, err := p.buildInstallation(ctx)
	if err != nil {
		return false, err
	}
	backup := filepath.Join(profile, "portable-backups", p.id)
	if err = safeParents(profile, filepath.Join(backup, "before")); err != nil {
		return false, err
	}
	if err = os.MkdirAll(filepath.Join(backup, "before"), 0700); err != nil {
		return false, err
	}
	syncDirectory(profile)
	syncDirectory(filepath.Dir(backup))
	syncDirectory(backup)
	// This additional readable backup is private and survives the ordinary
	// rolling five-workspace backup limit. Credentials remain mode 0600.
	if old, exportErr := store.Export(); exportErr == nil {
		if err = privateWrite(filepath.Join(backup, "workspace-before.json"), old); err != nil {
			return false, err
		}
	}
	for i := range operations {
		target := filepath.Join(profile, filepath.FromSlash(operations[i].Target))
		if err = safeParents(profile, target); err != nil {
			return false, err
		}
		st, statErr := os.Lstat(target)
		if statErr == nil {
			if st.Mode()&os.ModeSymlink != 0 || !st.Mode().IsRegular() && !st.IsDir() {
				return false, errors.New("An import destination is not a regular file or directory; existing profile was preserved")
			}
			operations[i].Existed = true
		} else if !errors.Is(statErr, os.ErrNotExist) {
			return false, statErr
		}
	}
	journal := installJournal{Version: 1, ID: p.id, Operations: operations}
	encoded, _ := json.Marshal(journal)
	if err = privateWrite(filepath.Join(p.directory, "transaction.json"), encoded); err != nil {
		return false, err
	}
	// Keep the backup map after successful publication so a person can identify
	// both replaced files and source-default settings removed by the import.
	if err = privateWrite(filepath.Join(backup, "transaction.json"), encoded); err != nil {
		return false, err
	}
	rollback := func(cause error) (bool, error) {
		if rollbackErr := p.rollback(journal); rollbackErr != nil {
			return false, fmt.Errorf("Workspace import was interrupted; its private backup has been retained: %w", errors.Join(cause, rollbackErr))
		}
		_ = os.Remove(filepath.Join(p.directory, "transaction.json"))
		return false, cause
	}
	for _, operation := range operations {
		if err = ctx.Err(); err != nil {
			return rollback(err)
		}
		target := filepath.Join(profile, filepath.FromSlash(operation.Target))
		if operation.Existed {
			old := filepath.Join(backup, "before", filepath.FromSlash(operation.Target))
			if err = os.MkdirAll(filepath.Dir(old), 0700); err != nil {
				return rollback(err)
			}
			if err = os.Rename(target, old); err != nil {
				return rollback(err)
			}
			// Make both sides durable before the database commit or interrupted
			// recovery can depend on this private copy of the previous profile.
			syncDirectory(filepath.Dir(old))
			syncDirectory(filepath.Dir(target))
		}
	}
	for _, operation := range operations {
		if err = ctx.Err(); err != nil {
			return rollback(err)
		}
		if operation.Source == "" {
			continue
		}
		target := filepath.Join(profile, filepath.FromSlash(operation.Target))
		if err = os.MkdirAll(filepath.Dir(target), 0700); err != nil {
			return rollback(err)
		}
		if err = os.Rename(filepath.Join(p.directory, "install", filepath.FromSlash(operation.Source)), target); err != nil {
			return rollback(err)
		}
		syncDirectory(filepath.Dir(target))
	}
	if _, err = store.ImportPortable(loaded.Revision, workspace, p.id); err != nil {
		// A failed commit acknowledgement is not proof the transaction rolled
		// back. Resolve its durable marker before touching installed settings.
		committed, checkErr := store.PortableImportApplied(p.id)
		if checkErr != nil {
			return false, errors.Join(err, checkErr)
		}
		if !committed {
			return rollback(err)
		}
	}
	return true, p.finish()
}

func decodeStrict(data []byte, value any) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if decoder.Decode(value) != nil || decoder.Decode(new(any)) != io.EOF {
		return ErrInvalidArchive
	}
	return nil
}

func (p *PreparedImport) finish() error {
	if err := os.Remove(filepath.Join(p.profile, pendingName)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	syncDirectory(p.profile)
	return os.RemoveAll(p.directory)
}

func (p *PreparedImport) recoverInterrupted() error {
	data, _, err := readRegular(filepath.Join(p.directory, "transaction.json"), 1<<20)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var journal installJournal
	if decodeStrict(data, &journal) != nil || journal.Version != 1 || journal.ID != p.id {
		return ErrInvalidArchive
	}
	if err = p.validateJournal(journal); err != nil {
		return err
	}
	if err = p.rollback(journal); err != nil {
		return err
	}
	return os.Remove(filepath.Join(p.directory, "transaction.json"))
}

func (p *PreparedImport) validateJournal(journal installJournal) error {
	expected := p.expectedTargets()
	seen := map[string]bool{}
	for _, operation := range journal.Operations {
		if !safeRelative(operation.Target) || seen[operation.Target] || !expected[operation.Target] || operation.Source != "" && !safeRelative(operation.Source) {
			return ErrInvalidArchive
		}
		seen[operation.Target] = true
	}
	if len(seen) != len(expected) {
		return ErrInvalidArchive
	}
	return nil
}

func (p *PreparedImport) rollback(journal installJournal) error {
	if err := p.validateJournal(journal); err != nil {
		return err
	}
	backup := filepath.Join(p.profile, "portable-backups", p.id, "before")
	for i := len(journal.Operations) - 1; i >= 0; i-- {
		operation := journal.Operations[i]
		target := filepath.Join(p.profile, filepath.FromSlash(operation.Target))
		if err := safeParents(p.profile, target); err != nil {
			return err
		}
		old := filepath.Join(backup, filepath.FromSlash(operation.Target))
		if err := safeParents(p.profile, old); err != nil {
			return err
		}
		if operation.Existed {
			if _, err := os.Lstat(old); errors.Is(err, os.ErrNotExist) {
				continue
			} else if err != nil {
				return err
			}
			if err := os.RemoveAll(target); err != nil {
				return err
			}
			if err := os.MkdirAll(filepath.Dir(target), 0700); err != nil {
				return err
			}
			if err := os.Rename(old, target); err != nil {
				return err
			}
			syncDirectory(filepath.Dir(old))
		} else {
			if err := os.RemoveAll(target); err != nil {
				return err
			}
		}
		syncDirectory(filepath.Dir(target))
	}
	return nil
}

func (p *PreparedImport) verifyStaged(ctx context.Context) error {
	for _, item := range p.manifest.Files {
		if err := ctx.Err(); err != nil {
			return err
		}
		filename := filepath.Join(p.directory, "files", filepath.FromSlash(item.Path))
		if err := safeParents(p.directory, filename); err != nil {
			return err
		}
		st, err := os.Lstat(filename)
		if err != nil || !st.Mode().IsRegular() || st.Size() != item.Size {
			return ErrInvalidArchive
		}
		f, err := os.Open(filename)
		if err != nil {
			return err
		}
		hash := sha256.New()
		_, copyErr := io.Copy(hash, contextReader{ctx, f})
		closeErr := f.Close()
		if copyErr != nil {
			return copyErr
		}
		if closeErr != nil {
			return closeErr
		}
		if hex.EncodeToString(hash.Sum(nil)) != item.SHA256 {
			return ErrInvalidArchive
		}
		if err = validateStagedFile(item, filename); err != nil {
			return err
		}
	}
	return nil
}

// These paths are generated exclusively by CryptoDesk. The archived root.Source
// strings are used only to translate references, never as write destinations.
func (p *PreparedImport) rootDestination(id string) string {
	if relative, ok := artifactRoots[id]; ok {
		return filepath.Join(p.profile, filepath.FromSlash(relative))
	}
	if relative, ok := fixedDataRoots[id]; ok {
		return filepath.Join(p.profile, filepath.FromSlash(relative))
	}
	if relative, ok := defaultDataRoots[id]; ok {
		return filepath.Join(p.profile, filepath.FromSlash(relative))
	}
	setting := map[string]string{"candles": "candle-storage.json", "screener": "screener.json", "models": "predictions.json", "snapshots": "comparison-snapshots.json"}[id]
	if setting != "" {
		present := false
		for _, item := range p.manifest.Files {
			if item.Path == "settings/"+setting {
				present = true
			}
		}
		if !present {
			defaults := map[string]string{"candles": "candles", "screener": "screener", "models": "predictions/models", "snapshots": "snapshots"}
			return filepath.Join(p.profile, filepath.FromSlash(defaults[id]))
		}
	}
	return filepath.Join(p.profile, "imported-data", p.id, id)
}

func (p *PreparedImport) expectedTargets() map[string]bool {
	result := map[string]bool{}
	if !p.manifest.CompleteSettings {
		return result
	}
	for _, name := range settingsNames() {
		result[name] = true
	}
	for _, root := range p.manifest.Roots {
		_, artifact := artifactRoots[root.ID]
		if !artifact && !p.manifest.IncludesData {
			continue
		}
		relative, _ := filepath.Rel(p.profile, p.rootDestination(root.ID))
		result[filepath.ToSlash(relative)] = true
	}
	return result
}

func (p *PreparedImport) buildInstallation(ctx context.Context) ([]installOperation, error) {
	directory := filepath.Join(p.directory, "install")
	if err := os.RemoveAll(directory); err != nil {
		return nil, err
	}
	if err := os.Mkdir(directory, 0700); err != nil {
		return nil, err
	}
	if !p.manifest.CompleteSettings {
		return []installOperation{}, nil
	}
	ops := map[string]string{}
	for _, name := range settingsNames() {
		ops[name] = ""
	}
	for _, root := range p.manifest.Roots {
		_, artifact := artifactRoots[root.ID]
		if !artifact && !p.manifest.IncludesData {
			continue
		}
		prefix := "data/"
		if artifact {
			prefix = "artifacts/"
		}
		source := prefix + root.ID
		if err := os.MkdirAll(filepath.Join(directory, filepath.FromSlash(source)), 0700); err != nil {
			return nil, err
		}
		target, _ := filepath.Rel(p.profile, p.rootDestination(root.ID))
		ops[filepath.ToSlash(target)] = source
	}
	for _, item := range p.manifest.Files {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if item.Path == "workspace.json" {
			continue
		}
		source := filepath.Join(p.directory, "files", filepath.FromSlash(item.Path))
		target := filepath.Join(directory, filepath.FromSlash(item.Path))
		if strings.HasPrefix(item.Path, "settings/") {
			name := strings.TrimPrefix(item.Path, "settings/")
			data, _, err := readRegular(source, settingLimits[name])
			if err != nil {
				return nil, err
			}
			data, err = p.rewriteSetting(name, data)
			if err != nil {
				return nil, err
			}
			if err = validateSetting(name, data); err != nil {
				return nil, fmt.Errorf("Imported %s is invalid; existing settings were preserved", name)
			}
			if err = privateWrite(target, data); err != nil {
				return nil, err
			}
			ops[name] = item.Path
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0700); err != nil {
			return nil, err
		}
		// Staging and installation share a filesystem. Immutable hardlinks avoid
		// duplicating multi-gigabyte downloads during the transactional publish.
		if err := os.Link(source, target); err != nil {
			return nil, err
		}
		if path.Ext(item.Path) == ".json" && item.Size <= 128<<20 {
			data, _, err := readRegular(source, 128<<20)
			if err != nil {
				return nil, err
			}
			var value any
			decoder := json.NewDecoder(bytes.NewReader(data))
			decoder.UseNumber()
			if decoder.Decode(&value) == nil {
				changed, err := p.rewritePaths(value)
				if err != nil {
					return nil, err
				}
				if changed {
					encoded, err := json.Marshal(value)
					if err != nil {
						return nil, err
					}
					if err = privateWrite(target, encoded); err != nil {
						return nil, err
					}
				}
			}
		}
	}
	if err := p.rebaseScreenerMetadata(directory); err != nil {
		return nil, err
	}
	result := make([]installOperation, 0, len(ops))
	for _, target := range sortedEntries(ops) {
		result = append(result, installOperation{Target: target, Source: ops[target]})
	}
	return result, nil
}

func (p *PreparedImport) rewriteSetting(name string, data []byte) ([]byte, error) {
	if name == "hyperliquid-nonce.json" {
		return data, nil
	}
	value, err := jsonObject(data)
	if err != nil {
		return nil, err
	}
	// Direct preferences always map to their declared application data root,
	// including Windows-to-Linux transfers and data-free settings imports.
	switch name {
	case "candle-storage.json":
		value["directory"] = p.rootDestination("candles")
	case "screener.json":
		value["directory"] = p.rootDestination("screener")
	case "comparison-snapshots.json":
		value["directory"] = p.rootDestination("snapshots")
	case "predictions.json":
		if settings, ok := value["settings"].(map[string]any); ok {
			settings["modelDirectory"] = p.rootDestination("models")
		}
	}
	// Data-free imports retain the queue's selection/history but cannot claim
	// absent CSVs as completed or restart an omitted download checkpoint.
	if name == "screener-downloads.json" && !p.manifest.IncludesData {
		if jobs, ok := value["jobs"].([]any); ok {
			for _, raw := range jobs {
				if job, ok := raw.(map[string]any); ok {
					job["outputPath"] = ""
					job["status"] = "cancelled"
					job["message"] = "Downloaded data was not included in this workspace import"
				}
			}
		}
		value["publication"] = map[string]any{}
		if overnight, ok := value["overnight"].(map[string]any); ok {
			overnight["owner"] = ""
			if runs, ok := overnight["runs"].([]any); ok {
				for _, raw := range runs {
					if run, ok := raw.(map[string]any); ok {
						run["status"] = "cancelled"
						run["retryAt"] = json.Number("0")
					}
				}
			}
		}
	}
	if _, err = p.rewritePaths(value); err != nil {
		return nil, err
	}
	return json.Marshal(value)
}

func portablePath(value string) string {
	return strings.TrimSuffix(strings.ReplaceAll(value, "\\", "/"), "/")
}
func absolutePortablePath(value string) bool {
	v := portablePath(value)
	return strings.HasPrefix(v, "/") || len(v) > 2 && v[1] == ':' && v[2] == '/'
}

func (p *PreparedImport) mapPath(value string) (string, bool) {
	if value == "" {
		return value, true
	}
	// Values already rewritten to a destination must not be remapped twice.
	for _, r := range p.manifest.Roots {
		destination := p.rootDestination(r.ID)
		if value == destination || within(destination, value) {
			return value, true
		}
	}
	normalized := portablePath(value)
	roots := append([]root(nil), p.manifest.Roots...)
	sort.SliceStable(roots, func(i, j int) bool { return len(roots[i].Source) > len(roots[j].Source) })
	for _, r := range roots {
		from := portablePath(r.Source)
		candidate := normalized
		compareFrom := from
		if len(from) > 1 && from[1] == ':' {
			candidate = strings.ToLower(candidate)
			compareFrom = strings.ToLower(compareFrom)
		}
		if candidate == compareFrom || strings.HasPrefix(candidate, compareFrom+"/") {
			relative := strings.TrimPrefix(normalized[len(from):], "/")
			if relative != "" && !safeRelative(relative) {
				return "", false
			}
			return filepath.Join(p.rootDestination(r.ID), filepath.FromSlash(relative)), true
		}
	}
	return value, !absolutePortablePath(value)
}

func (p *PreparedImport) rewritePaths(value any) (bool, error) {
	changed := false
	switch object := value.(type) {
	case map[string]any:
		for key, item := range object {
			switch key {
			case "directory", "modelDirectory", "outputPath", "historyDirectory", "sourceDirectory", "sourcePath", "input", "path":
				if text, ok := item.(string); ok {
					mapped, valid := p.mapPath(text)
					if !valid {
						return false, errors.New("An imported data reference has no portable directory mapping")
					}
					if mapped != text {
						object[key] = mapped
						changed = true
					}
					continue
				}
			}
			child, err := p.rewritePaths(item)
			if err != nil {
				return false, err
			}
			changed = changed || child
		}
	case []any:
		for _, item := range object {
			child, err := p.rewritePaths(item)
			if err != nil {
				return false, err
			}
			changed = changed || child
		}
	}
	return changed, nil
}

func (p *PreparedImport) rebaseScreenerMetadata(installation string) error {
	for _, r := range p.manifest.Roots {
		if r.ID != "screener" && r.ID != "screener-batch" && r.ID != "screener-default" && !strings.HasPrefix(r.ID, "screener-extra-") {
			continue
		}
		folder := filepath.Join(installation, "data", r.ID, ".cryptodesk-screener-metadata")
		files, err := os.ReadDir(folder)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		for _, file := range files {
			if file.IsDir() || filepath.Ext(file.Name()) != ".json" {
				continue
			}
			filename := filepath.Join(folder, file.Name())
			data, _, err := readRegular(filename, 1<<20)
			if err != nil {
				return err
			}
			value, err := jsonObject(data)
			if err != nil {
				return ErrInvalidArchive
			}
			name, _ := value["filename"].(string)
			if !safeRelative(name) || strings.Contains(name, "/") {
				return ErrInvalidArchive
			}
			sum := sha256.Sum256([]byte(filepath.Join(p.rootDestination(r.ID), name)))
			destination := filepath.Join(folder, hex.EncodeToString(sum[:])+".json")
			if destination != filename {
				if _, err = os.Lstat(destination); err == nil {
					return ErrInvalidArchive
				} else if !errors.Is(err, os.ErrNotExist) {
					return err
				}
				if err = os.Rename(filename, destination); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// Check every destination ancestor rather than merely cleaning the ZIP member.
// An existing symlink inside an otherwise valid profile must never redirect an
// import into another folder on the destination computer.
func safeParents(base, target string) error {
	rel, err := filepath.Rel(base, target)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return ErrInvalidArchive
	}
	current := base
	if st, err := os.Lstat(current); err != nil || !st.IsDir() || st.Mode()&os.ModeSymlink != 0 {
		return ErrInvalidArchive
	}
	parts := strings.Split(rel, string(filepath.Separator))
	for _, part := range parts[:len(parts)-1] {
		current = filepath.Join(current, part)
		st, err := os.Lstat(current)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		if !st.IsDir() || st.Mode()&os.ModeSymlink != 0 {
			return errors.New("Workspace import refused a symbolic link or non-directory destination")
		}
	}
	return nil
}
