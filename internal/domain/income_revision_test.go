package domain

import (
	"errors"
	"testing"
)

func TestIncomeSequenceSharesMovementOrder(t *testing.T) {
	income := Income{ID: 1, InvestmentID: 1, Nature: IncomeUnclassified, Currency: USD, Gross: "5", ReceiptDate: "2026-01-01", Order: 1}
	purchase := Movement{ID: 2, InvestmentID: 1, Source: "manual", ExternalID: "key", Type: MovementPurchase, Currency: USD, Gross: "10", Quantity: "1", EffectiveDate: income.ReceiptDate, Order: 1}
	if err := ValidateIncomeSequence(1, []Income{income}, []Movement{purchase}); !errors.Is(err, ErrDuplicateOrder) {
		t.Fatalf("duplicate order: %v", err)
	}
	purchase.Order = 2
	if err := ValidateIncomeSequence(1, []Income{income}, []Movement{purchase}); err != nil {
		t.Fatal(err)
	}
	if err := ValidateIncomeSequence(1, []Income{income, income}, nil); !errors.Is(err, ErrInvalidIncome) {
		t.Fatalf("duplicate income: %v", err)
	}
}

func TestIncomeSequenceRejectsDuplicateFactIdentities(t *testing.T) {
	income := Income{ID: 1, InvestmentID: 1, Nature: IncomeDividend, Currency: USD, Gross: "5", ReceiptDate: "2026-01-01", Order: 1}
	other := income
	other.Order = 2
	if err := ValidateIncomeSequence(1, []Income{income, other}, nil); !errors.Is(err, ErrInvalidIncome) {
		t.Fatalf("duplicate income identity: %v", err)
	}
	purchase := Movement{ID: 2, InvestmentID: 1, Source: "manual", ExternalID: "key", Type: MovementPurchase, Currency: USD, Gross: "10", Quantity: "1", EffectiveDate: income.ReceiptDate, Order: 3}
	otherPurchase := purchase
	otherPurchase.Order = 4
	if err := ValidateIncomeSequence(1, nil, []Movement{purchase, otherPurchase}); !errors.Is(err, ErrInvalidMovement) {
		t.Fatalf("duplicate movement identity: %v", err)
	}
}

func TestReinvestmentValidationAfterChanges(t *testing.T) {
	income := Income{ID: 1, InvestmentID: 1, Nature: IncomeUnclassified, Currency: USD, Gross: "5", ReceiptDate: "2026-01-01", Order: 1}
	purchase := Movement{ID: 2, InvestmentID: 1, Source: "manual", ExternalID: "key", Type: MovementPurchase, Currency: USD, Gross: "10", Quantity: "1", EffectiveDate: "2026-01-01", Order: 2}
	links := []Reinvestment{{IncomeID: 1, PurchaseID: 2}}
	incomes := map[int64]Income{1: income}
	purchases := map[int64]Movement{2: purchase}
	if err := ValidateReinvestments(links, incomes, purchases); err != nil {
		t.Fatal(err)
	}
	purchase.Type = MovementSale
	purchases[2] = purchase
	if ValidateReinvestments(links, incomes, purchases) == nil {
		t.Fatal("revised purchase accepted")
	}
	delete(purchases, 2)
	if ValidateReinvestments(links, incomes, purchases) == nil {
		t.Fatal("canceled purchase accepted")
	}
	purchase.Type = MovementPurchase
	purchases[2] = purchase
	if ValidateReinvestments(append(links, links[0]), incomes, purchases) == nil {
		t.Fatal("duplicate link accepted")
	}
}

func TestIncomeRevisionMetadata(t *testing.T) {
	r := IncomeRevision{IncomeID: 1, Action: "CORRECTION", Reason: "ENTRY_ERROR", Origin: "MANUAL"}
	if !r.ValidMetadata() {
		t.Fatal("valid metadata rejected")
	}
	r.Reason = "arbitrary user text"
	if r.ValidMetadata() {
		t.Fatal("invalid reason accepted")
	}
}
