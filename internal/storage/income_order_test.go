package storage

import (
	"context"
	"errors"
	"testing"

	"github.com/gleison/peculi/internal/app"
	"github.com/gleison/peculi/internal/domain"
)

func TestIncomeAndMovementShareEffectiveOrder(t *testing.T) {
	ctx := context.Background()
	s := openTestStore(t)
	category := newAssetCategory(t, s, "income-order")
	investment, err := s.Investments().Create(ctx, domain.Investment{Code: "income-order", CategoryID: category.ID, State: domain.InvestmentOpen, Method: domain.ValuationMANUAL, Asset: domain.Asset{Class: domain.AssetETF, Name: "ETF", Currency: domain.BRL}})
	if err != nil {
		t.Fatal(err)
	}
	incomes := app.NewIncomeService(s.Incomes())
	input := domain.Income{InvestmentID: investment.ID, Nature: domain.IncomeUnclassified, Currency: domain.BRL, Gross: "10", ReceiptDate: "2025-01-01", Order: 1}
	income, err := incomes.Create(ctx, input, "income-order-create")
	if err != nil {
		t.Fatal(err)
	}
	purchaseInput := movementForStorage("order-purchase", investment.ID, domain.MovementPurchase, 1, "1", "10")
	if _, err = s.Movements().CreateMovement(ctx, purchaseInput); !errors.Is(err, app.ErrConflict) {
		t.Fatalf("movement collision: %v", err)
	}
	purchaseInput.Order = 2
	purchase, err := s.Movements().CreateMovement(ctx, purchaseInput)
	if err != nil {
		t.Fatalf("movement retry after rollback: %v", err)
	}
	other := input
	other.Order = 2
	if _, err = incomes.Create(ctx, other, "income-order-retry"); !errors.Is(err, app.ErrConflict) {
		t.Fatalf("income collision: %v", err)
	}
	other.Order = 3
	if _, err = incomes.Create(ctx, other, "income-order-retry"); err != nil {
		t.Fatalf("income retry after rollback: %v", err)
	}
	revision := domain.IncomeRevision{IncomeID: income.ID, Action: "CORRECTION", Reason: "ENTRY_ERROR", Origin: "MANUAL", Income: income}
	revision.Income.Order = 2
	if err = incomes.Revise(ctx, revision, "income-order-revision"); !errors.Is(err, app.ErrConflict) {
		t.Fatalf("income revision collision: %v", err)
	}
	movementRevision := domain.MovementRevision{MovementID: purchase.ID, Action: "CORRECTION", Reason: "ENTRY_ERROR", Origin: "MANUAL", Movement: purchase}
	movementRevision.Movement.Order = 1
	if err = s.Movements().ReviseMovement(ctx, movementRevision); !errors.Is(err, app.ErrConflict) {
		t.Fatalf("movement revision collision: %v", err)
	}
	history, err := incomes.History(ctx, income.ID)
	if err != nil || len(history) != 0 {
		t.Fatalf("income revision rollback: %#v %v", history, err)
	}
	movementHistory, err := s.Movements().MovementHistory(ctx, purchase.ID)
	if err != nil || len(movementHistory) != 0 {
		t.Fatalf("movement revision rollback: %#v %v", movementHistory, err)
	}
	if err = incomes.Revise(ctx, domain.IncomeRevision{IncomeID: income.ID, Action: "CANCELLATION", Reason: "ENTRY_ERROR", Origin: "MANUAL"}, "income-order-cancel"); err != nil {
		t.Fatal(err)
	}
	if err = s.Movements().ReviseMovement(ctx, movementRevision); err != nil {
		t.Fatalf("canceled order should be available: %v", err)
	}
}
