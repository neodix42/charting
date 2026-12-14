package portable

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"cryptodesk/internal/domain"
	"github.com/yeka/zip"
)

type contextReader struct {
	ctx context.Context
	r   io.Reader
}

func (r contextReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.r.Read(p)
}

func randomID() (string, error) {
	var id [16]byte
	_, err := rand.Read(id[:])
	return hex.EncodeToString(id[:]), err
}
func validID(id string) bool {
	data, err := hex.DecodeString(id)
	return err == nil && len(data) == 16 && id == strings.ToLower(id)
}

// Export always encrypts every ZIP member, including the inventory. Generic
// member names reveal neither account names nor local filesystem paths.
func Export(ctx context.Context, profile string, workspace []byte, destination, password string, includeData bool) error {
	if utf8.RuneCountInString(password) < 8 || len(password) > 1024 || !utf8.ValidString(password) || strings.TrimSpace(password) == "" {
		return ErrWeakPassword
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	plan, err := buildPlan(ctx, profile, workspace, includeData)
	if err != nil {
		return err
	}
	destination, err = filepath.Abs(destination)
	if err != nil {
		return err
	}
	if !strings.EqualFold(filepath.Ext(destination), ".zip") {
		return errors.New("Choose a filename ending in .zip.")
	}
	stage, err := os.MkdirTemp(profile, ".portable-export-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	output, err := os.CreateTemp(filepath.Dir(destination), ".cryptodesk-export-*.zip")
	if err != nil {
		return err
	}
	temporary := output.Name()
	defer os.Remove(temporary)
	defer output.Close()
	writer := zip.NewWriter(output)
	buffer := make([]byte, chunkBytes)
	members := 0
	for _, source := range plan.files {
		if err := ctx.Err(); err != nil {
			return err
		}
		if source.path == destination {
			continue
		}
		var reader io.Reader = bytes.NewReader(source.data)
		var opened *os.File
		var sourceInfo os.FileInfo
		filename := source.path
		if source.sqlite {
			filename, err = snapshotSQLite(ctx, source.path, stage)
			if err != nil {
				return err
			}
		}
		if filename != "" {
			before, statErr := os.Lstat(filename)
			if statErr != nil || !before.Mode().IsRegular() {
				return errors.New("A workspace data file changed during export; retry when downloads are idle")
			}
			opened, err = os.Open(filename)
			if err != nil {
				return err
			}
			sourceInfo, err = opened.Stat()
			if err != nil || !os.SameFile(before, sourceInfo) {
				_ = opened.Close()
				return errors.New("A workspace data file changed during export")
			}
			if !source.sqlite && !sameFileVersion(source.info, sourceInfo) {
				_ = opened.Close()
				return errors.New("A workspace data file changed during export; retry when downloads are idle")
			}
			reader = opened
		}
		item, writeErr := writeFileChunks(ctx, writer, source.logical, reader, password, buffer, &members)
		if source.info != nil {
			item.Modified = source.info.ModTime().UnixNano()
		}
		if opened != nil {
			after, statErr := opened.Stat()
			closeErr := opened.Close()
			if writeErr == nil && (statErr != nil || !sameFileVersion(sourceInfo, after)) {
				writeErr = errors.New("A workspace data file changed during export; retry when downloads are idle")
			}
			if writeErr == nil {
				writeErr = closeErr
			}
		}
		if source.sqlite {
			_ = os.Remove(filename)
		}
		if writeErr != nil {
			return writeErr
		}
		plan.manifest.Files = append(plan.manifest.Files, item)
	}
	if err = validateManifest(plan.manifest, true); err != nil {
		return errors.New("The workspace cannot be represented safely in a portable ZIP archive")
	}
	encoded, err := json.Marshal(plan.manifest)
	if err != nil {
		return err
	}
	if int64(len(encoded)) > manifestBytes {
		return errors.New("The workspace inventory exceeds the portable archive limit")
	}
	w, err := writer.Encrypt(manifestName, password, zip.AES256Encryption)
	if err != nil {
		return err
	}
	if _, err = w.Write(encoded); err != nil {
		return err
	}
	if err = writer.Close(); err != nil {
		return err
	}
	if err = output.Sync(); err != nil {
		return err
	}
	if err = output.Close(); err != nil {
		return err
	}
	if err = os.Rename(temporary, destination); err != nil {
		return err
	}
	syncDirectory(filepath.Dir(destination))
	return nil
}

func writeFileChunks(ctx context.Context, writer *zip.Writer, name string, reader io.Reader, password string, buffer []byte, members *int) (entry, error) {
	item := entry{Path: name, Chunks: []chunk{}}
	hash := sha256.New()
	for {
		n, err := io.ReadFull(contextReader{ctx, reader}, buffer)
		if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
			return item, err
		}
		if n == 0 && len(item.Chunks) > 0 {
			break
		}
		if *members >= maxMembers {
			return item, errors.New("The workspace contains too many archive chunks")
		}
		name := fmt.Sprintf("payload/%08d", *members)
		*members++
		w, writeErr := writer.Encrypt(name, password, zip.AES256Encryption)
		if writeErr != nil {
			return item, writeErr
		}
		if _, writeErr = w.Write(buffer[:n]); writeErr != nil {
			return item, writeErr
		}
		_, _ = hash.Write(buffer[:n])
		sum := sha256.Sum256(buffer[:n])
		item.Chunks = append(item.Chunks, chunk{Name: name, Size: int64(n), SHA256: hex.EncodeToString(sum[:])})
		item.Size += int64(n)
		if item.Size > maxFileBytes {
			return item, errors.New("A workspace file exceeds the portable archive size limit")
		}
		if err == io.EOF || err == io.ErrUnexpectedEOF {
			break
		}
	}
	item.SHA256 = hex.EncodeToString(hash.Sum(nil))
	return item, nil
}

func syncDirectory(directory string) {
	if f, err := os.Open(directory); err == nil {
		_ = f.Sync()
		_ = f.Close()
	}
}

// Inspect only recognizes the container type; it never exposes archive content.
func Inspect(filename string) (Inspection, error) {
	f, err := os.Open(filename)
	if err != nil {
		return Inspection{}, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxTotalBytes {
		return Inspection{}, ErrInvalidArchive
	}
	var magic [4]byte
	n, _ := f.Read(magic[:])
	if n == 4 && bytes.Equal(magic[:], []byte{'P', 'K', 3, 4}) {
		return Inspection{PasswordRequired: true}, nil
	}
	if info.Size() > domain.MaxImportBytes {
		return Inspection{}, ErrInvalidArchive
	}
	if _, err = f.Seek(0, io.SeekStart); err != nil {
		return Inspection{}, err
	}
	data, err := io.ReadAll(io.LimitReader(f, domain.MaxImportBytes+1))
	if err != nil {
		return Inspection{}, err
	}
	if _, err = domain.DecodeWorkspace(data); err != nil {
		return Inspection{}, ErrInvalidArchive
	}
	return Inspection{}, nil
}

func PrepareImport(ctx context.Context, profile, filename, password string) (prepared *PreparedImport, err error) {
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	inspection, err := Inspect(filename)
	if err != nil {
		return nil, err
	}
	if inspection.PasswordRequired && password == "" {
		return nil, ErrPasswordRequired
	}
	if len(password) > 1024 {
		return nil, ErrPassword
	}
	profile, err = filepath.Abs(profile)
	if err != nil {
		return nil, err
	}
	if _, err = os.Lstat(filepath.Join(profile, pendingName)); err == nil {
		return nil, ErrPending
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	id, err := randomID()
	if err != nil {
		return nil, err
	}
	directory := filepath.Join(profile, ".portable-stage-"+id)
	if err = os.Mkdir(directory, 0700); err != nil {
		return nil, err
	}
	prepared = &PreparedImport{profile: profile, id: id, directory: directory}
	cleanup := prepared
	defer func() {
		if err != nil {
			_ = cleanup.Close()
			prepared = nil
		}
	}()
	if !inspection.PasswordRequired {
		var data []byte
		data, _, err = readRegular(filename, domain.MaxImportBytes)
		if err != nil {
			return nil, err
		}
		var w domain.Workspace
		w, err = domain.DecodeWorkspace(data)
		if err != nil {
			return nil, ErrInvalidArchive
		}
		sum := sha256.Sum256(data)
		prepared.manifest = manifest{Format: archiveFormat, Version: archiveVersion, Roots: []root{}, Files: []entry{{Path: "workspace.json", Size: int64(len(data)), SHA256: hex.EncodeToString(sum[:])}}}
		if err = privateWrite(filepath.Join(directory, "files", "workspace.json"), data); err != nil {
			return nil, err
		}
		prepared.preview = preview(w, false)
	} else {
		if err = prepared.readArchive(ctx, filename, password); err != nil {
			return nil, err
		}
	}
	encoded, marshalErr := json.Marshal(prepared.manifest)
	if marshalErr != nil {
		return nil, marshalErr
	}
	if err = privateWrite(filepath.Join(directory, "manifest.json"), encoded); err != nil {
		return nil, err
	}
	return prepared, nil
}

func preview(w domain.Workspace, data bool) ImportPreview {
	p := ImportPreview{Tabs: len(w.Tabs), IncludesData: data}
	for _, tab := range w.Tabs {
		p.Charts += len(tab.Charts)
	}
	return p
}

func (p *PreparedImport) readArchive(ctx context.Context, filename, password string) error {
	r, err := zip.OpenReader(filename)
	if err != nil {
		return ErrInvalidArchive
	}
	defer r.Close()
	if len(r.File) < 2 || len(r.File) > maxMembers+1 {
		return ErrInvalidArchive
	}
	members := map[string]*zip.File{}
	for _, file := range r.File {
		if !file.Mode().IsRegular() || file.Flags&1 == 0 || !aes256(file.Extra) || !safeRelative(file.Name) {
			return ErrInvalidArchive
		}
		if file.Method != zip.Deflate && file.Method != zip.Store {
			return ErrInvalidArchive
		}
		limit := chunkBytes
		if file.Name == manifestName {
			limit = manifestBytes
		} else if !validMemberName(file.Name) {
			return ErrInvalidArchive
		}
		if file.UncompressedSize64 > uint64(limit) || file.CompressedSize64 < 28 || file.CompressedSize64 > uint64(limit+(limit/100)+65536) {
			return ErrInvalidArchive
		}
		key := strings.ToLower(file.Name)
		if _, exists := members[key]; exists {
			return ErrInvalidArchive
		}
		members[key] = file
	}
	file := members[manifestName]
	if file == nil {
		return ErrInvalidArchive
	}
	encoded, err := readEncrypted(file, password, manifestBytes)
	if err != nil {
		return err
	}
	dec := json.NewDecoder(bytes.NewReader(encoded))
	dec.DisallowUnknownFields()
	if dec.Decode(&p.manifest) != nil || dec.Decode(new(any)) != io.EOF {
		return ErrInvalidArchive
	}
	if err = validateManifest(p.manifest, true); err != nil {
		return err
	}
	used := map[string]bool{manifestName: true}
	for _, item := range p.manifest.Files {
		if err = ctx.Err(); err != nil {
			return err
		}
		target := filepath.Join(p.directory, "files", filepath.FromSlash(item.Path))
		if err = os.MkdirAll(filepath.Dir(target), 0700); err != nil {
			return err
		}
		output, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			return err
		}
		hash := sha256.New()
		var count int64
		for _, part := range item.Chunks {
			if err = ctx.Err(); err != nil {
				break
			}
			member := members[part.Name]
			if member == nil || used[part.Name] || uint64(part.Size) != member.UncompressedSize64 {
				err = ErrInvalidArchive
				break
			}
			used[part.Name] = true
			var content []byte
			content, err = readEncrypted(member, password, chunkBytes)
			if err != nil {
				break
			}
			sum := sha256.Sum256(content)
			if int64(len(content)) != part.Size || hex.EncodeToString(sum[:]) != part.SHA256 {
				err = ErrPassword
				break
			}
			n, writeErr := io.MultiWriter(output, hash).Write(content)
			count += int64(n)
			if writeErr != nil {
				err = writeErr
				break
			}
		}
		if err == nil && (count != item.Size || hex.EncodeToString(hash.Sum(nil)) != item.SHA256) {
			err = ErrPassword
		}
		if err == nil {
			err = output.Sync()
		}
		closeErr := output.Close()
		if err == nil {
			err = closeErr
		}
		if err != nil {
			return err
		}
		if item.Modified != 0 {
			modified := time.Unix(0, item.Modified)
			if err = os.Chtimes(target, modified, modified); err != nil {
				return err
			}
		}
		if err = validateStagedFile(item, target); err != nil {
			return err
		}
	}
	if len(used) != len(members) {
		return ErrInvalidArchive
	}
	data, _, err := readRegular(filepath.Join(p.directory, "files", "workspace.json"), domain.MaxImportBytes)
	if err != nil {
		return err
	}
	w, err := domain.DecodeWorkspace(data)
	if err != nil {
		return ErrInvalidArchive
	}
	p.preview = preview(w, p.manifest.IncludesData)
	return p.validateConfiguration()
}

func validMemberName(name string) bool {
	if !strings.HasPrefix(name, "payload/") || len(name) != len("payload/")+8 {
		return false
	}
	for _, c := range name[len("payload/"):] {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

func aes256(extra []byte) bool {
	found := false
	for len(extra) >= 4 {
		id, size := binary.LittleEndian.Uint16(extra[:2]), int(binary.LittleEndian.Uint16(extra[2:4]))
		extra = extra[4:]
		if size > len(extra) {
			return false
		}
		if id == 0x9901 {
			if found || size != 7 || binary.LittleEndian.Uint16(extra[:2]) != 2 || extra[2] != 'A' || extra[3] != 'E' || extra[4] != 3 {
				return false
			}
			found = true
		}
		extra = extra[size:]
	}
	return found && len(extra) == 0
}

func readEncrypted(file *zip.File, password string, limit int64) ([]byte, error) {
	file.SetPassword(password)
	// Default eager authentication is intentional: members are bounded chunks,
	// so no unauthenticated plaintext reaches JSON parsing or the staging area.
	reader, err := file.Open()
	if err != nil {
		return nil, ErrPassword
	}
	content, readErr := io.ReadAll(io.LimitReader(reader, limit+1))
	closeErr := reader.Close()
	if readErr != nil || closeErr != nil || int64(len(content)) > limit || uint64(len(content)) != file.UncompressedSize64 {
		return nil, ErrPassword
	}
	return content, nil
}

func validRootID(id string) bool {
	if _, ok := artifactRoots[id]; ok {
		return true
	}
	if _, ok := fixedDataRoots[id]; ok {
		return true
	}
	if _, ok := defaultDataRoots[id]; ok {
		return true
	}
	if strings.HasPrefix(id, "screener-extra-") {
		suffix := strings.TrimPrefix(id, "screener-extra-")
		n, err := strconv.Atoi(suffix)
		return err == nil && n >= 0 && n < 16 && strconv.Itoa(n) == suffix
	}
	switch id {
	case "candles", "screener", "screener-batch", "models", "snapshots":
		return true
	}
	return false
}

func validateManifest(m manifest, archive bool) error {
	if m.Format != archiveFormat || m.Version != archiveVersion || len(m.Files) == 0 || len(m.Files) > maxFiles || len(m.Roots) > maxRoots || archive && !m.CompleteSettings {
		return ErrInvalidArchive
	}
	roots := map[string]bool{}
	for _, r := range m.Roots {
		if !validRootID(r.ID) || roots[r.ID] || r.Source == "" || len(r.Source) > 4096 || !utf8.ValidString(r.Source) || strings.ContainsAny(r.Source, "\x00\r\n") {
			return ErrInvalidArchive
		}
		roots[r.ID] = true
	}
	seen := map[string]bool{}
	var total int64
	for _, item := range m.Files {
		key := strings.ToLower(item.Path)
		if !safeRelative(item.Path) || seen[key] || item.Size < 0 || item.Size > maxFileBytes || !validHash(item.SHA256) {
			return ErrInvalidArchive
		}
		seen[key] = true
		if total > maxTotalBytes-item.Size {
			return ErrInvalidArchive
		}
		total += item.Size
		parts := strings.SplitN(item.Path, "/", 3)
		switch {
		case item.Path == "workspace.json":
			if item.Size > domain.MaxImportBytes {
				return ErrInvalidArchive
			}
		case len(parts) == 2 && parts[0] == "settings":
			limit, ok := settingLimits[parts[1]]
			if !ok || item.Size > limit {
				return ErrInvalidArchive
			}
		case len(parts) == 3 && (parts[0] == "data" || parts[0] == "artifacts"):
			if !roots[parts[1]] || ignoredDataPath(parts[1], parts[2], false) {
				return ErrInvalidArchive
			}
			_, artifact := artifactRoots[parts[1]]
			if artifact != (parts[0] == "artifacts") || !artifact && !m.IncludesData {
				return ErrInvalidArchive
			}
			for dir := path.Dir(parts[2]); dir != "."; dir = path.Dir(dir) {
				if ignoredDataPath(parts[1], dir, true) {
					return ErrInvalidArchive
				}
			}
		default:
			return ErrInvalidArchive
		}
		if archive {
			if len(item.Chunks) == 0 || len(item.Chunks) > maxMembers {
				return ErrInvalidArchive
			}
			var size int64
			for _, part := range item.Chunks {
				if !validMemberName(part.Name) || !validHash(part.SHA256) || part.Size < 0 || part.Size > chunkBytes || part.Size == 0 && item.Size != 0 {
					return ErrInvalidArchive
				}
				size += part.Size
			}
			if size != item.Size {
				return ErrInvalidArchive
			}
		}
	}
	if !seen["workspace.json"] {
		return ErrInvalidArchive
	}
	// Reject file/directory collisions before creating any paths.
	for name := range seen {
		for parent := path.Dir(name); parent != "."; parent = path.Dir(parent) {
			if seen[parent] {
				return ErrInvalidArchive
			}
		}
	}
	return nil
}

func validHash(value string) bool {
	hash, err := hex.DecodeString(value)
	return err == nil && len(hash) == sha256.Size && value == strings.ToLower(value)
}

func validateStagedFile(item entry, filename string) error {
	if strings.HasPrefix(item.Path, "settings/") {
		name := strings.TrimPrefix(item.Path, "settings/")
		data, _, err := readRegular(filename, settingLimits[name])
		if err != nil {
			return err
		}
		return validateSettingSyntax(name, data)
	}
	if item.Path == "workspace.json" {
		data, _, err := readRegular(filename, domain.MaxImportBytes)
		if err != nil {
			return err
		}
		if _, err = domain.DecodeWorkspace(data); err != nil {
			return ErrInvalidArchive
		}
	}
	return nil
}

func privateWrite(filename string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(filename), 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(filename), ".portable-write-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(data); err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	if err = os.Rename(f.Name(), filename); err != nil {
		return err
	}
	syncDirectory(filepath.Dir(filename))
	return nil
}

func (p *PreparedImport) Commit() error {
	if p == nil || p.directory == "" {
		return ErrInvalidArchive
	}
	if p.committed {
		return nil
	}
	encoded, _ := json.Marshal(pending{Version: 1, ID: p.id})
	filename := filepath.Join(p.profile, pendingName)
	// A hard-link publishes the entire private descriptor atomically without
	// replacing a different import that was staged concurrently.
	temporary := filepath.Join(p.directory, "pending.json")
	if err := privateWrite(temporary, encoded); err != nil {
		return err
	}
	if err := os.Link(temporary, filename); err != nil {
		if errors.Is(err, os.ErrExist) {
			return ErrPending
		}
		return err
	}
	syncDirectory(p.profile)
	p.committed = true
	return nil
}

func sortedEntries(values map[string]string) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}
