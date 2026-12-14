package app

import (
	"context"
	"errors"

	"github.com/gleison/peculi/internal/domain"
)

var (
	ErrInvalidInvestment       = errors.New("invalid investment")
	ErrArchivedCategory        = errors.New("category is archived")
	ErrUnknownCreationCategory = errors.New("original investment category is unknown")
)

type InvestmentRepository interface {
	Create(context.Context, domain.Investment) (domain.Investment, error)
	List(context.Context) ([]domain.Investment, error)
	Get(context.Context, int64) (domain.Investment, error)
	ChangeCategory(context.Context, int64, int64) error
}

type InvestmentService interface {
	Create(context.Context, domain.Investment) (domain.Investment, error)
	List(context.Context) ([]domain.Investment, error)
	Get(context.Context, int64) (domain.Investment, error)
	ChangeCategory(context.Context, int64, int64) (domain.Investment, error)
}

type investmentService struct{ repository InvestmentRepository }

func NewInvestmentService(repository InvestmentRepository) InvestmentService {
	return &investmentService{repository: repository}
}

func (s *investmentService) Create(ctx context.Context, candidate domain.Investment) (domain.Investment, error) {
	if err := ctx.Err(); err != nil {
		return domain.Investment{}, err
	}
	candidate.Asset.Class = domain.AssetClass(domain.NormalizeMarket(string(candidate.Asset.Class)))
	candidate.Asset.Exchange = domain.NormalizeMarket(candidate.Asset.Exchange)
	candidate.Asset.Symbol = domain.NormalizeMarket(candidate.Asset.Symbol)
	candidate.Asset.Currency = domain.Currency(domain.NormalizeMarket(string(candidate.Asset.Currency)))
	if candidate.ID != 0 || candidate.Asset.ID != 0 || candidate.Asset.Validate() != nil || candidate.Validate() != nil {
		return domain.Investment{}, ErrInvalidInvestment
	}
	result, err := s.repository.Create(ctx, candidate)
	if err != nil {
		return domain.Investment{}, investmentError(err)
	}
	return result, nil
}
func (s *investmentService) List(ctx context.Context) ([]domain.Investment, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	v, e := s.repository.List(ctx)
	if e != nil {
		return nil, investmentError(e)
	}
	return v, nil
}
func (s *investmentService) Get(ctx context.Context, id int64) (domain.Investment, error) {
	if err := ctx.Err(); err != nil {
		return domain.Investment{}, err
	}
	if id <= 0 {
		return domain.Investment{}, ErrInvalidInvestment
	}
	v, e := s.repository.Get(ctx, id)
	if e != nil {
		return domain.Investment{}, investmentError(e)
	}
	return v, nil
}
func (s *investmentService) ChangeCategory(ctx context.Context, id, categoryID int64) (domain.Investment, error) {
	if err := ctx.Err(); err != nil {
		return domain.Investment{}, err
	}
	if id <= 0 || categoryID <= 0 {
		return domain.Investment{}, ErrInvalidInvestment
	}
	if err := s.repository.ChangeCategory(ctx, id, categoryID); err != nil {
		return domain.Investment{}, investmentError(err)
	}
	v, err := s.repository.Get(ctx, id)
	if err != nil {
		return domain.Investment{}, investmentError(err)
	}
	return v, nil
}
func investmentError(err error) error {
	switch {
	case errors.Is(err, context.Canceled):
		return context.Canceled
	case errors.Is(err, context.DeadlineExceeded):
		return context.DeadlineExceeded
	case errors.Is(err, ErrNotFound):
		return ErrNotFound
	case errors.Is(err, ErrUnknownCreationCategory):
		return ErrUnknownCreationCategory
	case errors.Is(err, ErrConflict):
		return ErrConflict
	case errors.Is(err, ErrArchivedCategory):
		return ErrArchivedCategory
	case errors.Is(err, ErrInvalidInvestment):
		return ErrInvalidInvestment
	default:
		return ErrStorage
	}
}
