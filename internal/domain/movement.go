package domain

import (
	"errors"
	"sort"
	"strings"
)

var (
	ErrInvalidMovement   = errors.New("invalid movement")
	ErrShortPosition     = errors.New("movement exceeds position")
	ErrDuplicateOrder    = errors.New("duplicate movement order")
	ErrMixedInvestments  = errors.New("movements belong to different investments")
	ErrInvalidEventDates = errors.New("invalid movement dates")
)

type MovementType string

const (
	MovementPurchase MovementType = "COMPRA"
	MovementSale     MovementType = "VENDA"
)

// Movement is an immutable fact. Optional values remain absent as pointers.
type Movement struct {
	ID              int64
	InvestmentID    int64
	Source          string
	ExternalID      string
	Type            MovementType
	EffectiveDate   CivilDate
	Order           int64
	NegotiationDate *CivilDate
	SettlementDate  *CivilDate
	Quantity        Quantity
	UnitPrice       *Price
	Gross           Money
	Currency        Currency
	Fees            *Money
	TaxWithheld     *Money
	Notes           string
}

type Position struct {
	Quantity Decimal
	Cost     Decimal
}

type MovementApplication struct {
	Before      Position
	After       Position
	CostReduced Decimal
}

func (m Movement) Validate(currency Currency) error {
	if m.InvestmentID <= 0 || m.Order <= 0 || strings.TrimSpace(m.Source) == "" || strings.TrimSpace(m.ExternalID) == "" || (m.Type != MovementPurchase && m.Type != MovementSale) {
		return ErrInvalidMovement
	}
	if _, err := ParseCivilDate(string(m.EffectiveDate)); err != nil {
		return ErrInvalidMovement
	}
	if m.NegotiationDate != nil {
		if _, err := ParseCivilDate(string(*m.NegotiationDate)); err != nil {
			return ErrInvalidMovement
		}
	}
	if m.SettlementDate != nil {
		if _, err := ParseCivilDate(string(*m.SettlementDate)); err != nil {
			return ErrInvalidMovement
		}
	}
	if m.NegotiationDate != nil && string(*m.NegotiationDate) > string(m.EffectiveDate) {
		return ErrInvalidEventDates
	}
	if m.SettlementDate != nil && string(*m.SettlementDate) < string(m.EffectiveDate) {
		return ErrInvalidEventDates
	}
	if m.Currency != currency || m.Currency != BRL && m.Currency != USD {
		return ErrInvalidMovement
	}
	q, err := m.Quantity.Decimal()
	if err != nil || q.IsZero() {
		return ErrInvalidMovement
	}
	g, err := m.Gross.Decimal()
	if err != nil {
		return ErrInvalidMovement
	}
	if m.UnitPrice != nil {
		p, e := m.UnitPrice.Decimal()
		if e != nil {
			return ErrInvalidMovement
		}
		product, e := q.Mul(p)
		if e != nil {
			return ErrInvalidMovement
		}
		a, e := product.FormatMoney()
		if e != nil {
			return ErrInvalidMovement
		}
		b, e := g.FormatMoney()
		if e != nil || a != b {
			return ErrInvalidMovement
		}
	}
	if m.Fees != nil {
		if _, err := m.Fees.Decimal(); err != nil {
			return ErrInvalidMovement
		}
	}
	if m.TaxWithheld != nil {
		if _, err := m.TaxWithheld.Decimal(); err != nil {
			return ErrInvalidMovement
		}
	}
	return nil
}

func DecimalForZero() Position {
	return Position{Quantity: Decimal{text: "0"}, Cost: Decimal{text: "0"}}
}

func NewPosition(quantity Quantity, cost Money) (Position, error) {
	q, err := quantity.Decimal()
	if err != nil {
		return Position{}, err
	}
	c, err := cost.Decimal()
	if err != nil {
		return Position{}, err
	}
	return Position{Quantity: q, Cost: c}, nil
}

func ApplyMovements(initial Position, currency Currency, movements []Movement) (Position, error) {
	if initial.Quantity.text == "" && initial.Cost.text == "" {
		initial = DecimalForZero()
	}
	if initial.Quantity.text == "" || initial.Cost.text == "" {
		return Position{}, ErrInvalidMovement
	}
	ordered := append([]Movement(nil), movements...)
	sort.SliceStable(ordered, func(i, j int) bool {
		if ordered[i].EffectiveDate != ordered[j].EffectiveDate {
			return ordered[i].EffectiveDate < ordered[j].EffectiveDate
		}
		return ordered[i].Order < ordered[j].Order
	})
	if len(ordered) > 1 {
		investmentID := ordered[0].InvestmentID
		for _, movement := range ordered[1:] {
			if movement.InvestmentID != investmentID {
				return Position{}, ErrMixedInvestments
			}
		}
	}
	for i := 1; i < len(ordered); i++ {
		if ordered[i-1].EffectiveDate == ordered[i].EffectiveDate && ordered[i-1].Order == ordered[i].Order {
			return Position{}, ErrDuplicateOrder
		}
	}
	position := initial
	for _, movement := range ordered {
		if err := movement.Validate(currency); err != nil {
			return Position{}, ErrInvalidMovement
		}
		q, err := movement.Quantity.Decimal()
		if err != nil {
			return Position{}, ErrInvalidMovement
		}
		gross, err := movement.Gross.Decimal()
		if err != nil {
			return Position{}, ErrInvalidMovement
		}
		switch movement.Type {
		case MovementPurchase:
			fee := Decimal{text: "0"}
			if movement.Fees != nil {
				fee, err = movement.Fees.Decimal()
				if err != nil {
					return Position{}, ErrInvalidMovement
				}
			}
			cost, err := gross.Add(fee)
			if err != nil {
				return Position{}, err
			}
			position.Cost, err = position.Cost.Add(cost)
			if err != nil {
				return Position{}, err
			}
			position.Quantity, err = position.Quantity.Add(q)
			if err != nil {
				return Position{}, err
			}
		case MovementSale:
			cmp, err := q.Cmp(position.Quantity)
			if err != nil || cmp > 0 {
				return Position{}, ErrShortPosition
			}
			if cmp == 0 {
				position.Quantity = Decimal{text: "0"}
				position.Cost = Decimal{text: "0"}
			} else {
				reduction, err := ReduceCost(position.Cost, position.Quantity, q)
				if err != nil {
					return Position{}, err
				}
				position.Quantity, position.Cost = reduction.RemainingQuantity, reduction.RemainingCost
			}
		}
	}
	return position, nil
}

// ApplyMovement returns the exact effect of one fact on a position.
func ApplyMovement(position Position, currency Currency, movement Movement) (MovementApplication, error) {
	if err := movement.Validate(currency); err != nil {
		return MovementApplication{}, err
	}
	after, err := ApplyMovements(position, currency, []Movement{movement})
	if err != nil {
		return MovementApplication{}, err
	}
	reduced := Decimal{text: "0"}
	if movement.Type == MovementSale {
		reduced, err = position.Cost.Sub(after.Cost)
		if err != nil {
			return MovementApplication{}, err
		}
	}
	return MovementApplication{Before: position, After: after, CostReduced: reduced}, nil
}
