package storage

import (
	"encoding/hex"
	"errors"
	"strings"

	"cryptodesk/internal/domain"
)

// ImportPortable replaces the workspace and records the profile transaction's
// commit marker atomically. Ordinary JSON imports retain their existing API.
func (s *Store) ImportPortable(expected int64, w domain.Workspace, transferID string) (Loaded, error) {
	value, err := hex.DecodeString(transferID)
	if err != nil || len(value) != 16 || transferID != strings.ToLower(transferID) {
		return Loaded{}, errors.New("invalid portable import transaction")
	}
	return s.replaceWithPortableMarker(expected, w, "before portable import", transferID)
}

func (s *Store) PortableImportApplied(transferID string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.check(); err != nil {
		return false, err
	}
	var exists int
	if err := s.db.QueryRow("SELECT count(*) FROM sqlite_master WHERE type='table' AND name='portable_import_state'").Scan(&exists); err != nil {
		return false, err
	}
	if exists == 0 {
		return false, nil
	}
	var count int
	err := s.db.QueryRow("SELECT count(*) FROM portable_import_state WHERE id=1 AND transfer_id=?", transferID).Scan(&count)
	return count == 1, err
}
