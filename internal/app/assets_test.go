package app

import (
	"context"
	"errors"
	"testing"

	"github.com/gleison/peculi/internal/domain"
)

type investmentRepoStub struct {
	created                    domain.Investment
	list                       []domain.Investment
	got                        domain.Investment
	createErr, errorErr        error
	changedID, changedCategory int64
}

func (r *investmentRepoStub) Create(_ context.Context, i domain.Investment) (domain.Investment, error) {
	if r.createErr != nil {
		return domain.Investment{}, r.createErr
	}
	i.ID = 9
	r.created = i
	return i, nil
}
func (r *investmentRepoStub) List(context.Context) ([]domain.Investment, error) {
	return r.list, r.errorErr
}
func (r *investmentRepoStub) Get(_ context.Context, id int64) (domain.Investment, error) {
	if r.errorErr != nil {
		return domain.Investment{}, r.errorErr
	}
	v := r.got
	v.ID = id
	return v, nil
}
func (r *investmentRepoStub) ChangeCategory(_ context.Context, id, c int64) error {
	r.changedID, r.changedCategory = id, c
	return r.errorErr
}

func validServiceInvestment() domain.Investment {
	return domain.Investment{Code: "ETF-1", CategoryID: 1, Method: domain.ValuationMANUAL, Asset: domain.Asset{Class: domain.AssetETF, Name: "manual ETF", Currency: domain.USD}}
}
func TestInvestmentServiceValidatesAndPreservesRepositoryContract(t *testing.T) {
	repo := &investmentRepoStub{got: validServiceInvestment()}
	service := NewInvestmentService(repo)
	ctx := context.Background()
	candidate := validServiceInvestment()
	candidate.Asset.Class = " etf "
	candidate.Asset.Currency = " usd "
	created, err := service.Create(ctx, candidate)
	if err != nil || created.ID != 9 || repo.created.Code != "ETF-1" || repo.created.Asset.Class != domain.AssetETF || repo.created.Asset.Currency != domain.USD {
		t.Fatalf("create %#v %v", created, err)
	}
	bad := validServiceInvestment()
	bad.Method = domain.ValuationESTIMATIVA
	if _, err = service.Create(ctx, bad); !errors.Is(err, ErrInvalidInvestment) {
		t.Fatalf("invalid method: %v", err)
	}
	if repo.created.Method != domain.ValuationMANUAL {
		t.Fatal("invalid request reached repository")
	}
	got, err := service.ChangeCategory(ctx, 3, 4)
	if err != nil || got.ID != 3 || repo.changedID != 3 || repo.changedCategory != 4 {
		t.Fatalf("category change %#v %v", got, err)
	}
}

func TestInvestmentServiceMapsErrorsAndCancellation(t *testing.T) {
	for _, tc := range []struct{ source, want error }{{ErrNotFound, ErrNotFound}, {ErrConflict, ErrConflict}, {ErrArchivedCategory, ErrArchivedCategory}, {context.Canceled, context.Canceled}, {errors.New("private"), ErrStorage}} {
		repo := &investmentRepoStub{createErr: tc.source}
		_, err := NewInvestmentService(repo).Create(context.Background(), validServiceInvestment())
		if !errors.Is(err, tc.want) || err.Error() != tc.want.Error() {
			t.Fatalf("%v mapped to %v want %v", tc.source, err, tc.want)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	repo := &investmentRepoStub{}
	_, err := NewInvestmentService(repo).Create(ctx, validServiceInvestment())
	if !errors.Is(err, context.Canceled) || repo.created.ID != 0 {
		t.Fatalf("canceled context reached repository: %v", err)
	}
}
