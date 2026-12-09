package domain

// CostReduction is an internal nonfiscal projection, not a replacement for facts.
type CostReduction struct {
	Lowered           Decimal
	RemainingCost     Decimal
	RemainingQuantity Decimal
}

// ReduceCost supports only nonnegative costs on the 15-integer/18-fraction grid.
// Grid subtraction and accumulation fit exactly in precision34 (at most33 digits).
func ReduceCost(cost, held, sold Decimal) (CostReduction, error) {
	if !validInput(cost.text, 15, 18, false) || !validInput(held.text, 12, 8, true) || !validInput(sold.text, 12, 8, true) {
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
	grid, err := projection.quantize(18)
	if err != nil {
		return CostReduction{}, err
	}
	lowered, err := calculated(grid, 0, nil)
	if err != nil {
		return CostReduction{}, err
	}
	remaining, err := cost.Sub(lowered)
	if err != nil {
		return CostReduction{}, err
	}
	quantity, err := held.Sub(sold)
	if err != nil {
		return CostReduction{}, err
	}
	// Verify the grid proof's preconditions and each transition, not just closure.
	if !validInput(lowered.text, 15, 18, false) || !validInput(remaining.text, 15, 18, false) || !validInput(quantity.text, 12, 8, true) {
		return CostReduction{}, ErrDecimalArithmetic
	}
	sum, err := lowered.Add(remaining)
	if err != nil {
		return CostReduction{}, err
	}
	if comparison, err := sum.Cmp(cost); err != nil || comparison != 0 {
		return CostReduction{}, ErrDecimalArithmetic
	}
	return CostReduction{Lowered: lowered, RemainingCost: remaining, RemainingQuantity: quantity}, nil
}
