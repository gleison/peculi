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
	CreateMovementWithOrigin(context.Context, domain.Movement, domain.MovementOrigin) (domain.Movement, error)
	MovementAudit(context.Context, int64) (domain.MovementAudit, error)
	ListMovementAudit(context.Context, int64) ([]domain.MovementAuditEntry, error)
	ListMovements(context.Context, int64) ([]domain.Movement, error)
	Position(context.Context, int64) (domain.Position, error)
	ReviseMovement(context.Context, domain.MovementRevision) error
	MovementHistory(context.Context, int64) ([]domain.MovementRevision, error)
}

type MovementService interface {
	Create(context.Context, domain.Movement) (domain.Movement, error)
	CreateWithOrigin(context.Context, domain.Movement, domain.MovementOrigin) (domain.Movement, error)
	Audit(context.Context, int64) (domain.MovementAudit, error)
	ListAudit(context.Context, int64) ([]domain.MovementAuditEntry, error)
	List(context.Context, int64) ([]domain.Movement, error)
	Position(context.Context, int64) (domain.Position, error)
	Revise(context.Context, domain.MovementRevision) error
	History(context.Context, int64) ([]domain.MovementRevision, error)
}

type movementService struct {
	repository  MovementRepository
	investments InvestmentRepository
}

func NewMovementService(repository MovementRepository, investments InvestmentRepository) MovementService {
	return &movementService{repository: repository, investments: investments}
}
func (s *movementService) Create(ctx context.Context, candidate domain.Movement) (domain.Movement, error) {
	return s.CreateWithOrigin(ctx, candidate, domain.OriginManual)
}
func (s *movementService) CreateWithOrigin(ctx context.Context, candidate domain.Movement, origin domain.MovementOrigin) (domain.Movement, error) {
	if !origin.ValidCreation() {
		return domain.Movement{}, ErrInvalidMovement
	}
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
	v, err := s.repository.CreateMovementWithOrigin(ctx, candidate, origin)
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

func (s *movementService) Revise(ctx context.Context, revision domain.MovementRevision) error {
	if !revision.ValidMetadata() || revision.ID != 0 || revision.CreatedAt != "" {
		return ErrInvalidMovement
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := s.repository.ReviseMovement(ctx, revision); err != nil {
		return movementError(err)
	}
	return nil
}

func (s *movementService) History(ctx context.Context, id int64) ([]domain.MovementRevision, error) {
	if id <= 0 {
		return nil, ErrInvalidMovement
	}
	history, err := s.repository.MovementHistory(ctx, id)
	if err != nil {
		return nil, movementError(err)
	}
	return history, nil
}

func (s *movementService) ListAudit(ctx context.Context, id int64) ([]domain.MovementAuditEntry, error) {
	if id <= 0 {
		return nil, ErrInvalidMovement
	}
	items, err := s.repository.ListMovementAudit(ctx, id)
	if err != nil {
		return nil, movementError(err)
	}
	return items, nil
}

func (s *movementService) Audit(ctx context.Context, id int64) (domain.MovementAudit, error) {
	if id <= 0 {
		return domain.MovementAudit{}, ErrInvalidMovement
	}
	audit, err := s.repository.MovementAudit(ctx, id)
	if err != nil {
		return domain.MovementAudit{}, movementError(err)
	}
	return audit, nil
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
