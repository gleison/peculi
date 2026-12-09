package storage

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"sort"
	"strconv"
	"strings"
)

//go:embed migrations/*.sql
var migrations embed.FS

// migrate holds SQLite's immediate write lock before inspecting versions. The
// entire pending chain, including version records and DDL, commits as one unit.
// This serializes independent handles/processes, not just goroutines in one Store.
func migrate(ctx context.Context, db *sql.DB, source fs.FS) error {
	scripts, err := migrationScripts(source)
	if err != nil {
		return err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, "CREATE TABLE IF NOT EXISTS schema_migrations (version INTEGER PRIMARY KEY CHECK(version > 0)) STRICT"); err != nil {
		return err
	}
	rows, err := tx.QueryContext(ctx, "SELECT version FROM schema_migrations ORDER BY version")
	if err != nil {
		return err
	}
	applied := 0
	for rows.Next() {
		var version int
		if err := rows.Scan(&version); err != nil {
			rows.Close()
			return err
		}
		applied++
		if version != applied || version > len(scripts) {
			rows.Close()
			return errors.New("invalid migration sequence")
		}
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	for i := applied; i < len(scripts); i++ {
		if _, err := tx.ExecContext(ctx, scripts[i]); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO schema_migrations(version) VALUES (?)", i+1); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func migrationScripts(source fs.FS) ([]string, error) {
	names, err := fs.Glob(source, "migrations/*.sql")
	if err != nil {
		return nil, err
	}
	sort.Strings(names)
	if len(names) == 0 {
		return nil, errors.New("missing migrations")
	}
	scripts := make([]string, 0, len(names))
	for i, name := range names {
		base := strings.TrimPrefix(name, "migrations/")
		prefix, _, ok := strings.Cut(base, "_")
		version, err := strconv.Atoi(prefix)
		if !ok || err != nil || prefix != fmt.Sprintf("%03d", i+1) || version != i+1 {
			return nil, errors.New("invalid migration files")
		}
		script, err := fs.ReadFile(source, name)
		if err != nil {
			return nil, err
		}
		if strings.TrimSpace(string(script)) == "" {
			return nil, errors.New("empty migration")
		}
		scripts = append(scripts, string(script))
	}
	return scripts, nil
}
