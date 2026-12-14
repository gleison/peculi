package app

import (
	"context"
	"github.com/gleison/peculi/internal/domain"
)

// ManualCDBRevision is an immutable, complete snapshot of known terms.
type ManualCDBRevision struct {
	Version                    int64
	Terms                      domain.Contract
	Reason, Origin, RecordedAt string
}

type ManualCDBRevisionService interface {
	ReviseManualCDB(context.Context, int64, ManualCDBRevision) error
	ManualCDBRevisionHistory(context.Context, int64) ([]ManualCDBRevision, error)
}

func (s *investmentService) ReviseManualCDB(ctx context.Context, id int64, revision ManualCDBRevision) error {
	repo, ok := s.repository.(ManualCDBRevisionService)
	if !ok {
		return ErrStorage
	}
	err := repo.ReviseManualCDB(ctx, id, revision)
	if err != nil {
		return investmentError(err)
	}
	return nil
}
func (s *investmentService) ManualCDBRevisionHistory(ctx context.Context, id int64) ([]ManualCDBRevision, error) {
	repo, ok := s.repository.(ManualCDBRevisionService)
	if !ok {
		return nil, nil
	}
	history, err := repo.ManualCDBRevisionHistory(ctx, id)
	if err != nil {
		return nil, investmentError(err)
	}
	return history, nil
}
