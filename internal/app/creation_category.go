package app

import "context"

// CreationCategoryEntry is a declaration about an otherwise unknown original category.
type CreationCategoryEntry struct {
	Version, CategoryID  int64
	Evidence, RecordedAt string
}

type CreationCategoryHistory struct {
	Unknown            bool
	OriginalCategoryID int64
	Entries            []CreationCategoryEntry
}

type CreationCategoryRepository interface {
	CreationCategoryHistory(context.Context, int64) (CreationCategoryHistory, error)
	ReconcileCreationCategory(context.Context, int64, int64, string) error
	ReviseCreationCategory(context.Context, int64, int64, int64, string) error
}

type CreationCategoryService interface {
	CreationCategoryHistory(context.Context, int64) (CreationCategoryHistory, error)
	DeclareCreationCategory(context.Context, int64, int64, int64, string) error
}

func (s *investmentService) CreationCategoryHistory(ctx context.Context, id int64) (CreationCategoryHistory, error) {
	repo, ok := s.repository.(CreationCategoryRepository)
	if !ok {
		return CreationCategoryHistory{}, ErrStorage
	}
	h, err := repo.CreationCategoryHistory(ctx, id)
	if err != nil {
		return CreationCategoryHistory{}, investmentError(err)
	}
	return h, nil
}

// observed is zero for an initial declaration and otherwise the version to append.
func (s *investmentService) DeclareCreationCategory(ctx context.Context, id, version, categoryID int64, evidence string) error {
	repo, ok := s.repository.(CreationCategoryRepository)
	if !ok {
		return ErrStorage
	}
	var err error
	if version == 0 {
		err = repo.ReconcileCreationCategory(ctx, id, categoryID, evidence)
	} else {
		err = repo.ReviseCreationCategory(ctx, id, version, categoryID, evidence)
	}
	if err != nil {
		return investmentError(err)
	}
	return nil
}
