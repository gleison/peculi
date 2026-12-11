// Package storage owns SQLite handles and all SQL. It requires a trusted local
// directory: it cannot defend against another process replacing files during use.
package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/gleison/peculi/internal/app"
	"github.com/gleison/peculi/internal/config"
	"modernc.org/sqlite"
)

const maxConnections = 4
const busyTimeoutMS = 5000

var ErrOpen = errors.New("database initialization failed")

// Store is usable only after Open completes migrations. Close releases its pool.
type Store struct{ db *sql.DB }

func Open(ctx context.Context, path config.DatabasePath) (*Store, error) {
	store, err := openStore(ctx, path)
	if err != nil {
		return nil, ErrOpen
	}
	return store, nil
}

func openStore(ctx context.Context, path config.DatabasePath) (*Store, error) {
	filename := path.Filename()
	if filename == "" {
		return nil, ErrOpen
	}
	// Revalidate even a previously validated path, without exposing its value.
	if _, err := config.ParseDatabasePath(filename); err != nil {
		return nil, ErrOpen
	}
	if err := prepareFiles(filename); err != nil {
		return nil, fmt.Errorf("prepare files: %w", err)
	}
	db, err := sql.Open("sqlite", databaseDSN(filename))
	if err != nil {
		return nil, ErrOpen
	}
	success := false
	defer func() {
		if !success {
			_ = db.Close()
		}
	}()
	db.SetMaxOpenConns(maxConnections)
	db.SetMaxIdleConns(maxConnections)
	var journal string
	if err := retryBusy(ctx, func(attempt context.Context) error {
		return db.QueryRowContext(attempt, "PRAGMA journal_mode=WAL").Scan(&journal)
	}); err != nil {
		return nil, fmt.Errorf("WAL: %w", err)
	}
	if journal != "wal" {
		return nil, errors.New("WAL unavailable")
	}
	var sqliteVersion string
	if err := db.QueryRowContext(ctx, "SELECT sqlite_version()").Scan(&sqliteVersion); err != nil {
		return nil, fmt.Errorf("SQLite version check: %w", err)
	}
	if !supportsGeneratedColumns(sqliteVersion) {
		return nil, errors.New("SQLite 3.31.0 or newer is required for asset identity constraints")
	}
	if err := migrate(ctx, db, migrations); err != nil {
		return nil, fmt.Errorf("migrate: %w", err)
	}
	if err := secureSidecars(filename); err != nil {
		return nil, fmt.Errorf("sidecars: %w", err)
	}
	success = true
	return &Store{db: db}, nil
}

// SQLite can return BUSY during a journal-mode lock upgrade without invoking its
// busy handler. Retry that initialization step within a separate five-second
// context budget; never replay a transaction containing caller data.
func retryBusy(ctx context.Context, operation func(context.Context) error) error {
	budget, cancel := context.WithTimeout(ctx, time.Duration(busyTimeoutMS)*time.Millisecond)
	defer cancel()
	for {
		err := operation(budget)
		var sqliteError *sqlite.Error
		if !errors.As(err, &sqliteError) || sqliteError.Code()&255 != 5 {
			return err
		}
		timer := time.NewTimer(10 * time.Millisecond)
		select {
		case <-budget.Done():
			timer.Stop()
			return budget.Err()
		case <-timer.C:
		}
	}
}

func supportsGeneratedColumns(version string) bool {
	parts := strings.Split(version, ".")
	if len(parts) != 3 {
		return false
	}
	values := [3]int{}
	for i, part := range parts {
		value, err := strconv.Atoi(part)
		if err != nil || value < 0 {
			return false
		}
		values[i] = value
	}
	return values[0] > 3 || values[0] == 3 && (values[1] > 31 || values[1] == 31 && values[2] >= 0)
}

func databaseDSN(filename string) string {
	// All options are constants; URL encoding prevents filename query injection.
	path := url.URL{Scheme: "file", Path: filename}
	options := url.Values{}
	options.Add("_pragma", "foreign_keys(1)")
	options.Add("_pragma", "busy_timeout(5000)")
	options.Set("_txlock", "immediate")
	path.RawQuery = options.Encode()
	return path.String()
}

func (s *Store) Close() error {
	if err := s.db.Close(); err != nil {
		return app.ErrStorage
	}
	return nil
}

func (s *Store) Categories() app.CategoryRepository { return &categories{db: s.db} }

func storageError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, context.Canceled) {
		return context.Canceled
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return context.DeadlineExceeded
	}
	if errors.Is(err, sql.ErrNoRows) {
		return app.ErrNotFound
	}
	var sqliteError *sqlite.Error
	if errors.As(err, &sqliteError) {
		switch sqliteError.Code() {
		case 1555, 2067: // SQLITE_CONSTRAINT_PRIMARYKEY, SQLITE_CONSTRAINT_UNIQUE
			return app.ErrConflict
		}
	}
	return app.ErrStorage
}
