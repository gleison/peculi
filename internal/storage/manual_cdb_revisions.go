package storage

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/gleison/peculi/internal/app"
	"github.com/gleison/peculi/internal/domain"
)

// ManualCDBRevision is a full snapshot; empty fields are unknown, not zero.
type ManualCDBRevision = app.ManualCDBRevision

func (s *investments) ReviseManualCDB(ctx context.Context, id int64, r app.ManualCDBRevision) error {
	return (&Store{db: s.db}).ReviseManualCDB(ctx, id, r)
}

func (s *investments) ManualCDBRevisionHistory(ctx context.Context, id int64) ([]app.ManualCDBRevision, error) {
	return (&Store{db: s.db}).ManualCDBRevisionHistory(ctx, id)
}

func validRevisionText(s string) bool {
	return utf8.ValidString(s) && !strings.ContainsRune(s, 0) && strings.TrimSpace(s) != "" && utf8.RuneCountInString(s) <= 2000
}

// ReviseManualCDB appends a snapshot, or accepts an identical retry of its version.
// It deliberately does not alter the original terms used by creation retries.
func (s *Store) ReviseManualCDB(ctx context.Context, id int64, r ManualCDBRevision) error {
	if id <= 0 || r.Version <= 0 || r.Terms.ID != 0 || r.Terms.ValidatePartialCDB() != nil || !validRevisionText(r.Reason) || !validRevisionText(r.Origin) {
		return app.ErrInvalidInvestment
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return storageError(err)
	}
	defer tx.Rollback()
	var old ManualCDBRevision
	old.Terms.Kind = domain.AssetCDB
	err = tx.QueryRowContext(ctx, `SELECT COALESCE(issuer,''),COALESCE(contracted_on,''),COALESCE(maturity,''),COALESCE(indexer,''),COALESCE(rate_input_text,''),COALESCE(rate_unit,''),COALESCE(convention,''),COALESCE(custom_indexer,''),reason,origin FROM manual_cdb_term_revisions WHERE investment_id=? AND version=?`, id, r.Version).Scan(&old.Terms.Issuer, &old.Terms.ContractedOn, &old.Terms.Maturity, &old.Terms.Indexer, &old.Terms.Rate, &old.Terms.RateUnit, &old.Terms.Convention, &old.Terms.CustomIndexer, &old.Reason, &old.Origin)
	if err == nil {
		if old.Terms != r.Terms || old.Reason != r.Reason || old.Origin != r.Origin {
			return app.ErrConflict
		}
		return storageError(tx.Commit())
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return storageError(err)
	}
	var current int64
	var eligible bool
	err = tx.QueryRowContext(ctx, `SELECT COALESCE((SELECT MAX(version) FROM manual_cdb_term_revisions WHERE investment_id=?),0), EXISTS(SELECT 1 FROM investments i JOIN assets a ON a.id=i.asset_id WHERE i.id=? AND i.valuation_method='MANUAL' AND i.contract_id IS NULL AND a.asset_class_key='CDB')`, id, id).Scan(&current, &eligible)
	if err != nil {
		return storageError(err)
	}
	if !eligible {
		return app.ErrNotFound
	}
	if r.Version != current+1 {
		return app.ErrConflict
	}
	c := r.Terms
	_, err = tx.ExecContext(ctx, `INSERT INTO manual_cdb_term_revisions(investment_id,version,issuer,contracted_on,maturity,indexer,rate_input_text,rate_unit,convention,custom_indexer,reason,origin) VALUES(?,?,NULLIF(?,''),NULLIF(?,''),NULLIF(?,''),NULLIF(?,''),NULLIF(?,''),NULLIF(?,''),NULLIF(?,''),NULLIF(?,''),?,?)`, id, r.Version, c.Issuer, c.ContractedOn, c.Maturity, c.Indexer, c.Rate, c.RateUnit, c.Convention, c.CustomIndexer, r.Reason, r.Origin)
	if err != nil {
		return storageError(err)
	}
	return storageError(tx.Commit())
}

// ManualCDBRevisionHistory returns revision snapshots in version order.
func (s *Store) ManualCDBRevisionHistory(ctx context.Context, id int64) ([]ManualCDBRevision, error) {
	if id <= 0 {
		return nil, app.ErrInvalidInvestment
	}
	rows, err := s.db.QueryContext(ctx, `SELECT version,COALESCE(issuer,''),COALESCE(contracted_on,''),COALESCE(maturity,''),COALESCE(indexer,''),COALESCE(rate_input_text,''),COALESCE(rate_unit,''),COALESCE(convention,''),COALESCE(custom_indexer,''),reason,origin,recorded_at FROM manual_cdb_term_revisions WHERE investment_id=? ORDER BY version`, id)
	if err != nil {
		return nil, storageError(err)
	}
	defer rows.Close()
	var result []ManualCDBRevision
	for rows.Next() {
		var r ManualCDBRevision
		r.Terms.Kind = domain.AssetCDB
		if err := rows.Scan(&r.Version, &r.Terms.Issuer, &r.Terms.ContractedOn, &r.Terms.Maturity, &r.Terms.Indexer, &r.Terms.Rate, &r.Terms.RateUnit, &r.Terms.Convention, &r.Terms.CustomIndexer, &r.Reason, &r.Origin, &r.RecordedAt); err != nil {
			return nil, storageError(err)
		}
		result = append(result, r)
	}
	return result, storageError(rows.Err())
}
