package storage

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/gleison/peculi/internal/app"
	"github.com/gleison/peculi/internal/domain"
)

func TestIncomeRecoveryCancellationAndRetry(t *testing.T) {
	ctx := context.Background()
	path := testPath(t, filepath.Join(tempDir(t), "income.db"))
	s, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	c := newAssetCategory(t, s, "recovery")
	inv, err := s.Investments().Create(ctx, domain.Investment{Code: "recovery", CategoryID: c.ID, State: domain.InvestmentOpen, Method: domain.ValuationMANUAL, Asset: domain.Asset{Class: domain.AssetETF, Name: "ETF", Currency: domain.BRL}})
	if err != nil {
		t.Fatal(err)
	}
	service := app.NewIncomeService(s.Incomes())
	input := domain.Income{InvestmentID: inv.ID, Nature: domain.IncomeUnclassified, Currency: domain.BRL, Gross: "5.00", ReceiptDate: "2025-01-01", Order: 1}
	income, err := service.Create(ctx, input, "create")
	if err != nil {
		t.Fatal(err)
	}
	conflict := input
	conflict.Order = 1
	if _, err = service.Create(ctx, conflict, "failed"); !errors.Is(err, app.ErrConflict) {
		t.Fatalf("duplicate: %v", err)
	}
	conflict.Order = 2
	second, err := service.Create(ctx, conflict, "failed")
	if err != nil {
		t.Fatalf("retry after rollback: %v", err)
	}
	cancel := domain.IncomeRevision{IncomeID: income.ID, Action: "CANCELLATION", Reason: "ENTRY_ERROR", Origin: "MANUAL"}
	if err = service.Revise(ctx, cancel, "cancel"); err != nil {
		t.Fatal(err)
	}
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	service = app.NewIncomeService(s.Incomes())
	items, err := service.List(ctx, inv.ID)
	if err != nil || len(items) != 1 || items[0].ID != second.ID || !items[0].ClassificationPending() {
		t.Fatalf("reopened %#v %v", items, err)
	}
	history, err := service.History(ctx, income.ID)
	if err != nil || len(history) != 1 || history[0].Income.ID != income.ID {
		t.Fatalf("history %#v %v", history, err)
	}
	if err = service.Revise(ctx, cancel, "cancel"); err != nil {
		t.Fatalf("retry cancellation: %v", err)
	}
	original, err := service.Create(ctx, input, "create")
	if err != nil || original.ID != income.ID {
		t.Fatalf("retry creation: %#v %v", original, err)
	}
}
