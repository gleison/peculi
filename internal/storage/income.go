package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"reflect"
	"sort"

	"github.com/gleison/peculi/internal/app"
	"github.com/gleison/peculi/internal/domain"
)

type incomeStore struct{ db *sql.DB }

var _ app.IncomeRepository = (*incomeStore)(nil)

func (s *Store) Incomes() app.IncomeRepository { return &incomeStore{db: s.db} }

func incomePayload(v any) (string, error) { b, e := json.Marshal(v); return string(b), e }
func incomeOperation(ctx context.Context, tx *sql.Tx, id, kind, payload string) (int64, bool, error) {
	var k, p string
	var result int64
	err := tx.QueryRowContext(ctx, `SELECT kind,payload,result_id FROM income_operations WHERE operation_id=?`, id).Scan(&k, &p, &result)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, storageError(err)
	}
	if k != kind || p != payload {
		return 0, false, app.ErrConflict
	}
	return result, true, nil
}
func saveIncomeOperation(ctx context.Context, tx *sql.Tx, id, kind, payload string, result int64) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO income_operations(operation_id,kind,payload,result_id) VALUES(?,?,?,?)`, id, kind, payload, result)
	return storageError(err)
}
func loadIncome(ctx context.Context, q movementQuery, id int64) (domain.Income, error) {
	var snapshot string
	var investmentID int64
	if err := q.QueryRowContext(ctx, `SELECT investment_id,snapshot FROM incomes WHERE id=?`, id).Scan(&investmentID, &snapshot); err != nil {
		return domain.Income{}, storageError(err)
	}
	var income domain.Income
	if json.Unmarshal([]byte(snapshot), &income) != nil || income.ID != 0 || income.InvestmentID != investmentID {
		return domain.Income{}, app.ErrStorage
	}
	income.ID = id
	if income.Validate() != nil {
		return domain.Income{}, app.ErrStorage
	}
	return income, nil
}
func incomeHistory(ctx context.Context, q movementQuery, id int64) ([]domain.IncomeRevision, error) {
	rows, err := q.QueryContext(ctx, `SELECT id,coalesce(previous_revision_id,0),action,reason,origin,created_at,snapshot FROM income_revisions WHERE income_id=? ORDER BY id`, id)
	if err != nil {
		return nil, storageError(err)
	}
	defer rows.Close()
	var result []domain.IncomeRevision
	for rows.Next() {
		var r domain.IncomeRevision
		var snapshot string
		r.IncomeID = id
		if err := rows.Scan(&r.ID, &r.PreviousRevisionID, &r.Action, &r.Reason, &r.Origin, &r.CreatedAt, &snapshot); err != nil {
			return nil, storageError(err)
		}
		if json.Unmarshal([]byte(snapshot), &r.Income) != nil {
			return nil, app.ErrStorage
		}
		result = append(result, r)
	}
	return result, storageError(rows.Err())
}
func currentIncome(ctx context.Context, q movementQuery, id int64) (domain.Income, bool, error) {
	original, err := loadIncome(ctx, q, id)
	if err != nil {
		return domain.Income{}, false, err
	}
	history, err := incomeHistory(ctx, q, id)
	if err != nil {
		return domain.Income{}, false, err
	}
	current, canceled, err := domain.ReplayIncomeHistory(original, history)
	if err != nil {
		return domain.Income{}, false, app.ErrStorage
	}
	return current, canceled, nil
}
func loadIncomes(ctx context.Context, q movementQuery, investmentID int64) ([]domain.Income, error) {
	rows, err := q.QueryContext(ctx, `SELECT id FROM incomes WHERE investment_id=? ORDER BY id`, investmentID)
	if err != nil {
		return nil, storageError(err)
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, storageError(err)
		}
		ids = append(ids, id)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, storageError(err)
	}
	var result []domain.Income
	for _, id := range ids {
		income, canceled, err := currentIncome(ctx, q, id)
		if err != nil {
			return nil, err
		}
		if !canceled {
			result = append(result, income)
		}
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].ReceiptDate != result[j].ReceiptDate {
			return result[i].ReceiptDate < result[j].ReceiptDate
		}
		return result[i].Order < result[j].Order
	})
	return result, nil
}
func validateIncomeSequence(ctx context.Context, q movementQuery, investmentID int64, incomes []domain.Income, movements []domain.Movement) error {
	if incomes == nil {
		var err error
		incomes, err = loadIncomes(ctx, q, investmentID)
		if err != nil {
			return err
		}
	}
	if movements == nil {
		var err error
		movements, err = loadMovements(ctx, q, investmentID)
		if err != nil {
			return err
		}
	}
	if err := domain.ValidateIncomeSequence(investmentID, incomes, movements); err != nil {
		if errors.Is(err, domain.ErrDuplicateOrder) {
			return app.ErrConflict
		}
		return app.ErrInvalidIncome
	}
	return nil
}
func (r *incomeStore) CreateIncome(ctx context.Context, income domain.Income, op string) (domain.Income, error) {
	if income.ID != 0 || income.Validate() != nil || op == "" {
		return domain.Income{}, app.ErrInvalidIncome
	}
	payload, err := incomePayload(income)
	if err != nil {
		return domain.Income{}, app.ErrStorage
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.Income{}, storageError(err)
	}
	defer tx.Rollback()
	id, found, err := incomeOperation(ctx, tx, op, "create", payload)
	if err != nil {
		return domain.Income{}, err
	}
	if found {
		return loadIncome(ctx, tx, id)
	}
	var exists int
	if err = tx.QueryRowContext(ctx, `SELECT 1 FROM investments WHERE id=?`, income.InvestmentID).Scan(&exists); err != nil {
		return domain.Income{}, storageError(err)
	}
	items, err := loadIncomes(ctx, tx, income.InvestmentID)
	if err != nil {
		return domain.Income{}, err
	}
	items = append(items, income)
	if err = validateIncomeSequence(ctx, tx, income.InvestmentID, items, nil); err != nil {
		return domain.Income{}, err
	}
	result, err := tx.ExecContext(ctx, `INSERT INTO incomes(investment_id,snapshot) VALUES(?,?)`, income.InvestmentID, payload)
	if err != nil {
		return domain.Income{}, storageError(err)
	}
	income.ID, err = result.LastInsertId()
	if err != nil {
		return domain.Income{}, storageError(err)
	}
	if err = saveIncomeOperation(ctx, tx, op, "create", payload, income.ID); err != nil {
		return domain.Income{}, err
	}
	if err = tx.Commit(); err != nil {
		return domain.Income{}, storageError(err)
	}
	return income, nil
}
func (r *incomeStore) ListIncome(ctx context.Context, id int64) ([]domain.Income, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, storageError(err)
	}
	defer tx.Rollback()
	var exists int
	if err = tx.QueryRowContext(ctx, `SELECT 1 FROM investments WHERE id=?`, id).Scan(&exists); err != nil {
		return nil, storageError(err)
	}
	items, err := loadIncomes(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, storageError(err)
	}
	return items, nil
}
func (r *incomeStore) IncomeHistory(ctx context.Context, id int64) ([]domain.IncomeRevision, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, storageError(err)
	}
	defer tx.Rollback()
	if _, err = loadIncome(ctx, tx, id); err != nil {
		return nil, err
	}
	history, err := incomeHistory(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, storageError(err)
	}
	return history, nil
}
func (r *incomeStore) ReviseIncome(ctx context.Context, revision domain.IncomeRevision, op string) error {
	if !revision.ValidMetadata() || revision.ID != 0 || revision.CreatedAt != "" || revision.PreviousRevisionID < 0 || op == "" {
		return app.ErrInvalidIncome
	}
	payload, err := incomePayload(revision)
	if err != nil {
		return app.ErrStorage
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return storageError(err)
	}
	defer tx.Rollback()
	_, found, err := incomeOperation(ctx, tx, op, "revise", payload)
	if err != nil {
		return err
	}
	if found {
		return nil
	}
	current, canceled, err := currentIncome(ctx, tx, revision.IncomeID)
	if err != nil {
		return err
	}
	history, err := incomeHistory(ctx, tx, revision.IncomeID)
	if err != nil {
		return err
	}
	var previous int64
	if len(history) > 0 {
		previous = history[len(history)-1].ID
	}
	if canceled || previous != revision.PreviousRevisionID {
		return app.ErrConflict
	}
	candidate := revision.Income
	if revision.Action == "CANCELLATION" {
		candidate = current
	} else if candidate.ID != current.ID || candidate.InvestmentID != current.InvestmentID || candidate.Validate() != nil || reflect.DeepEqual(candidate, current) {
		return app.ErrInvalidIncome
	}
	items, err := loadIncomes(ctx, tx, current.InvestmentID)
	if err != nil {
		return err
	}
	updated := make([]domain.Income, 0, len(items))
	for _, item := range items {
		if item.ID == current.ID {
			if revision.Action == "CORRECTION" {
				updated = append(updated, candidate)
			}
		} else {
			updated = append(updated, item)
		}
	}
	if err = validateIncomeSequence(ctx, tx, current.InvestmentID, updated, nil); err != nil {
		return err
	}
	if err = validateIncomeLinks(ctx, tx, current.ID, candidate, revision.Action == "CANCELLATION"); err != nil {
		return err
	}
	snapshot, err := incomePayload(candidate)
	if err != nil {
		return app.ErrStorage
	}
	var prev any
	if previous != 0 {
		prev = previous
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO income_revisions(income_id,previous_revision_id,action,reason,origin,snapshot) VALUES(?,?,?,?,?,?)`, current.ID, prev, revision.Action, revision.Reason, revision.Origin, snapshot)
	if err != nil {
		return storageError(err)
	}
	if err = saveIncomeOperation(ctx, tx, op, "revise", payload, current.ID); err != nil {
		return err
	}
	return storageError(tx.Commit())
}
func validateIncomeLinks(ctx context.Context, q movementQuery, id int64, income domain.Income, canceled bool) error {
	rows, err := q.QueryContext(ctx, `SELECT purchase_id FROM reinvestments r WHERE income_id=? AND `+effectiveReinvestment, id)
	if err != nil {
		return storageError(err)
	}
	var ids []int64
	for rows.Next() {
		var v int64
		if err = rows.Scan(&v); err != nil {
			rows.Close()
			return storageError(err)
		}
		ids = append(ids, v)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return storageError(err)
	}
	for _, purchaseID := range ids {
		if canceled {
			return app.ErrConflict
		}
		purchase, err := effectivePurchase(ctx, q, purchaseID)
		if err != nil {
			return err
		}
		if domain.ValidateReinvestment(income, purchase) != nil {
			return app.ErrConflict
		}
	}
	return nil
}
func effectivePurchase(ctx context.Context, q movementQuery, id int64) (domain.Movement, error) {
	m, err := loadMovement(ctx, q, id)
	if err != nil {
		return m, err
	}
	history, err := movementHistory(ctx, q, id)
	if err != nil {
		return m, err
	}
	if len(history) > 0 {
		last := history[len(history)-1]
		if last.Action == "CANCELLATION" {
			return m, app.ErrConflict
		}
		m = last.Movement
	}
	return m, nil
}
func (r *incomeStore) LinkReinvestment(ctx context.Context, link domain.Reinvestment, op string) error {
	if link.IncomeID <= 0 || link.PurchaseID <= 0 || op == "" {
		return app.ErrInvalidIncome
	}
	payload, err := incomePayload(link)
	if err != nil {
		return app.ErrStorage
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return storageError(err)
	}
	defer tx.Rollback()
	_, found, err := incomeOperation(ctx, tx, op, "link", payload)
	if err != nil {
		return err
	}
	if found {
		return nil
	}
	income, canceled, err := currentIncome(ctx, tx, link.IncomeID)
	if err != nil {
		return err
	}
	if canceled {
		return app.ErrConflict
	}
	purchase, err := effectivePurchase(ctx, tx, link.PurchaseID)
	if err != nil {
		return err
	}
	if domain.ValidateReinvestment(income, purchase) != nil {
		return app.ErrInvalidIncome
	}
	active, exists, err := reinvestmentState(ctx, tx, link)
	if err != nil {
		return err
	}
	if active {
		return app.ErrConflict
	}
	if exists {
		_, err = tx.ExecContext(ctx, `INSERT INTO reinvestment_revisions(income_id,purchase_id,action,reason,origin) VALUES(?,?,'REACTIVATION','ENTRY_ERROR','MANUAL')`, link.IncomeID, link.PurchaseID)
	} else {
		_, err = tx.ExecContext(ctx, `INSERT INTO reinvestments(income_id,purchase_id,created_at) VALUES(?,?,strftime('%Y-%m-%dT%H:%M:%fZ','now'))`, link.IncomeID, link.PurchaseID)
	}
	if err != nil {
		return storageError(err)
	}
	if err = saveIncomeOperation(ctx, tx, op, "link", payload, link.IncomeID); err != nil {
		return err
	}
	return storageError(tx.Commit())
}
func validatePurchaseLinks(ctx context.Context, q movementQuery, candidate domain.Movement, canceled bool) error {
	rows, err := q.QueryContext(ctx, `SELECT income_id FROM reinvestments r WHERE purchase_id=? AND `+effectiveReinvestment, candidate.ID)
	if err != nil {
		return storageError(err)
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err = rows.Scan(&id); err != nil {
			rows.Close()
			return storageError(err)
		}
		ids = append(ids, id)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return storageError(err)
	}
	for _, id := range ids {
		if canceled {
			return app.ErrConflict
		}
		income, dead, err := currentIncome(ctx, q, id)
		if err != nil {
			return err
		}
		if dead || domain.ValidateReinvestment(income, candidate) != nil {
			return app.ErrConflict
		}
	}
	return nil
}
