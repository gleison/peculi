package storage

import (
	"context"

	"github.com/gleison/peculi/internal/app"
	"github.com/gleison/peculi/internal/domain"
)

func (r *incomeStore) IncomeAudit(ctx context.Context, investmentID int64) ([]domain.IncomeAudit, error) {
	if investmentID <= 0 {
		return nil, app.ErrInvalidIncome
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, storageError(err)
	}
	defer tx.Rollback()
	var exists int
	if err = tx.QueryRowContext(ctx, `SELECT 1 FROM investments WHERE id=?`, investmentID).Scan(&exists); err != nil {
		return nil, storageError(err)
	}
	rows, err := tx.QueryContext(ctx, `SELECT id,created_at FROM incomes WHERE investment_id=? ORDER BY id`, investmentID)
	if err != nil {
		return nil, storageError(err)
	}
	var ids []int64
	var times []string
	for rows.Next() {
		var id int64
		var created string
		if err = rows.Scan(&id, &created); err != nil {
			rows.Close()
			return nil, storageError(err)
		}
		ids = append(ids, id)
		times = append(times, created)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, storageError(err)
	}
	var result []domain.IncomeAudit
	for i, id := range ids {
		original, e := loadIncome(ctx, tx, id)
		if e != nil {
			return nil, e
		}
		revisions, e := incomeHistory(ctx, tx, id)
		if e != nil {
			return nil, e
		}
		result = append(result, domain.IncomeAudit{Original: original, CreatedAt: times[i], Origin: "MANUAL", Revisions: revisions})
	}
	if err = tx.Commit(); err != nil {
		return nil, storageError(err)
	}
	return result, nil
}

func (r *incomeStore) ReinvestmentAudit(ctx context.Context, incomeID int64) ([]domain.ReinvestmentAudit, error) {
	if incomeID <= 0 {
		return nil, app.ErrInvalidIncome
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, storageError(err)
	}
	defer tx.Rollback()
	if _, err = loadIncome(ctx, tx, incomeID); err != nil {
		return nil, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT purchase_id,created_at FROM reinvestments WHERE income_id=? ORDER BY purchase_id`, incomeID)
	if err != nil {
		return nil, storageError(err)
	}
	var result []domain.ReinvestmentAudit
	for rows.Next() {
		item := domain.ReinvestmentAudit{Link: domain.Reinvestment{IncomeID: incomeID}, Origin: "MANUAL"}
		if err = rows.Scan(&item.Link.PurchaseID, &item.CreatedAt); err != nil {
			rows.Close()
			return nil, storageError(err)
		}
		result = append(result, item)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, storageError(err)
	}
	for i := range result {
		rows, err = tx.QueryContext(ctx, `SELECT id,action,reason,origin,created_at FROM reinvestment_revisions WHERE income_id=? AND purchase_id=? ORDER BY id`, incomeID, result[i].Link.PurchaseID)
		if err != nil {
			return nil, storageError(err)
		}
		for rows.Next() {
			rev := domain.ReinvestmentRevision{Link: result[i].Link}
			if err = rows.Scan(&rev.ID, &rev.Action, &rev.Reason, &rev.Origin, &rev.CreatedAt); err != nil {
				rows.Close()
				return nil, storageError(err)
			}
			result[i].Revisions = append(result[i].Revisions, rev)
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return nil, storageError(err)
		}
	}
	if err = tx.Commit(); err != nil {
		return nil, storageError(err)
	}
	return result, nil
}
