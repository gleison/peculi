package app

import (
	"context"
	"errors"
	"testing"

	"github.com/gleison/peculi/internal/domain"
)

type listRepository struct {
	CategoryRepository
	categories []domain.Category
	err        error
	seen       context.Context
}

func (r *listRepository) List(ctx context.Context) ([]domain.Category, error) {
	r.seen = ctx
	return r.categories, r.err
}
func goalCategory(value domain.Money, currency domain.Currency) domain.Category {
	return domain.Category{Code: "code", Name: "Name", Goal: &domain.Goal{Total: value, Currency: currency}}
}
func TestGoalTotals(t *testing.T) {
	repo := &listRepository{categories: []domain.Category{
		{Code: "absent", Name: "Absent"}, goalCategory("0.1", domain.BRL), goalCategory("0.2", domain.BRL), goalCategory("999999999999999.99", domain.USD), goalCategory("999999999999999.99", domain.USD),
	}}
	repo.categories[2].Archived = true
	ctx := context.WithValue(context.Background(), struct{}{}, "test")
	totals, err := GoalTotals(ctx, repo)
	if err != nil || repo.seen != ctx || len(totals) != 2 {
		t.Fatal("totals/context", err)
	}
	if totals[domain.BRL].String() != "0.3" || totals[domain.USD].String() != "1999999999999999.98" {
		t.Fatal(totals)
	}
	repo.categories = []domain.Category{{Code: "none", Name: "None"}}
	totals, err = GoalTotals(ctx, repo)
	if err != nil || len(totals) != 0 {
		t.Fatal("absence fabricated")
	}
	repo.categories = nil
	totals, err = GoalTotals(ctx, repo)
	if err != nil || totals == nil || len(totals) != 0 {
		t.Fatal("empty repository")
	}
}
func TestGoalTotalsNoPartialResults(t *testing.T) {
	failure := errors.New("repository failure")
	for _, test := range []struct {
		category domain.Category
		err      error
	}{
		{domain.Category{}, nil},
		{goalCategory("1e2", domain.BRL), nil},
		{goalCategory("0", domain.BRL), nil},
		{goalCategory("1", "EUR"), nil},
		{goalCategory("1", domain.USD), failure},
	} {
		repo := &listRepository{categories: []domain.Category{goalCategory("1", domain.BRL), test.category}, err: test.err}
		totals, err := GoalTotals(context.Background(), repo)
		if err == nil || totals != nil {
			t.Fatal("partial or successful invalid totals")
		}
		if test.err != nil && err != test.err {
			t.Fatal("repository error changed")
		}
	}
}
