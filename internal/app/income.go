package app

import (
	"context"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/gleison/peculi/internal/domain"
)

var ErrInvalidIncome = errors.New("invalid income")

// IncomeRepository must atomically validate ordering and reinvestment links
// against current facts when creating or revising an income or a link. Operation
// IDs identify retries: identical commands return the original result, while
// reuse with different content must return ErrConflict, including after revision
// or cancellation.
type IncomeRepository interface {
	CreateIncome(context.Context, domain.Income, string) (domain.Income, error)
	ListIncome(context.Context, int64) ([]domain.Income, error)
	ReviseIncome(context.Context, domain.IncomeRevision, string) error
	IncomeHistory(context.Context, int64) ([]domain.IncomeRevision, error)
	IncomeAudit(context.Context, int64) ([]domain.IncomeAudit, error)
	ReinvestmentAudit(context.Context, int64) ([]domain.ReinvestmentAudit, error)
	LinkReinvestment(context.Context, domain.Reinvestment, string) error
	ListReinvestments(context.Context, int64, int64) ([]domain.Reinvestment, error)
	ReinvestmentHistory(context.Context, domain.Reinvestment) ([]domain.ReinvestmentRevision, error)
	CancelReinvestment(context.Context, domain.Reinvestment, string, string) error
}

type IncomeService interface {
	Create(context.Context, domain.Income, string) (domain.Income, error)
	List(context.Context, int64) ([]domain.Income, error)
	Revise(context.Context, domain.IncomeRevision, string) error
	History(context.Context, int64) ([]domain.IncomeRevision, error)
	Audit(context.Context, int64) ([]domain.IncomeAudit, error)
	ReinvestmentAudit(context.Context, int64) ([]domain.ReinvestmentAudit, error)
	LinkReinvestment(context.Context, domain.Reinvestment, string) error
	ListReinvestments(context.Context, int64, int64) ([]domain.Reinvestment, error)
	ReinvestmentHistory(context.Context, domain.Reinvestment) ([]domain.ReinvestmentRevision, error)
	CancelReinvestment(context.Context, domain.Reinvestment, string, string) error
}

type incomeService struct{ repository IncomeRepository }

func NewIncomeService(repository IncomeRepository) IncomeService {
	return &incomeService{repository: repository}
}

func validIncomeOperationID(id string) bool {
	return len(id) > 0 && len(id) <= 200 && utf8.ValidString(id) && strings.TrimSpace(id) == id && !strings.ContainsAny(id, "\x00\r\n")
}

func (s *incomeService) Create(ctx context.Context, income domain.Income, operationID string) (domain.Income, error) {
	if income.ID != 0 || income.Validate() != nil || !validIncomeOperationID(operationID) {
		return domain.Income{}, ErrInvalidIncome
	}
	if err := ctx.Err(); err != nil {
		return domain.Income{}, err
	}
	result, err := s.repository.CreateIncome(ctx, income, operationID)
	return result, incomeError(err)
}

func (s *incomeService) List(ctx context.Context, investmentID int64) ([]domain.Income, error) {
	if investmentID <= 0 {
		return nil, ErrInvalidIncome
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	result, err := s.repository.ListIncome(ctx, investmentID)
	return result, incomeError(err)
}

func (s *incomeService) Revise(ctx context.Context, revision domain.IncomeRevision, operationID string) error {
	if !revision.ValidMetadata() || revision.ID != 0 || revision.CreatedAt != "" || revision.PreviousRevisionID < 0 || !validIncomeOperationID(operationID) {
		return ErrInvalidIncome
	}
	if revision.Action == "CORRECTION" && (revision.Income.ID != revision.IncomeID || revision.Income.Validate() != nil) {
		return ErrInvalidIncome
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return incomeError(s.repository.ReviseIncome(ctx, revision, operationID))
}

func (s *incomeService) History(ctx context.Context, incomeID int64) ([]domain.IncomeRevision, error) {
	if incomeID <= 0 {
		return nil, ErrInvalidIncome
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	result, err := s.repository.IncomeHistory(ctx, incomeID)
	return result, incomeError(err)
}

func (s *incomeService) Audit(ctx context.Context, investmentID int64) ([]domain.IncomeAudit, error) {
	if investmentID <= 0 {
		return nil, ErrInvalidIncome
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	result, err := s.repository.IncomeAudit(ctx, investmentID)
	return result, incomeError(err)
}

func (s *incomeService) ReinvestmentAudit(ctx context.Context, incomeID int64) ([]domain.ReinvestmentAudit, error) {
	if incomeID <= 0 {
		return nil, ErrInvalidIncome
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	result, err := s.repository.ReinvestmentAudit(ctx, incomeID)
	return result, incomeError(err)
}

func (s *incomeService) LinkReinvestment(ctx context.Context, link domain.Reinvestment, operationID string) error {
	if link.IncomeID <= 0 || link.PurchaseID <= 0 || !validIncomeOperationID(operationID) {
		return ErrInvalidIncome
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return incomeError(s.repository.LinkReinvestment(ctx, link, operationID))
}

// ListReinvestments selects effective links by exactly one endpoint.
func (s *incomeService) ListReinvestments(ctx context.Context, incomeID, purchaseID int64) ([]domain.Reinvestment, error) {
	if incomeID < 0 || purchaseID < 0 || (incomeID == 0) == (purchaseID == 0) {
		return nil, ErrInvalidIncome
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	links, err := s.repository.ListReinvestments(ctx, incomeID, purchaseID)
	return links, incomeError(err)
}

func (s *incomeService) ReinvestmentHistory(ctx context.Context, link domain.Reinvestment) ([]domain.ReinvestmentRevision, error) {
	if link.IncomeID <= 0 || link.PurchaseID <= 0 {
		return nil, ErrInvalidIncome
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	history, err := s.repository.ReinvestmentHistory(ctx, link)
	return history, incomeError(err)
}

func (s *incomeService) CancelReinvestment(ctx context.Context, link domain.Reinvestment, reason, operationID string) error {
	if link.IncomeID <= 0 || link.PurchaseID <= 0 || (reason != "ENTRY_ERROR" && reason != "DUPLICATE") || !validIncomeOperationID(operationID) {
		return ErrInvalidIncome
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return incomeError(s.repository.CancelReinvestment(ctx, link, reason, operationID))
}

func incomeError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, context.Canceled):
		return context.Canceled
	case errors.Is(err, context.DeadlineExceeded):
		return context.DeadlineExceeded
	case errors.Is(err, ErrNotFound):
		return ErrNotFound
	case errors.Is(err, ErrConflict), errors.Is(err, domain.ErrDuplicateOrder):
		return ErrConflict
	case errors.Is(err, ErrInvalidIncome), errors.Is(err, domain.ErrInvalidIncome):
		return ErrInvalidIncome
	default:
		return ErrStorage
	}
}
