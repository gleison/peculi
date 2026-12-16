package storage

import (
	"context"
	"testing"

	"github.com/gleison/peculi/internal/app"
	"github.com/gleison/peculi/internal/domain"
)

func TestIncomeWithLargeMovementOrder(t *testing.T) {
	ctx := context.Background()
	s := openTestStore(t)
	category := newAssetCategory(t, s, "large-order")
	investment, err := s.Investments().Create(ctx, domain.Investment{Code: "large-order", CategoryID: category.ID, State: domain.InvestmentOpen, Method: domain.ValuationMANUAL, Asset: domain.Asset{Class: domain.AssetETF, Name: "ETF", Currency: domain.BRL}})
	if err != nil {
		t.Fatal(err)
	}
	purchase, err := s.Movements().CreateMovement(ctx, movementForStorage("large-order-purchase", investment.ID, domain.MovementPurchase, 2147483648, "1", "10"))
	if err != nil {
		t.Fatal(err)
	}
	service := app.NewIncomeService(s.Incomes())
	income, err := service.Create(ctx, domain.Income{InvestmentID: investment.ID, Nature: domain.IncomeUnclassified, Currency: domain.BRL, Gross: "1", ReceiptDate: purchase.EffectiveDate, Order: 2147483649}, "large-order-income")
	if err != nil {
		t.Fatal(err)
	}
	revision := domain.IncomeRevision{IncomeID: income.ID, Action: "CORRECTION", Reason: "ENTRY_ERROR", Origin: "MANUAL", Income: income}
	revision.Income.Gross = "2"
	if err := service.Revise(ctx, revision, "large-order-revision"); err != nil {
		t.Fatal(err)
	}
	movementRevision := domain.MovementRevision{MovementID: purchase.ID, Action: "CORRECTION", Reason: "ENTRY_ERROR", Origin: "MANUAL", Movement: purchase}
	movementRevision.Movement.Gross = "11"
	if err := s.Movements().ReviseMovement(ctx, movementRevision); err != nil {
		t.Fatal(err)
	}
}
