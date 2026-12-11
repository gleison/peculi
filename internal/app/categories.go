package app

import (
	"context"
	"errors"

	"github.com/gleison/peculi/internal/domain"
)

var (
	ErrNotFound = errors.New("category not found")
	ErrConflict = errors.New("category conflict")
	ErrStorage  = errors.New("storage operation failed")
	ErrInvalid  = errors.New("invalid category")
)

// CategoryRepository stores the current category/goal configuration, not financial
// events. Code is immutable and unique (case-sensitive). Mutations update exactly
// one field atomically, preserving concurrent changes to other fields.
type CategoryRepository interface {
	Create(context.Context, domain.Category) (domain.Category, error)
	Get(context.Context, int64) (domain.Category, error)
	List(context.Context) ([]domain.Category, error) // Ascending ID, including archived.
	Rename(context.Context, int64, string) error
	Archive(context.Context, int64) error
	SetGoal(context.Context, int64, *domain.Goal) error
}

type CategoryService interface {
	List(context.Context) ([]domain.Category, error)
	Create(context.Context, string, string) (domain.Category, error)
	Rename(context.Context, int64, string) (domain.Category, error)
	Archive(context.Context, int64) (domain.Category, error)
	SetGoal(context.Context, int64, *domain.Goal) (domain.Category, error)
}

type categoryService struct{ repository CategoryRepository }

func NewCategoryService(repository CategoryRepository) CategoryService {
	return &categoryService{repository: repository}
}

func (s *categoryService) List(ctx context.Context) ([]domain.Category, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	categories, err := s.repository.List(ctx)
	if err != nil {
		return nil, serviceError(err)
	}
	return categories, nil
}

func (s *categoryService) Create(ctx context.Context, code, name string) (domain.Category, error) {
	if err := ctx.Err(); err != nil {
		return domain.Category{}, err
	}
	category := domain.Category{Code: code, Name: name}
	if err := category.Validate(); err != nil {
		return domain.Category{}, ErrInvalid
	}
	created, err := s.repository.Create(ctx, category)
	if err != nil {
		return domain.Category{}, serviceError(err)
	}
	return created, nil
}

func (s *categoryService) Rename(ctx context.Context, id int64, name string) (domain.Category, error) {
	if err := (domain.Category{Code: "valid", Name: name}).Validate(); err != nil {
		return domain.Category{}, ErrInvalid
	}
	return s.update(ctx, id, func() error { return s.repository.Rename(ctx, id, name) })
}

func (s *categoryService) Archive(ctx context.Context, id int64) (domain.Category, error) {
	return s.update(ctx, id, func() error { return s.repository.Archive(ctx, id) })
}

func (s *categoryService) SetGoal(ctx context.Context, id int64, goal *domain.Goal) (domain.Category, error) {
	if goal != nil && goal.Validate() != nil {
		return domain.Category{}, ErrInvalid
	}
	return s.update(ctx, id, func() error { return s.repository.SetGoal(ctx, id, goal) })
}

func (s *categoryService) update(ctx context.Context, id int64, mutate func() error) (domain.Category, error) {
	if err := ctx.Err(); err != nil {
		return domain.Category{}, err
	}
	category, err := s.repository.Get(ctx, id)
	if err != nil {
		return domain.Category{}, serviceError(err)
	}
	if err := mutate(); err != nil {
		return domain.Category{}, serviceError(err)
	}
	category, err = s.repository.Get(ctx, id)
	if err != nil {
		return domain.Category{}, serviceError(err)
	}
	return category, nil
}

func serviceError(err error) error {
	switch {
	case errors.Is(err, context.Canceled):
		return context.Canceled
	case errors.Is(err, context.DeadlineExceeded):
		return context.DeadlineExceeded
	case errors.Is(err, ErrNotFound):
		return ErrNotFound
	case errors.Is(err, ErrConflict):
		return ErrConflict
	default:
		return ErrStorage
	}
}
