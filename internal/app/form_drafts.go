package app

import (
	"context"
	"errors"
)

var ErrDraftsUnsupported = errors.New("form drafts unavailable")

// FormDraft is a proposal, not a confirmed financial fact. Payload excludes credentials.
type FormDraft struct {
	Kind, Identity, Payload, RecordedAt string
	Version                             int64
}

type draftConfirmationKey struct{}

// WithDraftConfirmation binds a financial operation to the exact saved proposal.
func WithDraftConfirmation(ctx context.Context, draft FormDraft) context.Context {
	return context.WithValue(ctx, draftConfirmationKey{}, draft)
}

func DraftConfirmation(ctx context.Context) (FormDraft, bool) {
	d, ok := ctx.Value(draftConfirmationKey{}).(FormDraft)
	return d, ok
}

type FormDrafts interface {
	SaveFormDraft(context.Context, FormDraft) error
	LatestFormDraft(context.Context, string, string) (FormDraft, error)
	ListFormDrafts(context.Context, string) ([]FormDraft, error)
}

func (s *investmentService) SaveFormDraft(ctx context.Context, d FormDraft) error {
	repo, ok := s.repository.(FormDrafts)
	if !ok {
		return ErrDraftsUnsupported
	}
	return repo.SaveFormDraft(ctx, d)
}
func (s *investmentService) LatestFormDraft(ctx context.Context, kind, identity string) (FormDraft, error) {
	repo, ok := s.repository.(FormDrafts)
	if !ok {
		return FormDraft{}, ErrDraftsUnsupported
	}
	return repo.LatestFormDraft(ctx, kind, identity)
}
func (s *investmentService) ListFormDrafts(ctx context.Context, kind string) ([]FormDraft, error) {
	repo, ok := s.repository.(FormDrafts)
	if !ok {
		return nil, ErrDraftsUnsupported
	}
	return repo.ListFormDrafts(ctx, kind)
}
