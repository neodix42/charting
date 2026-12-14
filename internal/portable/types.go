// Package portable transfers complete private CryptoDesk profiles in authenticated
// password-encrypted ZIP archives. It has no desktop or network dependency.
package portable

import (
	"errors"
	"os"
)

const (
	archiveFormat  = "cryptodesk-portable-workspace"
	archiveVersion = 1
	manifestName   = "cryptodesk-manifest.json"
	// Each encrypted member is independently authenticated before its plaintext
	// is used. Chunking keeps the ZIP library's authenticated-read buffer bounded
	// even for multi-gigabyte candle databases and prediction model weights.
	chunkBytes    int64 = 8 << 20
	manifestBytes int64 = 64 << 20
	maxFiles            = 250000
	maxMembers          = 500000
	maxRoots            = 64
	maxFileBytes  int64 = 256 << 30
	maxTotalBytes int64 = 1 << 40
	pendingName         = ".portable-import.json"
)

var (
	ErrPassword         = errors.New("Incorrect password or damaged archive.")
	ErrPasswordRequired = errors.New("Enter the archive password.")
	ErrWeakPassword     = errors.New("Use an export password of at least 8 characters.")
	ErrInvalidArchive   = errors.New("The file is not a valid supported CryptoDesk workspace archive.")
	ErrPending          = errors.New("A workspace import is already waiting for restart. Restart CryptoDesk before importing another workspace.")
)

type SizeEstimate struct {
	SettingsBytes     int64 `json:"settingsBytes"`
	DataBytes         int64 `json:"dataBytes"`
	EstimatedZipBytes int64 `json:"estimatedZipBytes"`
	FileCount         int   `json:"fileCount"`
}

type Inspection struct {
	PasswordRequired bool `json:"passwordRequired"`
}

type ImportPreview struct {
	Tabs         int  `json:"tabs"`
	Charts       int  `json:"charts"`
	IncludesData bool `json:"includesData"`
}

type root struct {
	ID     string `json:"id"`
	Source string `json:"source"`
}

type chunk struct {
	Name   string `json:"name"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

type entry struct {
	Path     string  `json:"path"`
	Size     int64   `json:"size"`
	Modified int64   `json:"modified,omitempty"`
	SHA256   string  `json:"sha256"`
	Chunks   []chunk `json:"chunks"`
}

type manifest struct {
	Format           string  `json:"format"`
	Version          int     `json:"version"`
	CompleteSettings bool    `json:"completeSettings"`
	IncludesData     bool    `json:"includesData"`
	Roots            []root  `json:"roots"`
	Files            []entry `json:"files"`
}

type sourceFile struct {
	logical string
	path    string
	data    []byte
	info    os.FileInfo
	sqlite  bool
}

type exportPlan struct {
	manifest manifest
	files    []sourceFile
}

type pending struct {
	Version int    `json:"version"`
	ID      string `json:"id"`
}

// PreparedImport owns a private, fully authenticated staging directory. Commit
// only schedules it for the next launch; active services keep their existing
// configuration and data until ApplyPending runs under the workspace lock.
type PreparedImport struct {
	profile   string
	id        string
	directory string
	manifest  manifest
	preview   ImportPreview
	committed bool
}

func (p *PreparedImport) Preview() ImportPreview { return p.preview }

func (p *PreparedImport) Close() error {
	if p == nil || p.committed || p.directory == "" {
		return nil
	}
	err := os.RemoveAll(p.directory)
	p.directory = ""
	return err
}
