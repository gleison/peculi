package domain

import (
	"strings"
	"testing"
)

func assertConservation(t *testing.T, before Decimal, reduction CostReduction) {
	t.Helper()
	for _, value := range []Decimal{reduction.Lowered, reduction.RemainingCost} {
		if comparison, err := value.Cmp(before); err != nil || comparison > 0 {
			t.Fatalf("cost reduction exceeded before=%s: lowered=%s remaining=%s", before, reduction.Lowered, reduction.RemainingCost)
		}
	}
	for _, value := range []Decimal{reduction.Lowered, reduction.RemainingCost, reduction.RemainingQuantity} {
		if strings.HasPrefix(value.String(), "-") {
			t.Fatal("negative result")
		}
	}
}
func TestRepeatedCostConservation(t *testing.T) {
	for _, test := range []struct {
		cost, held, sold string
		count            int
	}{
		{"100", "3", "1", 3},
		{"437099304298510.96", "108", "1", 108},
		{"100.00", "1.5", "0.1", 15},
		{"0.000000000000000001", "3", "1", 3},
		{"0", "3", "1", 3},
	} {
		t.Run(test.cost+"/"+test.held, func(t *testing.T) {
			original := decimal(t, test.cost)
			cost, held, sold := original, decimal(t, test.held), decimal(t, test.sold)
			for i := 0; i < test.count; i++ {
				beforeCost, beforeHeld := cost.String(), held.String()
				result, err := ReduceCost(cost, held, sold)
				if err != nil {
					t.Fatalf("sale %d: %v", i, err)
				}
				if cost.String() != beforeCost || held.String() != beforeHeld || original.String() != test.cost {
					t.Fatal("raw facts mutated")
				}
				assertConservation(t, cost, result)
				cost, held = result.RemainingCost, result.RemainingQuantity
			}
			if !cost.IsZero() || !held.IsZero() {
				t.Fatal("full close residual")
			}
		})
	}
}

func TestCostLargeHoldingCounterexample(t *testing.T) {
	cost := decimal(t, "999999999999999.99")
	held := decimal(t, "999999999999.99999999")
	partial, err := ReduceCost(cost, held, decimal(t, "0.00000001"))
	if err != nil {
		t.Fatal(err)
	}
	assertConservation(t, cost, partial)
	if strings.HasPrefix(partial.Lowered.String(), "-") || partial.Lowered.IsZero() {
		t.Fatalf("unexpected lowered cost %s", partial.Lowered)
	}
	closed, err := ReduceCost(partial.RemainingCost, partial.RemainingQuantity, partial.RemainingQuantity)
	if err != nil {
		t.Fatal(err)
	}
	assertConservation(t, partial.RemainingCost, closed)
	if !closed.RemainingCost.IsZero() || !closed.RemainingQuantity.IsZero() {
		t.Fatal("closure failed")
	}
	if closed.Lowered.IsZero() {
		t.Fatal("closing sale did not transfer residual cost")
	}
}
func TestCostGridAndFractionalCases(t *testing.T) {
	for _, test := range []struct{ cost, held, sold, lowered, remaining, quantity string }{
		{"100", "3", "1", "33.33333333333333333333333333333333", "66.66666666666666666666666666666667", "2"},
		{"10", "2.5", "0.5", "2", "8", "2"},
		{"0.000000000000000001", "2", "1", "0.0000000000000000005", "0.0000000000000000005", "1"},
		{"0.000000000000000003", "2", "1", "0.0000000000000000015", "0.0000000000000000015", "1"},
		{"0", "2", "1", "0", "0", "1"},
		{"1.230000000000000000", "0.1", "0.1", "1.230000000000000000", "0", "0"},
	} {
		cost := decimal(t, test.cost)
		result, err := ReduceCost(cost, decimal(t, test.held), decimal(t, test.sold))
		if err != nil {
			t.Fatal(err)
		}
		assertConservation(t, cost, result)
		equalDecimal(t, result.Lowered, test.lowered)
		equalDecimal(t, result.RemainingCost, test.remaining)
		equalDecimal(t, result.RemainingQuantity, test.quantity)
		if test.held == test.sold && result.Lowered.String() != test.cost {
			t.Fatal("full close lost supplied residual scale")
		}
	}
}
func TestCostRejectsUnsupportedInputs(t *testing.T) {
	one := decimal(t, "1")
	for _, text := range []string{"-1", "1000000000000000"} {
		cost := decimal(t, text)
		if _, err := ReduceCost(cost, decimal(t, "2"), one); err != ErrInvalidDecimal {
			t.Fatalf("cost accepted %s: %v", text, err)
		}
		if cost.String() != text {
			t.Fatal("input rounded")
		}
	}
	for _, text := range []string{"0", "-1", "1000000000000", "1.000000000", "0.000000001"} {
		value := decimal(t, text)
		if _, err := ReduceCost(one, value, one); err != ErrInvalidDecimal {
			t.Fatal("unsupported held accepted")
		}
		if _, err := ReduceCost(one, one, value); err != ErrInvalidDecimal {
			t.Fatal("unsupported sold accepted")
		}
	}
	if _, err := ReduceCost(one, one, decimal(t, "2")); err != ErrInvalidDecimal {
		t.Fatal("oversold accepted")
	}
	for _, args := range [][3]Decimal{{{}, one, one}, {one, {}, one}, {one, one, {}}} {
		if _, err := ReduceCost(args[0], args[1], args[2]); err == nil {
			t.Fatal("invalid accepted")
		}
	}
}
