package storage

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/gleison/peculi/internal/app"
	"github.com/gleison/peculi/internal/domain"
)

func TestIncomeTaxLimitAtomicRetry(t *testing.T) {
	ctx := context.Background()
	s := openTestStore(t)
	c := newAssetCategory(t, s, "income-tax-limit")
	inv, err := s.Investments().Create(ctx, domain.Investment{Code: "tax-limit", CategoryID: c.ID, State: domain.InvestmentOpen, Method: domain.ValuationMANUAL, Asset: domain.Asset{Class: domain.AssetREIT, Name: "REIT", Currency: domain.USD}})
	if err != nil {
		t.Fatal(err)
	}
	value := domain.Income{InvestmentID: inv.ID, Nature: domain.IncomeUnclassified, Currency: domain.USD, Gross: "10", ReceiptDate: "2025-01-01", Order: 1}
	for range domain.MaxIncomeTaxes {
		value.Taxes = append(value.Taxes, domain.IncomeTax{Country: "US", Currency: domain.USD})
	}
	oversized := value
	oversized.Taxes = append(append([]domain.IncomeTax(nil), value.Taxes...), domain.IncomeTax{Country: "BR", Currency: domain.BRL})
	repo := s.Incomes()
	if _, err = repo.CreateIncome(ctx, oversized, "create-limit"); !errors.Is(err, domain.ErrInvalidIncome) && !errors.Is(err, app.ErrInvalidIncome) {
		t.Fatalf("oversized create: %v", err)
	}
	fact, err := repo.CreateIncome(ctx, value, "create-limit")
	if err != nil {
		t.Fatalf("retry create: %v", err)
	}
	oversized.ID = fact.ID
	revision := domain.IncomeRevision{IncomeID: fact.ID, Action: "CORRECTION", Reason: "ENTRY_ERROR", Origin: "MANUAL", Income: oversized}
	if err = repo.ReviseIncome(ctx, revision, "revise-limit"); !errors.Is(err, domain.ErrInvalidIncome) && !errors.Is(err, app.ErrInvalidIncome) {
		t.Fatalf("oversized revision: %v", err)
	}
	history, err := repo.IncomeHistory(ctx, fact.ID)
	if err != nil || len(history) != 0 {
		t.Fatalf("failed revision wrote history: %v %v", history, err)
	}
	revision.Income = fact
	revision.Income.Nature = domain.IncomeDividend
	if err = repo.ReviseIncome(ctx, revision, "revise-limit"); err != nil {
		t.Fatalf("retry revision: %v", err)
	}
	history, err = repo.IncomeHistory(ctx, fact.ID)
	if err != nil || len(history) != 1 || len(history[0].Income.Taxes) != domain.MaxIncomeTaxes {
		t.Fatalf("revision lost taxes: %v %v", history, err)
	}
}

func TestIncomePersistenceRevisionAndLinks(t *testing.T) {
	ctx := context.Background()
	s := openTestStore(t)
	c := newAssetCategory(t, s, "income")
	inv, err := s.Investments().Create(ctx, domain.Investment{Code: "income", CategoryID: c.ID, State: domain.InvestmentOpen, Method: domain.ValuationMANUAL, Asset: domain.Asset{Class: domain.AssetREIT, Name: "REIT", Currency: domain.USD}})
	if err != nil {
		t.Fatal(err)
	}
	zero := domain.Money("0.00")
	amount := domain.Money("3.25")
	date := domain.CivilDate("2025-01-01")
	value := domain.Income{InvestmentID: inv.ID, Nature: domain.IncomeUnclassified, Currency: domain.USD, Gross: "20.00", ReceiptDate: date, Order: 1, Fees: &domain.IncomeFee{Currency: domain.BRL, Amount: "1.00"}, Taxes: []domain.IncomeTax{{Country: "US", Currency: domain.USD, Amount: &amount, PaymentDate: &date, Adjustment: &domain.TaxAdjustment{Amount: "1.00", Date: date, Description: "Restituição"}}, {Country: "BR", Currency: domain.BRL, Amount: &zero}, {Country: "US", Currency: domain.USD}}}
	service := app.NewIncomeService(s.Incomes())
	income, err := service.Create(ctx, value, "create")
	if err != nil {
		t.Fatal(err)
	}
	retry, err := service.Create(ctx, value, "create")
	if err != nil || !reflect.DeepEqual(retry, income) {
		t.Fatalf("retry: %#v %v", retry, err)
	}
	changed := value
	changed.Gross = "21"
	if _, err = service.Create(ctx, changed, "create"); !errors.Is(err, app.ErrConflict) {
		t.Fatalf("conflict: %v", err)
	}
	list, err := service.List(ctx, inv.ID)
	if err != nil || len(list) != 1 || !reflect.DeepEqual(list[0], income) || !list[0].ClassificationPending() {
		t.Fatalf("list %#v %v", list, err)
	}
	position, err := s.Movements().Position(ctx, inv.ID)
	if err != nil || position.Quantity.String() != "0" || position.Cost.String() != "0" {
		t.Fatalf("position %#v %v", position, err)
	}
	purchase := movementForStorage("purchase", inv.ID, domain.MovementPurchase, 2, "1", "10")
	purchase.Currency = domain.USD
	purchase, err = s.Movements().CreateMovement(ctx, purchase)
	if err != nil {
		t.Fatal(err)
	}
	link := domain.Reinvestment{IncomeID: income.ID, PurchaseID: purchase.ID}
	if err = service.LinkReinvestment(ctx, link, "link"); err != nil {
		t.Fatal(err)
	}
	if err = service.LinkReinvestment(ctx, link, "link"); err != nil {
		t.Fatal(err)
	}
	revision := domain.IncomeRevision{IncomeID: income.ID, Action: "CORRECTION", Reason: "ENTRY_ERROR", Origin: "MANUAL", Income: income}
	revision.Income.Nature = domain.IncomeDividend
	if err = service.Revise(ctx, revision, "revision"); err != nil {
		t.Fatal(err)
	}
	if err = service.Revise(ctx, revision, "revision"); err != nil {
		t.Fatal(err)
	}
	history, err := service.History(ctx, income.ID)
	if err != nil || len(history) != 1 || !reflect.DeepEqual(history[0].Income, revision.Income) {
		t.Fatalf("history %#v %v", history, err)
	}
	invalid := revision
	invalid.PreviousRevisionID = history[0].ID
	invalid.Income.ReceiptDate = "2025-01-02"
	if err = service.Revise(ctx, invalid, "invalid-revision"); !errors.Is(err, app.ErrConflict) {
		t.Fatalf("invalid linked date: %v", err)
	}
	cancel := domain.IncomeRevision{IncomeID: income.ID, PreviousRevisionID: history[0].ID, Action: "CANCELLATION", Reason: "ENTRY_ERROR", Origin: "MANUAL"}
	if err = service.Revise(ctx, cancel, "cancel"); !errors.Is(err, app.ErrConflict) {
		t.Fatalf("linked cancellation: %v", err)
	}
	mr := domain.MovementRevision{MovementID: purchase.ID, Action: "CANCELLATION", Reason: "ENTRY_ERROR", Origin: "MANUAL"}
	if err = s.Movements().ReviseMovement(ctx, mr); !errors.Is(err, app.ErrConflict) {
		t.Fatalf("purchase cancellation: %v", err)
	}
	history, err = service.History(ctx, income.ID)
	if err != nil || len(history) != 1 {
		t.Fatalf("rollback %#v %v", history, err)
	}
	for _, ids := range [][2]int64{{income.ID, 0}, {0, purchase.ID}} {
		links, err := service.ListReinvestments(ctx, ids[0], ids[1])
		if err != nil || len(links) != 1 || links[0] != link {
			t.Fatalf("links: %#v %v", links, err)
		}
	}
	if err = service.CancelReinvestment(ctx, link, "ENTRY_ERROR", "unlink"); err != nil {
		t.Fatal(err)
	}
	if err = service.CancelReinvestment(ctx, link, "ENTRY_ERROR", "unlink"); err != nil {
		t.Fatal(err)
	}
	if err = service.CancelReinvestment(ctx, link, "DUPLICATE", "unlink"); !errors.Is(err, app.ErrConflict) {
		t.Fatalf("retry mismatch: %v", err)
	}
	links, err := service.ListReinvestments(ctx, income.ID, 0)
	if err != nil || len(links) != 0 {
		t.Fatalf("canceled links: %#v %v", links, err)
	}
	if err = service.LinkReinvestment(ctx, link, "relink"); err != nil {
		t.Fatal(err)
	}
	linkHistory, err := service.ReinvestmentHistory(ctx, link)
	if err != nil || len(linkHistory) != 2 || linkHistory[0].Action != "CANCELLATION" || linkHistory[1].Action != "REACTIVATION" {
		t.Fatalf("link history: %#v %v", linkHistory, err)
	}
	if err = service.CancelReinvestment(ctx, link, "ENTRY_ERROR", "unlink-again"); err != nil {
		t.Fatal(err)
	}
	if err = service.Revise(ctx, cancel, "cancel"); err != nil {
		t.Fatalf("cancellation after unlink: %v", err)
	}
	if err = service.LinkReinvestment(ctx, link, "bad-relink"); !errors.Is(err, app.ErrConflict) {
		t.Fatalf("canceled income re-link: %v", err)
	}
	audit, err := service.Audit(ctx, inv.ID)
	if err != nil || len(audit) != 1 || !reflect.DeepEqual(audit[0].Original, income) || audit[0].CreatedAt == "" || audit[0].Origin != "MANUAL" || len(audit[0].Revisions) != 2 {
		t.Fatalf("income audit: %#v %v", audit, err)
	}
	linkAudit, err := service.ReinvestmentAudit(ctx, income.ID)
	if err != nil || len(linkAudit) != 1 || linkAudit[0].Link != link || linkAudit[0].CreatedAt == nil || *linkAudit[0].CreatedAt == "" || linkAudit[0].Origin != "MANUAL" || len(linkAudit[0].Revisions) != 3 {
		t.Fatalf("link audit: %#v %v", linkAudit, err)
	}
}
