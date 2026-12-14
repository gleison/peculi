package storage

import (
	"context"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"unicode/utf8"

	"github.com/gleison/peculi/internal/app"
)

// FormDraft is a saved proposal, not evidence that a financial POST succeeded.
// Payloads must not contain CSRF tokens or other credentials.
type FormDraft = app.FormDraft

func validDraftIdentity(kind, identity string) bool {
	switch kind {
	case "investment", "movement", "creation_category", "movement_revision":
	default:
		return false
	}
	b, err := hex.DecodeString(identity)
	return err == nil && len(b) == 16 && hex.EncodeToString(b) == identity
}

// SaveFormDraft appends a version. Retrying exactly the same version is safe,
// including after later versions have been saved.
func (s *Store) SaveFormDraft(ctx context.Context, d FormDraft) error {
	if !validDraftIdentity(d.Kind, d.Identity) || d.Version <= 0 || len(d.Payload) > 65536 || !utf8.ValidString(d.Payload) || !json.Valid([]byte(d.Payload)) {
		return app.ErrInvalidInvestment
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return storageError(err)
	}
	defer tx.Rollback()
	var previous string
	err = tx.QueryRowContext(ctx, `SELECT payload FROM form_draft_revisions WHERE kind=? AND identity=? AND version=?`, d.Kind, d.Identity, d.Version).Scan(&previous)
	if err == nil {
		if previous != d.Payload {
			return app.ErrConflict
		}
		return storageError(tx.Commit())
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return storageError(err)
	}
	var version int64
	if err = tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(version),0) FROM form_draft_revisions WHERE kind=? AND identity=?`, d.Kind, d.Identity).Scan(&version); err != nil {
		return storageError(err)
	}
	if d.Version != version+1 {
		return app.ErrConflict
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO form_draft_revisions(kind,identity,version,payload) VALUES(?,?,?,?)`, d.Kind, d.Identity, d.Version, d.Payload); err != nil {
		return storageError(err)
	}
	return storageError(tx.Commit())
}

// checkDraftConfirmation runs under the same write transaction as the fact.
// A previously confirmed version remains retryable even after newer drafts.
func checkDraftConfirmation(ctx context.Context, tx *sql.Tx, kind, identity string) (bool, error) {
	d, ok := app.DraftConfirmation(ctx)
	if !ok {
		return false, nil
	}
	if d.Kind != kind || d.Identity != identity || !validDraftIdentity(kind, identity) {
		return false, app.ErrConflict
	}
	var payload string
	if err := tx.QueryRowContext(ctx, `SELECT payload FROM form_draft_revisions WHERE kind=? AND identity=? AND version=?`, kind, identity, d.Version).Scan(&payload); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return false, app.ErrConflict
		}
		return false, storageError(err)
	}
	if payload != d.Payload {
		return false, app.ErrConflict
	}
	var confirmed int64
	err := tx.QueryRowContext(ctx, `SELECT version FROM form_draft_confirmations WHERE kind=? AND identity=?`, kind, identity).Scan(&confirmed)
	if err == nil && confirmed == d.Version {
		return true, nil
	}
	if err == nil {
		var latest int64
		if err := tx.QueryRowContext(ctx, `SELECT MAX(version) FROM form_draft_revisions WHERE kind=? AND identity=?`, kind, identity).Scan(&latest); err != nil {
			return false, storageError(err)
		}
		if latest != d.Version {
			return false, app.ErrConflict
		}
		return true, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return false, storageError(err)
	}
	var latest int64
	if err := tx.QueryRowContext(ctx, `SELECT MAX(version) FROM form_draft_revisions WHERE kind=? AND identity=?`, kind, identity).Scan(&latest); err != nil {
		return false, storageError(err)
	}
	if latest != d.Version {
		return false, app.ErrConflict
	}
	return false, nil
}

func recordDraftConfirmation(ctx context.Context, tx *sql.Tx, already bool, resultID int64) error {
	d, ok := app.DraftConfirmation(ctx)
	if !ok {
		return nil
	}
	if already {
		var id int64
		if err := tx.QueryRowContext(ctx, `SELECT result_id FROM form_draft_confirmations WHERE kind=? AND identity=?`, d.Kind, d.Identity).Scan(&id); err != nil {
			return storageError(err)
		}
		if id != resultID {
			return app.ErrConflict
		}
		return nil
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO form_draft_confirmations(kind,identity,version,result_id) VALUES(?,?,?,?)`, d.Kind, d.Identity, d.Version, resultID)
	return storageError(err)
}

func (s *investments) SaveFormDraft(ctx context.Context, d app.FormDraft) error {
	return (&Store{db: s.db}).SaveFormDraft(ctx, d)
}

func (s *investments) LatestFormDraft(ctx context.Context, kind, identity string) (app.FormDraft, error) {
	return (&Store{db: s.db}).LatestFormDraft(ctx, kind, identity)
}

func (s *investments) ListFormDrafts(ctx context.Context, kind string) ([]app.FormDraft, error) {
	return (&Store{db: s.db}).ListFormDrafts(ctx, kind)
}

// ListFormDrafts returns the current proposal for each identity, newest first.
func (s *Store) ListFormDrafts(ctx context.Context, kind string) ([]FormDraft, error) {
	if !validDraftIdentity(kind, "00000000000000000000000000000000") {
		return nil, app.ErrInvalidInvestment
	}
	rows, err := s.db.QueryContext(ctx, `SELECT d.identity,d.version,d.payload,d.recorded_at FROM form_draft_revisions d WHERE d.kind=? AND d.version=(SELECT MAX(version) FROM form_draft_revisions WHERE kind=d.kind AND identity=d.identity) ORDER BY d.rowid DESC`, kind)
	if err != nil {
		return nil, storageError(err)
	}
	defer rows.Close()
	var drafts []FormDraft
	for rows.Next() {
		d := FormDraft{Kind: kind}
		if err := rows.Scan(&d.Identity, &d.Version, &d.Payload, &d.RecordedAt); err != nil {
			return nil, storageError(err)
		}
		drafts = append(drafts, d)
	}
	if err := rows.Err(); err != nil {
		return nil, storageError(err)
	}
	return drafts, nil
}

// LatestFormDraft retrieves the latest saved proposal for an identity.
func (s *Store) LatestFormDraft(ctx context.Context, kind, identity string) (FormDraft, error) {
	var d FormDraft
	if !validDraftIdentity(kind, identity) {
		return d, app.ErrInvalidInvestment
	}
	d.Kind, d.Identity = kind, identity
	err := s.db.QueryRowContext(ctx, `SELECT version,payload,recorded_at FROM form_draft_revisions WHERE kind=? AND identity=? ORDER BY version DESC LIMIT 1`, kind, identity).Scan(&d.Version, &d.Payload, &d.RecordedAt)
	if err != nil {
		return FormDraft{}, storageError(err)
	}
	return d, nil
}
