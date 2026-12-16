package storage

import (
	"context"
	"database/sql"
	"errors"
	"github.com/gleison/peculi/internal/app"
	"github.com/gleison/peculi/internal/domain"
	"reflect"
	"sort"
)

type movementStore struct{ db *sql.DB }

var _ app.MovementRepository = (*movementStore)(nil)

func (s *Store) Movements() app.MovementRepository { return &movementStore{db: s.db} }

func movementArgs(m domain.Movement) []any {
	var negotiation, settlement, price, fees, tax any
	if m.NegotiationDate != nil {
		negotiation = string(*m.NegotiationDate)
	}
	if m.SettlementDate != nil {
		settlement = string(*m.SettlementDate)
	}
	if m.UnitPrice != nil {
		price = string(*m.UnitPrice)
	}
	if m.Fees != nil {
		fees = string(*m.Fees)
	}
	if m.TaxWithheld != nil {
		tax = string(*m.TaxWithheld)
	}
	return []any{m.ID, m.InvestmentID, m.Source, m.ExternalID, string(m.Type), string(m.EffectiveDate), m.Order, negotiation, settlement, string(m.Quantity), price, string(m.Gross), string(m.Currency), fees, tax, m.Notes}
}
func loadMovement(ctx context.Context, q interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, id int64) (domain.Movement, error) {
	var m domain.Movement
	var nd, sd, price, fees, tax, notes sql.NullString
	err := q.QueryRowContext(ctx, `SELECT id,investment_id,source,external_id,movement_type,effective_date,movement_order,negotiation_date,settlement_date,quantity,unit_price,gross,currency,fees,tax_withheld,notes FROM movements WHERE id=?`, id).Scan(&m.ID, &m.InvestmentID, &m.Source, &m.ExternalID, &m.Type, &m.EffectiveDate, &m.Order, &nd, &sd, &m.Quantity, &price, &m.Gross, &m.Currency, &fees, &tax, &notes)
	if err != nil {
		return domain.Movement{}, storageError(err)
	}
	m.Notes = notes.String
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
	return m, nil
}

type movementQuery interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func loadMovements(ctx context.Context, q movementQuery, id int64) ([]domain.Movement, error) {
	rows, e := q.QueryContext(ctx, `SELECT id FROM movements WHERE investment_id=? ORDER BY effective_date,movement_order,id`, id)
	if e != nil {
		return nil, storageError(e)
	}
	defer rows.Close()
	var result []domain.Movement
	for rows.Next() {
		var mid int64
		if e = rows.Scan(&mid); e != nil {
			return nil, storageError(e)
		}
		m, e := loadMovement(ctx, q, mid)
		if e != nil {
			return nil, e
		}
		revisions, e := movementHistory(ctx, q, mid)
		if e != nil {
			return nil, e
		}
		if len(revisions) > 0 {
			latest := revisions[len(revisions)-1]
			if latest.Action == "CANCELLATION" {
				continue
			}
			m = latest.Movement
		}
		result = append(result, m)
	}
	if err := rows.Err(); err != nil {
		return nil, storageError(err)
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].EffectiveDate != result[j].EffectiveDate {
			return result[i].EffectiveDate < result[j].EffectiveDate
		}
		return result[i].Order < result[j].Order
	})
	return result, nil
}

func (r *movementStore) CreateMovement(ctx context.Context, candidate domain.Movement) (domain.Movement, error) {
	return r.CreateMovementWithOrigin(ctx, candidate, domain.OriginManual)
}

func (r *movementStore) CreateMovementWithOrigin(ctx context.Context, candidate domain.Movement, origin domain.MovementOrigin) (domain.Movement, error) {
	if candidate.ID != 0 || !origin.ValidCreation() {
		return domain.Movement{}, app.ErrInvalidMovement
	}
	tx, e := r.db.BeginTx(ctx, nil)
	if e != nil {
		return domain.Movement{}, storageError(e)
	}
	defer tx.Rollback()
	confirmed, err := checkDraftConfirmation(ctx, tx, "movement", candidate.ExternalID)
	if err != nil {
		return domain.Movement{}, err
	}
	var existingID int64
	e = tx.QueryRowContext(ctx, "SELECT id FROM movements WHERE source=? AND investment_id=? AND external_id=?", candidate.Source, candidate.InvestmentID, candidate.ExternalID).Scan(&existingID)
	if e == nil {
		history, err := movementHistory(ctx, tx, existingID)
		if err != nil {
			return domain.Movement{}, err
		}
		if len(history) != 0 {
			return domain.Movement{}, app.ErrConflict
		}
		var existingOrigin domain.MovementOrigin
		if err := tx.QueryRowContext(ctx, "SELECT origin FROM movement_provenance WHERE movement_id=?", existingID).Scan(&existingOrigin); err != nil {
			return domain.Movement{}, storageError(err)
		}
		if existingOrigin != origin && existingOrigin != domain.OriginLegacy {
			return domain.Movement{}, app.ErrConflict
		}
		old, e := loadMovement(ctx, tx, existingID)
		if e != nil {
			return domain.Movement{}, e
		}
		candidate.ID = old.ID
		if !reflect.DeepEqual(old, candidate) {
			return domain.Movement{}, app.ErrConflict
		}
		if err = recordDraftConfirmation(ctx, tx, confirmed, old.ID); err != nil {
			return domain.Movement{}, err
		}
		if err = tx.Commit(); err != nil {
			return domain.Movement{}, storageError(err)
		}
		return old, nil
	}
	if !errors.Is(e, sql.ErrNoRows) {
		return domain.Movement{}, storageError(e)
	}
	if !domain.ValidManualIdentity(candidate) {
		return domain.Movement{}, app.ErrInvalidMovement
	}
	var currency domain.Currency
	var class domain.AssetClass
	if e = tx.QueryRowContext(ctx, "SELECT a.currency, a.asset_class FROM investments i JOIN assets a ON a.id=i.asset_id WHERE i.id=?", candidate.InvestmentID).Scan(&currency, &class); e != nil {
		return domain.Movement{}, storageError(e)
	}
	if !supportsQuantityMovements(class) {
		return domain.Movement{}, app.ErrInvalidMovement
	}
	if e = candidate.Validate(currency); e != nil {
		return domain.Movement{}, app.ErrInvalidMovement
	}
	items, e := loadMovements(ctx, tx, candidate.InvestmentID)
	if e != nil {
		return domain.Movement{}, e
	}
	items = append(items, candidate)
	if e = validateIncomeSequence(ctx, tx, candidate.InvestmentID, nil, items); e != nil {
		return domain.Movement{}, e
	}
	zero := domain.DecimalForZero()
	if _, e = domain.ApplyMovements(zero, currency, items); e != nil {
		if errors.Is(e, domain.ErrShortPosition) {
			return domain.Movement{}, app.ErrShortPosition
		}
		return domain.Movement{}, app.ErrInvalidMovement
	}
	args := movementArgs(candidate)[1:]
	result, e := tx.ExecContext(ctx, `INSERT INTO movements(investment_id,source,external_id,movement_type,effective_date,movement_order,negotiation_date,settlement_date,quantity,unit_price,gross,currency,fees,tax_withheld,notes) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, args...)
	if e != nil {
		return domain.Movement{}, storageError(e)
	}
	candidate.ID, e = result.LastInsertId()
	if e != nil {
		return domain.Movement{}, storageError(e)
	}
	if _, e = tx.ExecContext(ctx, `INSERT INTO movement_provenance(movement_id,origin,created_at) VALUES(?,?,strftime('%Y-%m-%dT%H:%M:%fZ','now'))`, candidate.ID, origin); e != nil {
		return domain.Movement{}, storageError(e)
	}
	if err = recordDraftConfirmation(ctx, tx, confirmed, candidate.ID); err != nil {
		return domain.Movement{}, err
	}
	if e = tx.Commit(); e != nil {
		return domain.Movement{}, storageError(e)
	}
	return candidate, nil
}
func (r *movementStore) ListMovements(ctx context.Context, id int64) ([]domain.Movement, error) {
	if _, err := r.quantityInvestment(ctx, id); err != nil {
		return nil, err
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, storageError(err)
	}
	defer tx.Rollback()
	items, err := loadMovements(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, storageError(err)
	}
	return items, nil
}
func supportsQuantityMovements(class domain.AssetClass) bool {
	switch class {
	case domain.AssetACAO, domain.AssetFII, domain.AssetETF, domain.AssetSTOCK, domain.AssetREIT, domain.AssetTESOURO:
		return true
	default:
		return false
	}
}

func (r *movementStore) Position(ctx context.Context, id int64) (domain.Position, error) {
	currency, err := r.quantityInvestment(ctx, id)
	if err != nil {
		return domain.Position{}, err
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.Position{}, storageError(err)
	}
	defer tx.Rollback()
	items, err := loadMovements(ctx, tx, id)
	if err != nil {
		return domain.Position{}, err
	}
	position, err := domain.ApplyMovements(domain.DecimalForZero(), currency, items)
	if err != nil {
		return domain.Position{}, err
	}
	if err := tx.Commit(); err != nil {
		return domain.Position{}, storageError(err)
	}
	return position, nil
}

func (r *movementStore) quantityInvestment(ctx context.Context, id int64) (domain.Currency, error) {
	var currency domain.Currency
	var class domain.AssetClass
	if err := r.db.QueryRowContext(ctx, "SELECT a.currency, a.asset_class FROM investments i JOIN assets a ON a.id=i.asset_id WHERE i.id=?", id).Scan(&currency, &class); err != nil {
		return "", storageError(err)
	}
	if !supportsQuantityMovements(class) {
		return "", app.ErrInvalidMovement
	}
	return currency, nil
}
