package app

import (
	"context"
	"errors"
	"github.com/gleison/peculi/internal/domain"
)

var (
	ErrInvalidMovement = errors.New("invalid movement")
	ErrShortPosition   = errors.New("movement exceeds position")
)

type MovementRepository interface {
	CreateMovement(context.Context, domain.Movement) (domain.Movement, error)
	ListMovements(context.Context, int64) ([]domain.Movement, error)
	Position(context.Context, int64) (domain.Position, error)
}

type MovementService interface {
	Create(context.Context, domain.Movement) (domain.Movement, error)
	List(context.Context, int64) ([]domain.Movement, error)
	Position(context.Context, int64) (domain.Position, error)
}

type movementService struct {
	repository  MovementRepository
	investments InvestmentRepository
}

func NewMovementService(repository MovementRepository, investments InvestmentRepository) MovementService {
	return &movementService{repository: repository, investments: investments}
}
func (s *movementService) Create(ctx context.Context, candidate domain.Movement) (domain.Movement, error) {
	if err := ctx.Err(); err != nil {
		return domain.Movement{}, err
	}
	investment, err := s.investments.Get(ctx, candidate.InvestmentID)
	if err != nil {
		return domain.Movement{}, movementError(err)
	}
	if !supportsQuantityMovements(investment.Asset.Class) {
		return domain.Movement{}, ErrInvalidMovement
	}
	if err := candidate.Validate(investment.Asset.Currency); err != nil {
		return domain.Movement{}, ErrInvalidMovement
	}
	v, err := s.repository.CreateMovement(ctx, candidate)
	if err != nil {
		return domain.Movement{}, movementError(err)
	}
	return v, nil
}
func (s *movementService) List(ctx context.Context, id int64) ([]domain.Movement, error) {
	if id <= 0 {
		return nil, ErrInvalidMovement
	}
	investment, e := s.investments.Get(ctx, id)
	if e != nil {
		return nil, movementError(e)
	}
	if !supportsQuantityMovements(investment.Asset.Class) {
		return nil, ErrInvalidMovement
	}
	v, e := s.repository.ListMovements(ctx, id)
	if e != nil {
		return nil, movementError(e)
	}
	return v, nil
}
func (s *movementService) Position(ctx context.Context, id int64) (domain.Position, error) {
	if id <= 0 {
		return domain.Position{}, ErrInvalidMovement
	}
	investment, e := s.investments.Get(ctx, id)
	if e != nil {
		return domain.Position{}, movementError(e)
	}
	if !supportsQuantityMovements(investment.Asset.Class) {
		return domain.Position{}, ErrInvalidMovement
	}
	v, e := s.repository.Position(ctx, id)
	if e != nil {
		return domain.Position{}, movementError(e)
	}
	return v, nil
}
func supportsQuantityMovements(class domain.AssetClass) bool {
	switch class {
	case domain.AssetACAO, domain.AssetFII, domain.AssetETF, domain.AssetSTOCK, domain.AssetREIT, domain.AssetTESOURO:
		return true
	default:
		return false
	}
}

func movementError(err error) error {
	switch {
	case errors.Is(err, context.Canceled):
		return context.Canceled
	case errors.Is(err, context.DeadlineExceeded):
		return context.DeadlineExceeded
	case errors.Is(err, ErrNotFound):
		return ErrNotFound
	case errors.Is(err, ErrConflict):
		return ErrConflict
	case errors.Is(err, domain.ErrShortPosition), errors.Is(err, ErrShortPosition):
		return ErrShortPosition
	case errors.Is(err, domain.ErrInvalidMovement), errors.Is(err, ErrInvalidMovement):
		return ErrInvalidMovement
	default:
		return ErrStorage
	}
}
