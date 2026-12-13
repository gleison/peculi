package domain

import (
	"errors"
	"testing"
)

func testMovement(t *testing.T, typ MovementType, date string, order int64, qty, price, gross string) Movement {
	t.Helper()
	d, _ := ParseCivilDate(date)
	q, _ := ParseQuantity(qty)
	p, _ := ParsePrice(price)
	g, _ := ParseMoney(gross)
	return Movement{InvestmentID: 1, Source: "manual", ExternalID: string(typ) + date, Type: typ, EffectiveDate: d, Order: order, Quantity: q, UnitPrice: &p, Gross: g, Currency: BRL}
}
func TestApplyMovementsWeightedAverageAndFullClose(t *testing.T) {
	buy1 := testMovement(t, MovementPurchase, "2025-01-02", 1, "1.5", "100", "150")
	buy2 := testMovement(t, MovementPurchase, "2025-01-03", 1, "2.5", "200", "500")
	sale := testMovement(t, MovementSale, "2025-01-04", 1, "1", "999", "999")
	end := testMovement(t, MovementSale, "2025-01-05", 1, "3", "1", "3")
	position, err := ApplyMovements(DecimalForZero(), BRL, []Movement{end, buy2, sale, buy1})
	if err != nil {
		t.Fatal(err)
	}
	if position.Quantity.String() != "0" || position.Cost.String() != "0" {
		t.Fatalf("position=%v want zero", position)
	}
	partial, err := ApplyMovements(DecimalForZero(), BRL, []Movement{buy1, buy2, sale})
	if err != nil {
		t.Fatal(err)
	}
	if partial.Quantity.String() != "3" || partial.Cost.String() != "487.5" {
		t.Fatalf("partial=%v want 3/487.5", partial)
	}
}
func TestSuccessiveSalesUseWeightedCostAndDoNotUseSalePrice(t *testing.T) {
	buy := testMovement(t, MovementPurchase, "2025-01-02", 1, "3", "100", "300")
	first := testMovement(t, MovementSale, "2025-01-03", 1, "1", "999", "999")
	second := testMovement(t, MovementSale, "2025-01-04", 1, "1", "1", "1")
	position, err := ApplyMovements(DecimalForZero(), BRL, []Movement{buy, first, second})
	if err != nil {
		t.Fatal(err)
	}
	if position.Quantity.String() != "1" || position.Cost.String() != "100" {
		t.Fatalf("position=%v want 1/100", position)
	}
}

func TestPurchaseFeesIncreaseCostButSalePriceDoesNot(t *testing.T) {
	buy := testMovement(t, MovementPurchase, "2025-01-02", 1, "1", "100", "100")
	fee := Money("2.50")
	buy.Fees = &fee
	sale := testMovement(t, MovementSale, "2025-01-03", 1, "1", "1", "1")
	saleFee := Money("3.25")
	sale.Fees = &saleFee
	position, err := ApplyMovements(DecimalForZero(), BRL, []Movement{buy, sale})
	if err != nil {
		t.Fatal(err)
	}
	if position.Cost.String() != "0" {
		t.Fatalf("cost=%s", position.Cost)
	}
	app, err := ApplyMovement(DecimalForZero(), BRL, buy)
	if err != nil || app.After.Cost.String() != "102.5" || app.CostReduced.String() != "0" {
		t.Fatalf("application=%+v err=%v", app, err)
	}
	saleEffect, err := ApplyMovement(app.After, BRL, sale)
	if err != nil || saleEffect.CostReduced.String() != "102.5" {
		t.Fatalf("sale application=%+v err=%v", saleEffect, err)
	}
}

func TestZeroGrossIsPreservedAsAnExplicitFact(t *testing.T) {
	movement := testMovement(t, MovementPurchase, "2025-01-02", 1, "1", "0", "0")
	if err := movement.Validate(BRL); err != nil {
		t.Fatal(err)
	}
	position, err := ApplyMovements(DecimalForZero(), BRL, []Movement{movement})
	if err != nil || position.Cost.String() != "0" || position.Quantity.String() != "1" {
		t.Fatalf("position=%v err=%v", position, err)
	}
}
func TestMovementRejectsPriceGrossDivergenceAndShortSale(t *testing.T) {
	bad := testMovement(t, MovementPurchase, "2025-01-02", 1, "3", "10", "31")
	if err := bad.Validate(BRL); err == nil {
		t.Fatal("expected price/gross validation error")
	}
	sale := testMovement(t, MovementSale, "2025-01-02", 1, "1", "10", "10")
	_, err := ApplyMovements(DecimalForZero(), BRL, []Movement{sale})
	if !errors.Is(err, ErrShortPosition) {
		t.Fatalf("err=%v", err)
	}
}
func TestApplyMovementsRejectsInvalidFacts(t *testing.T) {
	valid := testMovement(t, MovementPurchase, "2025-01-02", 1, "1", "1", "1")
	cases := []struct {
		name string
		edit func(*Movement)
	}{
		{"zero quantity", func(m *Movement) { m.Quantity = "0" }},
		{"invalid currency", func(m *Movement) { m.Currency = "EUR" }},
		{"invalid date", func(m *Movement) { m.EffectiveDate = "2025-02-30" }},
		{"blank source", func(m *Movement) { m.Source = "  " }},
		{"blank external id", func(m *Movement) { m.ExternalID = "  " }},
		{"price mismatch", func(m *Movement) { m.Gross = "2" }},
		{"unknown type", func(m *Movement) { m.Type = "UNKNOWN" }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			candidate := valid
			tc.edit(&candidate)
			if _, err := ApplyMovements(DecimalForZero(), BRL, []Movement{candidate}); !errors.Is(err, ErrInvalidMovement) {
				t.Fatalf("err=%v", err)
			}
		})
	}
}

func TestApplyMovementsRejectsMixedCurrencies(t *testing.T) {
	buyBRL := testMovement(t, MovementPurchase, "2025-01-02", 1, "1", "10", "10")
	buyUSD := buyBRL
	buyUSD.ExternalID = "usd"
	buyUSD.Order = 2
	buyUSD.Currency = USD
	if _, err := ApplyMovements(DecimalForZero(), BRL, []Movement{buyBRL, buyUSD}); !errors.Is(err, ErrInvalidMovement) {
		t.Fatalf("err=%v", err)
	}
}

func TestApplyMovementsRejectsMixedInvestments(t *testing.T) {
	a := testMovement(t, MovementPurchase, "2025-01-02", 1, "1", "1", "1")
	b := testMovement(t, MovementPurchase, "2025-01-03", 1, "1", "1", "1")
	b.InvestmentID = 2
	if _, err := ApplyMovements(DecimalForZero(), BRL, []Movement{a, b}); !errors.Is(err, ErrMixedInvestments) {
		t.Fatalf("err=%v", err)
	}
}

func TestMovementRejectsIncoherentRelatedDates(t *testing.T) {
	movement := testMovement(t, MovementPurchase, "2025-01-10", 1, "1", "1", "1")
	negotiation := CivilDate("2025-01-11")
	movement.NegotiationDate = &negotiation
	if !errors.Is(movement.Validate(BRL), ErrInvalidEventDates) {
		t.Fatal("negotiation after effective date accepted")
	}
	movement.NegotiationDate = nil
	settlement := CivilDate("2025-01-09")
	movement.SettlementDate = &settlement
	if !errors.Is(movement.Validate(BRL), ErrInvalidEventDates) {
		t.Fatal("settlement before effective date accepted")
	}
}

func TestMovementRejectsNegativeValues(t *testing.T) {
	movement := testMovement(t, MovementPurchase, "2025-01-02", 1, "1", "1", "1")
	movement.Quantity = Quantity("-1")
	if movement.Validate(BRL) == nil {
		t.Fatal("negative quantity accepted")
	}
	movement.Quantity = Quantity("1")
	movement.Gross = Money("-1")
	if movement.Validate(BRL) == nil {
		t.Fatal("negative gross accepted")
	}
}

func TestMovementRequiresExplicitOrder(t *testing.T) {
	a := testMovement(t, MovementPurchase, "2025-01-02", 1, "1", "1", "1")
	b := testMovement(t, MovementPurchase, "2025-01-02", 1, "1", "1", "1")
	b.ExternalID = "b"
	_, err := ApplyMovements(DecimalForZero(), BRL, []Movement{a, b})
	if !errors.Is(err, ErrDuplicateOrder) {
		t.Fatalf("err=%v", err)
	}
}
