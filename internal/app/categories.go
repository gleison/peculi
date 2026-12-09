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
)

// CategoryRepository stores the current category/goal configuration, not financial
// events. Code is immutable and unique (case-sensitive). Update replaces name,
// archived and goal; nil removes the goal. There is no category deletion operation.
type CategoryRepository interface {
	Create(context.Context, domain.Category) (domain.Category, error)
	Get(context.Context, int64) (domain.Category, error)
	List(context.Context) ([]domain.Category, error) // Ascending ID, including archived.
	Update(context.Context, domain.Category) error
}
