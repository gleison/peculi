package storage

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/gleison/peculi/internal/app"
)

func (s *investments) ReconcileCreationCategory(ctx context.Context, investmentID, categoryID int64, evidence string) error {
	return (&Store{db: s.db}).ReconcileCreationCategory(ctx, investmentID, categoryID, evidence)
}

func (s *investments) ReviseCreationCategory(ctx context.Context, investmentID, version, categoryID int64, evidence string) error {
	return (&Store{db: s.db}).ReviseCreationCategory(ctx, investmentID, version, categoryID, evidence)
}

func (s *investments) CreationCategoryHistory(ctx context.Context, id int64) (app.CreationCategoryHistory, error) {
	var history app.CreationCategoryHistory
	if id <= 0 {
		return history, app.ErrInvalidInvestment
	}
	rows, err := s.db.QueryContext(ctx, `SELECT c.category_id, e.version, e.category_id, e.evidence, e.recorded_at
 FROM investment_creation_categories c LEFT JOIN (
 SELECT investment_id, 0 AS version, category_id, evidence, recorded_at FROM investment_creation_category_reconciliations
 UNION ALL SELECT investment_id, version, category_id, evidence, recorded_at FROM creation_category_revisions
 ) e ON e.investment_id=c.investment_id WHERE c.investment_id=? ORDER BY e.version`, id)
	if err != nil {
		return history, storageError(err)
	}
	defer rows.Close()
	found := false
	for rows.Next() {
		found = true
		var original, version, category sql.NullInt64
		var evidence, recorded sql.NullString
		if err := rows.Scan(&original, &version, &category, &evidence, &recorded); err != nil {
			return history, storageError(err)
		}
		history.Unknown = !original.Valid
		history.OriginalCategoryID = original.Int64
		if version.Valid {
			history.Entries = append(history.Entries, app.CreationCategoryEntry{Version: version.Int64, CategoryID: category.Int64, Evidence: evidence.String, RecordedAt: recorded.String})
		}
	}
	if err := rows.Err(); err != nil {
		return history, storageError(err)
	}
	if !found {
		return history, app.ErrNotFound
	}
	return history, nil
}

// ReviseCreationCategory appends a correction based on the observed version.
// Retrying the same version and facts succeeds even if later revisions exist.
func (s *Store) ReviseCreationCategory(ctx context.Context, investmentID, version, categoryID int64, evidence string) error {
	if investmentID <= 0 || version <= 0 || categoryID <= 0 || !utf8.ValidString(evidence) || strings.ContainsRune(evidence, 0) || strings.TrimSpace(evidence) == "" || utf8.RuneCountInString(evidence) > 2000 {
		return app.ErrInvalidInvestment
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return storageError(err)
	}
	defer tx.Rollback()
	var existingID int64
	var existingEvidence string
	err = tx.QueryRowContext(ctx, `SELECT category_id,evidence FROM creation_category_revisions WHERE investment_id=? AND version=?`, investmentID, version).Scan(&existingID, &existingEvidence)
	if err == nil {
		if existingID != categoryID || existingEvidence != evidence {
			return app.ErrConflict
		}
		return storageError(tx.Commit())
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return storageError(err)
	}
	var current int64
	if err = tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(version),0) FROM creation_category_revisions WHERE investment_id=?`, investmentID).Scan(&current); err != nil {
		return storageError(err)
	}
	if version != current+1 {
		return app.ErrConflict
	}
	var declaration, category bool
	if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM investment_creation_category_reconciliations WHERE investment_id=?), EXISTS(SELECT 1 FROM categories WHERE id=?)`, investmentID, categoryID).Scan(&declaration, &category); err != nil {
		return storageError(err)
	}
	if !declaration || !category {
		return app.ErrNotFound
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO creation_category_revisions(investment_id,version,category_id,evidence) VALUES(?,?,?,?)`, investmentID, version, categoryID, evidence); err != nil {
		return storageError(err)
	}
	return storageError(tx.Commit())
}

// ReconcileCreationCategory records a supported assertion without changing the
// original unknown fact. Exact repeats are safe after a lost response.
func (s *Store) ReconcileCreationCategory(ctx context.Context, investmentID, categoryID int64, evidence string) error {
	if investmentID <= 0 || categoryID <= 0 || !utf8.ValidString(evidence) || strings.ContainsRune(evidence, 0) || strings.TrimSpace(evidence) == "" || utf8.RuneCountInString(evidence) > 2000 {
		return app.ErrInvalidInvestment
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return storageError(err)
	}
	defer tx.Rollback()
	var original sql.NullInt64
	if err = tx.QueryRowContext(ctx, `SELECT category_id FROM investment_creation_categories WHERE investment_id=?`, investmentID).Scan(&original); err != nil {
		return storageError(err)
	}
	if original.Valid {
		return app.ErrConflict
	}
	var existingID int64
	var existingEvidence string
	err = tx.QueryRowContext(ctx, `SELECT category_id,evidence FROM investment_creation_category_reconciliations WHERE investment_id=?`, investmentID).Scan(&existingID, &existingEvidence)
	if err == nil {
		if existingID != categoryID || existingEvidence != evidence {
			return app.ErrConflict
		}
		return storageError(tx.Commit())
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return storageError(err)
	}
	var exists bool
	if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM categories WHERE id=?)`, categoryID).Scan(&exists); err != nil {
		return storageError(err)
	}
	if !exists {
		return app.ErrNotFound
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO investment_creation_category_reconciliations(investment_id,category_id,evidence) VALUES(?,?,?)`, investmentID, categoryID, evidence); err != nil {
		return storageError(err)
	}
	return storageError(tx.Commit())
}
