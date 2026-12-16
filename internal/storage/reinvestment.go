package storage

import (
	"context"
	"database/sql"
	"errors"

	"github.com/gleison/peculi/internal/app"
	"github.com/gleison/peculi/internal/domain"
)

const effectiveReinvestment = `COALESCE((SELECT action FROM reinvestment_revisions rr WHERE rr.income_id=r.income_id AND rr.purchase_id=r.purchase_id ORDER BY rr.id DESC LIMIT 1),'REACTIVATION')='REACTIVATION'`

func reinvestmentState(ctx context.Context, q movementQuery, link domain.Reinvestment) (bool, bool, error) {
	var active bool
	err := q.QueryRowContext(ctx, `SELECT `+effectiveReinvestment+` FROM reinvestments r WHERE income_id=? AND purchase_id=?`, link.IncomeID, link.PurchaseID).Scan(&active)
	if errors.Is(err, sql.ErrNoRows) {
		return false, false, nil
	}
	if err != nil {
		return false, false, storageError(err)
	}
	return active, true, nil
}

func (r *incomeStore) ListReinvestments(ctx context.Context, incomeID, purchaseID int64) ([]domain.Reinvestment, error) {
	if incomeID < 0 || purchaseID < 0 || (incomeID == 0) == (purchaseID == 0) {
		return nil, app.ErrInvalidIncome
	}
	rows, err := r.db.QueryContext(ctx, `SELECT income_id,purchase_id FROM reinvestments r WHERE (?=0 OR income_id=?) AND (?=0 OR purchase_id=?) AND `+effectiveReinvestment+` ORDER BY income_id,purchase_id`, incomeID, incomeID, purchaseID, purchaseID)
	if err != nil {
		return nil, storageError(err)
	}
	defer rows.Close()
	var links []domain.Reinvestment
	for rows.Next() {
		var link domain.Reinvestment
		if err := rows.Scan(&link.IncomeID, &link.PurchaseID); err != nil {
			return nil, storageError(err)
		}
		links = append(links, link)
	}
	return links, storageError(rows.Err())
}

func (r *incomeStore) ReinvestmentHistory(ctx context.Context, link domain.Reinvestment) ([]domain.ReinvestmentRevision, error) {
	if link.IncomeID <= 0 || link.PurchaseID <= 0 {
		return nil, app.ErrInvalidIncome
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, storageError(err)
	}
	defer tx.Rollback()
	_, exists, err := reinvestmentState(ctx, tx, link)
	if err != nil {
		return nil, err
	}
	if !exists {
		return nil, app.ErrNotFound
	}
	rows, err := tx.QueryContext(ctx, `SELECT id,action,reason,origin,created_at FROM reinvestment_revisions WHERE income_id=? AND purchase_id=? ORDER BY id`, link.IncomeID, link.PurchaseID)
	if err != nil {
		return nil, storageError(err)
	}
	var history []domain.ReinvestmentRevision
	for rows.Next() {
		rev := domain.ReinvestmentRevision{Link: link}
		if err = rows.Scan(&rev.ID, &rev.Action, &rev.Reason, &rev.Origin, &rev.CreatedAt); err != nil {
			rows.Close()
			return nil, storageError(err)
		}
		history = append(history, rev)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, storageError(err)
	}
	if err = tx.Commit(); err != nil {
		return nil, storageError(err)
	}
	return history, nil
}

func (r *incomeStore) CancelReinvestment(ctx context.Context, link domain.Reinvestment, reason, op string) error {
	if link.IncomeID <= 0 || link.PurchaseID <= 0 || (reason != "ENTRY_ERROR" && reason != "DUPLICATE") || op == "" {
		return app.ErrInvalidIncome
	}
	payload, err := incomePayload(struct {
		Link   domain.Reinvestment
		Reason string
	}{link, reason})
	if err != nil {
		return app.ErrStorage
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return storageError(err)
	}
	defer tx.Rollback()
	_, found, err := incomeOperation(ctx, tx, op, "unlink", payload)
	if err != nil {
		return err
	}
	if found {
		return nil
	}
	active, exists, err := reinvestmentState(ctx, tx, link)
	if err != nil {
		return err
	}
	if !exists {
		return app.ErrNotFound
	}
	if !active {
		return app.ErrConflict
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO reinvestment_revisions(income_id,purchase_id,action,reason,origin) VALUES(?,?,'CANCELLATION',?,'MANUAL')`, link.IncomeID, link.PurchaseID, reason)
	if err != nil {
		return storageError(err)
	}
	if err = saveIncomeOperation(ctx, tx, op, "unlink", payload, link.IncomeID); err != nil {
		return err
	}
	return storageError(tx.Commit())
}
