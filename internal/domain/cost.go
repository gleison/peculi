package domain

// CostReduction is an internal nonfiscal projection, not a replacement for facts.
type CostReduction struct {
	Lowered           Decimal
	RemainingCost     Decimal
	RemainingQuantity Decimal
}

func validNonnegativeProjection(value Decimal) bool {
	if value.text == "" || value.text[0] == '-' {
		return false
	}
	integer, _, ok := plainParts(value.text)
	if !ok || len(integer) > 15 {
		return false
	}
	_, err := ParseDecimal(value.text)
	return err == nil
}

// ReduceCost calculates the proportional reduction using the decimal arithmetic
// context. Presentation rounding must not be applied to intermediate costs.
func ReduceCost(cost, held, sold Decimal) (CostReduction, error) {
	if !validNonnegativeProjection(cost) || !validInput(held.text, 12, 8, true) || !validInput(sold.text, 12, 8, true) {
		return CostReduction{}, ErrInvalidDecimal
	}
	comparison, err := sold.Cmp(held)
	if err != nil {
		return CostReduction{}, err
	}
	if comparison > 0 {
		return CostReduction{}, ErrInvalidDecimal
	}
	zero := Decimal{text: "0"}
	if comparison == 0 {
		return CostReduction{Lowered: cost, RemainingCost: zero, RemainingQuantity: zero}, nil
	}
	projection, err := cost.Mul(sold)
	if err != nil {
		return CostReduction{}, err
	}
	projection, err = projection.Quo(held)
	if err != nil {
		return CostReduction{}, err
	}
	lowered := projection
	remaining, err := cost.Sub(lowered)
	if err != nil {
		return CostReduction{}, err
	}
	quantity, err := held.Sub(sold)
	if err != nil {
		return CostReduction{}, err
	}
	if !validNonnegativeProjection(lowered) || !validNonnegativeProjection(remaining) || !validInput(quantity.text, 12, 8, true) {
		return CostReduction{}, ErrDecimalArithmetic
	}
	return CostReduction{Lowered: lowered, RemainingCost: remaining, RemainingQuantity: quantity}, nil
}
