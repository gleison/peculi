package config

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// DatabasePath is a validated absolute local filename. Its zero value is invalid.
type DatabasePath struct{ filename string }

func (p DatabasePath) Filename() string { return p.filename }

// ParseDatabasePath performs no creation or permission changes. Storage rechecks
// filesystem state at open; callers must trust the directory against local races.
func ParseDatabasePath(value string) (DatabasePath, error) {
	invalid := errors.New("invalid PECULI_DB_PATH")
	if value == "" || strings.TrimSpace(value) != value || strings.ContainsAny(value, "\x00:?\r\n") || strings.HasSuffix(value, string(filepath.Separator)) {
		return DatabasePath{}, invalid
	}
	if base := filepath.Base(value); base == "." || base == ".." {
		return DatabasePath{}, invalid
	}
	filename, err := filepath.Abs(value)
	if err != nil || filename == string(filepath.Separator) {
		return DatabasePath{}, invalid
	}
	for current := filename; ; current = filepath.Dir(current) {
		info, err := os.Lstat(current)
		if err != nil && !os.IsNotExist(err) {
			return DatabasePath{}, invalid
		}
		if err == nil {
			if info.Mode()&os.ModeSymlink != 0 {
				return DatabasePath{}, invalid
			}
			if current == filename && !info.Mode().IsRegular() {
				return DatabasePath{}, invalid
			}
			if current != filename && !info.IsDir() {
				return DatabasePath{}, invalid
			}
		}
		if filepath.Dir(current) == current {
			break
		}
	}
	return DatabasePath{filename: filename}, nil
}
