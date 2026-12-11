package app

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/gleison/peculi/internal/domain"
)

type categoryRepoStub struct {
	category                                              domain.Category
	list                                                  []domain.Category
	listErr, createErr, getErr, updateErr                 error
	created, updated                                      domain.Category
	listContext, createContext, getContext, updateContext context.Context
	listCalls, createCalls, getCalls, updateCalls         int
}

func (r *categoryRepoStub) Create(ctx context.Context, c domain.Category) (domain.Category, error) {
	r.createCalls++
	r.createContext, r.created = ctx, c
	if r.createErr != nil {
		return domain.Category{}, r.createErr
	}
	c.ID = 4
	return c, nil
}
func (r *categoryRepoStub) Get(ctx context.Context, id int64) (domain.Category, error) {
	r.getCalls++
	r.getContext = ctx
	c := r.category
	c.ID = id
	return c, r.getErr
}
func (r *categoryRepoStub) List(ctx context.Context) ([]domain.Category, error) {
	r.listCalls++
	r.listContext = ctx
	return r.list, r.listErr
}
func (r *categoryRepoStub) Rename(ctx context.Context, id int64, name string) error {
	r.updateCalls++
	r.updateContext = ctx
	r.category.ID, r.category.Name = id, name
	return r.updateErr
}
func (r *categoryRepoStub) Archive(ctx context.Context, id int64) error {
	r.updateCalls++
	r.updateContext = ctx
	r.category.ID, r.category.Archived = id, true
	return r.updateErr
}
func (r *categoryRepoStub) SetGoal(ctx context.Context, id int64, goal *domain.Goal) error {
	r.updateCalls++
	r.updateContext = ctx
	r.category.ID, r.category.Goal = id, goal
	return r.updateErr
}

func TestCategoryServiceValidatesCandidatesAndPreservesUnchangedFields(t *testing.T) {
	date := domain.CivilDate("2030-02-03")
	original := domain.Category{ID: 7, Code: "stable", Name: "Old", Archived: true, Goal: &domain.Goal{Total: "10.25", Currency: domain.USD, TargetDate: &date}}
	repo := &categoryRepoStub{category: original, list: []domain.Category{original}}
	svc := NewCategoryService(repo)
	ctx := context.WithValue(context.Background(), struct{}{}, "request")

	listed, err := svc.List(ctx)
	if err != nil || len(listed) != 1 || listed[0].ID != 7 || repo.listContext != ctx {
		t.Fatalf("List = %#v, %v", listed, err)
	}
	created, err := svc.Create(ctx, " raw-code ", " raw name ")
	if err != nil || created.Code != " raw-code " || created.Name != " raw name " || repo.created.Code != created.Code || repo.createContext != ctx {
		t.Fatalf("Create = %#v, %v", created, err)
	}
	createdCandidate := repo.created
	if err := createdCandidate.Validate(); err != nil {
		t.Fatalf("candidate invalid: %v", err)
	}

	renamed, err := svc.Rename(ctx, 7, "  New name  ")
	if err != nil || renamed.ID != original.ID || renamed.Code != original.Code || renamed.Name != "  New name  " || renamed.Archived != original.Archived || renamed.Goal == nil || *renamed.Goal != *original.Goal {
		t.Fatalf("Rename = %#v, %v", renamed, err)
	}
	if repo.getContext != ctx || repo.updateContext != ctx || repo.updateCalls != 1 {
		t.Fatalf("rename field update/context mismatch: %#v", repo)
	}

	archived, err := svc.Archive(ctx, 7)
	if err != nil || archived.ID != original.ID || archived.Code != original.Code || archived.Name != "  New name  " || !archived.Archived || archived.Goal == nil || *archived.Goal != *original.Goal {
		t.Fatalf("Archive = %#v, %v", archived, err)
	}
	newGoal := &domain.Goal{Total: "999.99", Currency: domain.BRL}
	goalSet, err := svc.SetGoal(ctx, 7, newGoal)
	if err != nil || goalSet.ID != original.ID || goalSet.Code != original.Code || goalSet.Name != "  New name  " || !goalSet.Archived || goalSet.Goal == nil || *goalSet.Goal != *newGoal {
		t.Fatalf("SetGoal = %#v, %v", goalSet, err)
	}
	goalRemoved, err := svc.SetGoal(ctx, 7, nil)
	if err != nil || goalRemoved.Goal != nil || goalRemoved.Code != original.Code || goalRemoved.Name != "  New name  " || !goalRemoved.Archived {
		t.Fatalf("remove goal = %#v, %v", goalRemoved, err)
	}

	before := repo.updateCalls
	if _, err := svc.Rename(ctx, 7, "\x00bad"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("invalid rename: %v", err)
	}
	badGoal := &domain.Goal{Total: "0", Currency: domain.USD}
	if _, err := svc.SetGoal(ctx, 7, badGoal); !errors.Is(err, ErrInvalid) {
		t.Fatalf("invalid goal: %v", err)
	}
	if repo.updateCalls != before {
		t.Fatal("invalid candidate reached repository Update")
	}
	if _, err := svc.Create(ctx, " ", "Bad"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("invalid create: %v", err)
	}
	if repo.createCalls != 1 {
		t.Fatal("invalid create reached repository")
	}
}

func TestCategoryServiceMapsAllRepositoryFailures(t *testing.T) {
	secret := errors.New("private storage detail")
	for _, tc := range []struct {
		name                string
		repositoryErr, want error
	}{
		{"not found", ErrNotFound, ErrNotFound}, {"conflict", ErrConflict, ErrConflict},
		{"canceled", context.Canceled, context.Canceled}, {"deadline", context.DeadlineExceeded, context.DeadlineExceeded},
		{"generic", secret, ErrStorage}, {"domain category validation", domain.ErrInvalidCategory, ErrStorage}, {"domain goal validation", domain.ErrInvalidGoal, ErrStorage},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, operation := range []string{"List", "Create", "Get", "Update"} {
				t.Run(operation, func(t *testing.T) {
					repo := &categoryRepoStub{category: domain.Category{Code: "code", Name: "name"}}
					switch operation {
					case "List":
						repo.listErr = tc.repositoryErr
					case "Create":
						repo.createErr = tc.repositoryErr
					case "Get":
						repo.getErr = tc.repositoryErr
					case "Update":
						repo.updateErr = tc.repositoryErr
					}
					svc := NewCategoryService(repo)
					ctx := context.Background()
					var err error
					switch operation {
					case "List":
						_, err = svc.List(ctx)
					case "Create":
						_, err = svc.Create(ctx, "code", "name")
					case "Get":
						_, err = svc.Rename(ctx, 1, "renamed")
					case "Update":
						_, err = svc.Archive(ctx, 1)
					}
					if !errors.Is(err, tc.want) || err.Error() != tc.want.Error() {
						t.Fatalf("error = %v, want sanitized %v", err, tc.want)
					}
					if tc.want == ErrStorage && err == secret {
						t.Fatal("repository detail leaked")
					}
				})
			}
		})
	}
}

func TestCategoryServicePropagatesContextAndShortCircuitsCanceledOrExpired(t *testing.T) {
	type contextKey struct{}
	ctx := context.WithValue(context.Background(), contextKey{}, "same-context")
	repo := &categoryRepoStub{category: domain.Category{Code: "code", Name: "name"}}
	svc := NewCategoryService(repo)
	if _, err := svc.List(ctx); err != nil || repo.listContext != ctx {
		t.Fatalf("List context: %v", err)
	}
	if _, err := svc.Create(ctx, "code", "name"); err != nil || repo.createContext != ctx {
		t.Fatalf("Create context: %v", err)
	}
	if _, err := svc.Rename(ctx, 1, "new"); err != nil || repo.getContext != ctx || repo.updateContext != ctx {
		t.Fatalf("Update context: %v", err)
	}

	for _, tc := range []struct {
		name        string
		makeContext func() (context.Context, context.CancelFunc)
		want        error
	}{
		{"canceled", func() (context.Context, context.CancelFunc) {
			c, cancel := context.WithCancel(context.Background())
			cancel()
			return c, cancel
		}, context.Canceled},
		{"deadline", func() (context.Context, context.CancelFunc) {
			c, cancel := context.WithDeadline(context.Background(), time.Now())
			return c, cancel
		}, context.DeadlineExceeded},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := tc.makeContext()
			defer cancel()
			before := [4]int{repo.listCalls, repo.createCalls, repo.getCalls, repo.updateCalls}
			for _, call := range []func() error{
				func() error { _, err := svc.List(ctx); return err },
				func() error { _, err := svc.Create(ctx, "code", "name"); return err },
				func() error { _, err := svc.Rename(ctx, 1, "new"); return err },
				func() error { _, err := svc.Archive(ctx, 1); return err },
				func() error { _, err := svc.SetGoal(ctx, 1, nil); return err },
			} {
				if err := call(); !errors.Is(err, tc.want) {
					t.Fatalf("error = %v, want %v", err, tc.want)
				}
			}
			if repo.listCalls != before[0] || repo.createCalls != before[1] || repo.getCalls != before[2] || repo.updateCalls != before[3] {
				t.Fatal("canceled/deadline context reached repository")
			}
		})
	}
}
