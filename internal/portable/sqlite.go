package portable

import (
	"context"
	"database/sql"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	_ "modernc.org/sqlite"
)

// VACUUM INTO is SQLite's consistent snapshot operation. It reads committed WAL
// content through the database engine; copying a live .sqlite and WAL separately
// can otherwise produce an unusable or internally inconsistent archive.
func snapshotSQLite(ctx context.Context, source, directory string) (string, error) {
	st, err := os.Lstat(source)
	if err != nil || !st.Mode().IsRegular() {
		return "", errors.New("Cannot snapshot a nonregular candle database")
	}
	name := filepath.ToSlash(source)
	if filepath.VolumeName(source) != "" && !strings.HasPrefix(name, "/") {
		name = "/" + name
	}
	u := url.URL{Scheme: "file", Path: name}
	q := u.Query()
	q.Set("mode", "ro")
	q.Add("_pragma", "busy_timeout(5000)")
	u.RawQuery = q.Encode()
	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		return "", err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	f, err := os.CreateTemp(directory, "database-*.sqlite3")
	if err != nil {
		return "", err
	}
	target := f.Name()
	if err = f.Close(); err != nil {
		_ = os.Remove(target)
		return "", err
	}
	// An existing empty file is supported by VACUUM INTO and retains its private
	// mode instead of relying on the process umask when SQLite creates it.
	if _, err = db.ExecContext(ctx, "VACUUM INTO ?", target); err != nil {
		_ = os.Remove(target)
		return "", errors.New("Could not create a consistent candle database snapshot; original data was preserved")
	}
	if err = os.Chmod(target, 0600); err != nil {
		_ = os.Remove(target)
		return "", err
	}
	return target, nil
}
