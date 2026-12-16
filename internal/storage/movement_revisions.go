package storage

import (
	"context"
	"database/sql"
	"errors"
	"reflect"

	"github.com/gleison/peculi/internal/app"
	"github.com/gleison/peculi/internal/domain"
)

func movementHistory(ctx context.Context, q movementQuery, id int64) ([]domain.MovementRevision, error) {
	original, err := loadMovement(ctx, q, id)
	if err != nil {
		return nil, err
	}
	rows, err := q.QueryContext(ctx, `SELECT id,coalesce(previous_revision_id,0),action,reason,origin,created_at,movement_type,effective_date,movement_order,negotiation_date,settlement_date,quantity,unit_price,gross,currency,fees,tax_withheld FROM movement_revisions WHERE movement_id=? ORDER BY id`, id)
	if err != nil {
		return nil, storageError(err)
	}
	defer rows.Close()
	var result []domain.MovementRevision
	for rows.Next() {
		r := domain.MovementRevision{MovementID: id, Movement: original}
		var nd, sd, price, fees, tax sql.NullString
		m := &r.Movement
		if err := rows.Scan(&r.ID, &r.PreviousRevisionID, &r.Action, &r.Reason, &r.Origin, &r.CreatedAt, &m.Type, &m.EffectiveDate, &m.Order, &nd, &sd, &m.Quantity, &price, &m.Gross, &m.Currency, &fees, &tax); err != nil {
			return nil, storageError(err)
		}
		m.NegotiationDate = nil
		m.SettlementDate = nil
		m.UnitPrice = nil
		m.Fees = nil
		m.TaxWithheld = nil
		if nd.Valid {
			v := domain.CivilDate(nd.String)
			m.NegotiationDate = &v
		}
		if sd.Valid {
			v := domain.CivilDate(sd.String)
			m.SettlementDate = &v
		}
		if price.Valid {
			v := domain.Price(price.String)
			m.UnitPrice = &v
		}
		if fees.Valid {
			v := domain.Money(fees.String)
			m.Fees = &v
		}
		if tax.Valid {
			v := domain.Money(tax.String)
			m.TaxWithheld = &v
		}
		result = append(result, r)
	}
	return result, storageError(rows.Err())
}

func (r *movementStore) ListMovementAudit(ctx context.Context, investmentID int64) ([]domain.MovementAuditEntry, error) {
	if _, err := r.quantityInvestment(ctx, investmentID); err != nil {
		return nil, err
	}
	rows, err := r.db.QueryContext(ctx, `SELECT m.id, coalesce((SELECT action FROM movement_revisions WHERE movement_id=m.id ORDER BY id DESC LIMIT 1),'')='CANCELLATION' FROM movements m WHERE m.investment_id=? ORDER BY m.id`, investmentID)
	if err != nil {
		return nil, storageError(err)
	}
	defer rows.Close()
	var entries []domain.MovementAuditEntry
	for rows.Next() {
		var entry domain.MovementAuditEntry
		if err := rows.Scan(&entry.ID, &entry.Canceled); err != nil {
			return nil, storageError(err)
		}
		entries = append(entries, entry)
	}
	return entries, storageError(rows.Err())
}

func (r *movementStore) MovementHistory(ctx context.Context, id int64) ([]domain.MovementRevision, error) {
	return movementHistory(ctx, r.db, id)
}

func (r *movementStore) MovementAudit(ctx context.Context, id int64) (domain.MovementAudit, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.MovementAudit{}, storageError(err)
	}
	defer tx.Rollback()
	original, err := loadMovement(ctx, tx, id)
	if err != nil {
		return domain.MovementAudit{}, err
	}
	audit := domain.MovementAudit{Original: original}
	var created sql.NullString
	if err := tx.QueryRowContext(ctx, `SELECT origin,created_at FROM movement_provenance WHERE movement_id=?`, id).Scan(&audit.Origin, &created); err != nil {
		return domain.MovementAudit{}, storageError(err)
	}
	if created.Valid {
		audit.CreatedAt = &created.String
	}
	audit.Revisions, err = movementHistory(ctx, tx, id)
	if err != nil {
		return domain.MovementAudit{}, err
	}
	if err := tx.Commit(); err != nil {
		return domain.MovementAudit{}, storageError(err)
	}
	return audit, nil
}

// The IMMEDIATE SQLite transaction serializes the read, replay and append with
// all other movement writes, including writers using another database handle.
func (r *movementStore) ReviseMovement(ctx context.Context, revision domain.MovementRevision) error {
	if !revision.ValidMetadata() || revision.ID != 0 || revision.CreatedAt != "" {
		return app.ErrInvalidMovement
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return storageError(err)
	}
	defer tx.Rollback()
	original, err := loadMovement(ctx, tx, revision.MovementID)
	if err != nil {
		return err
	}
	history, err := movementHistory(ctx, tx, revision.MovementID)
	if err != nil {
		return err
	}
	current := original
	var previous int64
	if len(history) > 0 {
		last := history[len(history)-1]
		previous = last.ID
		current = last.Movement
		if last.Action == "CANCELLATION" {
			return app.ErrConflict
		}
	}
	// Optimistic version check prevents stale edits silently replacing a revision.
	if revision.PreviousRevisionID != previous {
		return app.ErrConflict
	}
	candidate := revision.Movement
	if revision.Action == "CANCELLATION" {
		candidate = current
	} else {
		// Identity, provenance and free text remain on the original, never in audit metadata.
		if candidate.ID != original.ID || candidate.InvestmentID != original.InvestmentID || candidate.Source != original.Source || candidate.ExternalID != original.ExternalID || candidate.Notes != original.Notes {
			return app.ErrInvalidMovement
		}
		if reflect.DeepEqual(candidate, current) {
			return app.ErrInvalidMovement
		}
	}
	var currency domain.Currency
	var class domain.AssetClass
	if err = tx.QueryRowContext(ctx, `SELECT a.currency,a.asset_class FROM investments i JOIN assets a ON a.id=i.asset_id WHERE i.id=?`, original.InvestmentID).Scan(&currency, &class); err != nil {
		return storageError(err)
	}
	if !supportsQuantityMovements(class) || candidate.Validate(currency) != nil {
		return app.ErrInvalidMovement
	}
	items, err := loadMovements(ctx, tx, original.InvestmentID)
	if err != nil {
		return err
	}
	updated := make([]domain.Movement, 0, len(items))
	for _, m := range items {
		if m.ID == original.ID {
			if revision.Action == "CORRECTION" {
				updated = append(updated, candidate)
			}
		} else {
			updated = append(updated, m)
		}
	}
	if _, err = domain.ApplyMovements(domain.DecimalForZero(), currency, updated); err != nil {
		if errors.Is(err, domain.ErrShortPosition) {
			return app.ErrShortPosition
		}
		return app.ErrInvalidMovement
	}
	if err = validateIncomeSequence(ctx, tx, original.InvestmentID, nil, updated); err != nil {
		return err
	}
	if err = validatePurchaseLinks(ctx, tx, candidate, revision.Action == "CANCELLATION"); err != nil {
		return err
	}
	args := movementArgs(candidate)
	var prev any
	if previous != 0 {
		prev = previous
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO movement_revisions(movement_id,previous_revision_id,action,reason,origin,movement_type,effective_date,movement_order,negotiation_date,settlement_date,quantity,unit_price,gross,currency,fees,tax_withheld) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, original.ID, prev, revision.Action, revision.Reason, revision.Origin, args[4], args[5], args[6], args[7], args[8], args[9], args[10], args[11], args[12], args[13], args[14])
	if err != nil {
		return storageError(err)
	}
	return storageError(tx.Commit())
}
