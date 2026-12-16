package app

import (
	"context"
	"errors"
	"testing"

	"github.com/gleison/peculi/internal/domain"
)

type incomeRepositoryStub struct {
	calls       int
	err         error
	operationID string
}

func (r *incomeRepositoryStub) CreateIncome(_ context.Context, income domain.Income, _ string) (domain.Income, error) {
	r.calls++
	return income, r.err
}
func (r *incomeRepositoryStub) ListIncome(context.Context, int64) ([]domain.Income, error) {
	r.calls++
	return nil, r.err
}
func (r *incomeRepositoryStub) ReviseIncome(_ context.Context, _ domain.IncomeRevision, operationID string) error {
	r.calls++
	r.operationID = operationID
	return r.err
}
func (r *incomeRepositoryStub) IncomeHistory(context.Context, int64) ([]domain.IncomeRevision, error) {
	r.calls++
	return nil, r.err
}
func (r *incomeRepositoryStub) IncomeAudit(context.Context, int64) ([]domain.IncomeAudit, error) {
	r.calls++
	return nil, r.err
}
func (r *incomeRepositoryStub) ReinvestmentAudit(context.Context, int64) ([]domain.ReinvestmentAudit, error) {
	r.calls++
	return nil, r.err
}
func (r *incomeRepositoryStub) LinkReinvestment(context.Context, domain.Reinvestment, string) error {
	r.calls++
	return r.err
}

func (r *incomeRepositoryStub) ListReinvestments(context.Context, int64, int64) ([]domain.Reinvestment, error) {
	r.calls++
	return nil, r.err
}
func (r *incomeRepositoryStub) ReinvestmentHistory(context.Context, domain.Reinvestment) ([]domain.ReinvestmentRevision, error) {
	r.calls++
	return nil, r.err
}
func (r *incomeRepositoryStub) CancelReinvestment(context.Context, domain.Reinvestment, string, string) error {
	r.calls++
	return r.err
}

func TestIncomeServiceValidatesBeforeRepository(t *testing.T) {
	r := &incomeRepositoryStub{}
	s := NewIncomeService(r)
	ctx := context.Background()
	income := domain.Income{InvestmentID: 1, Nature: domain.IncomeUnclassified, Currency: domain.USD, Gross: "10", ReceiptDate: "2026-01-01", Order: 1}
	if _, err := s.Create(ctx, income, ""); !errors.Is(err, ErrInvalidIncome) {
		t.Fatalf("missing operation ID: %v", err)
	}
	if _, err := s.Create(ctx, income, "operation"); err != nil || r.calls != 1 {
		t.Fatalf("valid income: %v, calls %d", err, r.calls)
	}
	if err := s.LinkReinvestment(ctx, domain.Reinvestment{IncomeID: 1}, "operation"); !errors.Is(err, ErrInvalidIncome) {
		t.Fatalf("invalid link: %v", err)
	}
	if err := s.Revise(ctx, domain.IncomeRevision{IncomeID: 1, Action: "CORRECTION", Reason: "ENTRY_ERROR", Origin: "MANUAL", Income: income}, "operation"); !errors.Is(err, ErrInvalidIncome) {
		t.Fatalf("mismatched revision ID: %v", err)
	}
	if r.calls != 1 {
		t.Fatalf("invalid commands reached repository: %d", r.calls)
	}
}

func TestIncomeServiceRejectsInvalidOperationIDs(t *testing.T) {
	r := &incomeRepositoryStub{}
	s := NewIncomeService(r)
	income := domain.Income{InvestmentID: 1, Nature: domain.IncomeDividend, Currency: domain.USD, Gross: "10", ReceiptDate: "2026-01-01", Order: 1}
	for _, id := range []string{"", " ", " trailing ", "bad\x00key", "bad\nkey", string(make([]byte, 201))} {
		if _, err := s.Create(context.Background(), income, id); !errors.Is(err, ErrInvalidIncome) {
			t.Fatalf("invalid operation ID %q: %v", id, err)
		}
	}
	if r.calls != 0 {
		t.Fatalf("invalid operations reached repository: %d", r.calls)
	}
}

func TestIncomeRevisionRequiresAndForwardsOperationID(t *testing.T) {
	r := &incomeRepositoryStub{}
	s := NewIncomeService(r)
	revision := domain.IncomeRevision{IncomeID: 1, Action: "CANCELLATION", Reason: "ENTRY_ERROR", Origin: "MANUAL"}
	if err := s.Revise(context.Background(), revision, ""); !errors.Is(err, ErrInvalidIncome) || r.calls != 0 {
		t.Fatalf("missing operation ID: %v, calls %d", err, r.calls)
	}
	if err := s.Revise(context.Background(), revision, "retry-key"); err != nil || r.calls != 1 || r.operationID != "retry-key" {
		t.Fatalf("revision: %v, calls %d, key %q", err, r.calls, r.operationID)
	}
	r.err = ErrConflict
	if err := s.Revise(context.Background(), revision, "retry-key"); !errors.Is(err, ErrConflict) {
		t.Fatalf("retry conflict: %v", err)
	}
}

func TestIncomeServiceMapsRepositoryErrors(t *testing.T) {
	r := &incomeRepositoryStub{err: domain.ErrDuplicateOrder}
	s := NewIncomeService(r)
	if err := s.LinkReinvestment(context.Background(), domain.Reinvestment{IncomeID: 1, PurchaseID: 2}, "operation"); !errors.Is(err, ErrConflict) {
		t.Fatalf("conflict: %v", err)
	}
	r.err = errors.New("database details")
	if _, err := s.List(context.Background(), 1); !errors.Is(err, ErrStorage) {
		t.Fatalf("storage error: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := s.LinkReinvestment(ctx, domain.Reinvestment{IncomeID: 1, PurchaseID: 2}, "operation"); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled: %v", err)
	}
	calls := r.calls
	if _, err := s.List(ctx, 1); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled list: %v", err)
	}
	if _, err := s.History(ctx, 1); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled history: %v", err)
	}
	if r.calls != calls {
		t.Fatal("canceled reads reached repository")
	}
}
