package storage

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
	"testing"

	"github.com/gleison/peculi/internal/app"
	"github.com/gleison/peculi/internal/domain"
)

func TestRevisionDateAndOrderRollback(t *testing.T) {
	ctx := context.Background()
	s := openTestStore(t)
	c := newAssetCategory(t, s, "date-replay")
	inv, err := s.Investments().Create(ctx, domain.Investment{Code: "date-replay", CategoryID: c.ID, State: domain.InvestmentOpen, Method: domain.ValuationMANUAL, Asset: domain.Asset{Class: domain.AssetETF, Name: "ETF", Currency: domain.BRL}})
	if err != nil {
		t.Fatal(err)
	}
	repo := s.Movements()
	buy, err := repo.CreateMovement(ctx, movementForStorage("buy", inv.ID, domain.MovementPurchase, 1, "10", "100"))
	if err != nil {
		t.Fatal(err)
	}
	_, err = repo.CreateMovement(ctx, movementForStorage("sale", inv.ID, domain.MovementSale, 2, "8", "80"))
	if err != nil {
		t.Fatal(err)
	}
	candidate := buy
	candidate.EffectiveDate = "2025-01-02"
	r := domain.MovementRevision{MovementID: buy.ID, Action: "CORRECTION", Reason: "ENTRY_ERROR", Origin: "MANUAL", Movement: candidate}
	if err = repo.ReviseMovement(ctx, r); !errors.Is(err, app.ErrShortPosition) {
		t.Fatalf("late buy: %v", err)
	}
	candidate.EffectiveDate = buy.EffectiveDate
	candidate.Order = 3
	r.Movement = candidate
	if err = repo.ReviseMovement(ctx, r); !errors.Is(err, app.ErrShortPosition) {
		t.Fatalf("same-day order after sale: %v", err)
	}
	candidate.Order = 2
	r.Movement = candidate
	if err = repo.ReviseMovement(ctx, r); !errors.Is(err, app.ErrInvalidMovement) {
		t.Fatalf("duplicate order: %v", err)
	}
	audit, err := repo.MovementAudit(ctx, buy.ID)
	if err != nil || len(audit.Revisions) != 0 || audit.Original.Order != 1 {
		t.Fatalf("rollback %#v %v", audit, err)
	}
	position, err := repo.Position(ctx, inv.ID)
	if err != nil || position.Quantity.String() != "2" || position.Cost.String() != "20" {
		t.Fatalf("position %#v %v", position, err)
	}
}

func TestRevisionsAcrossHandlesAndReopen(t *testing.T) {
	ctx := context.Background()
	path := testPath(t, filepath.Join(tempDir(t), "audit.db"))
	a, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	b, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	c := newAssetCategory(t, a, "concurrent-audit")
	inv, err := a.Investments().Create(ctx, domain.Investment{Code: "audit", CategoryID: c.ID, State: domain.InvestmentOpen, Method: domain.ValuationMANUAL, Asset: domain.Asset{Class: domain.AssetETF, Name: "ETF", Currency: domain.BRL}})
	if err != nil {
		t.Fatal(err)
	}
	buy, err := a.Movements().CreateMovement(ctx, movementForStorage("buy", inv.ID, domain.MovementPurchase, 1, "10", "100"))
	if err != nil {
		t.Fatal(err)
	}
	results := make(chan error, 2)
	var wg sync.WaitGroup
	for i, store := range []*Store{a, b} {
		wg.Add(1)
		go func(i int, s *Store) {
			defer wg.Done()
			m := buy
			if i == 0 {
				m.Quantity = "11"
			} else {
				m.Quantity = "12"
			}
			results <- s.Movements().ReviseMovement(ctx, domain.MovementRevision{MovementID: buy.ID, Action: "CORRECTION", Reason: "ENTRY_ERROR", Origin: "MANUAL", Movement: m})
		}(i, store)
	}
	wg.Wait()
	close(results)
	success, conflict := 0, 0
	for err := range results {
		if err == nil {
			success++
		} else if errors.Is(err, app.ErrConflict) {
			conflict++
		} else {
			t.Fatal(err)
		}
	}
	if success != 1 || conflict != 1 {
		t.Fatalf("success=%d conflict=%d", success, conflict)
	}
	audit, err := b.Movements().MovementAudit(ctx, buy.ID)
	if err != nil || len(audit.Revisions) != 1 {
		t.Fatalf("audit %#v %v", audit, err)
	}
	m := audit.Revisions[0].Movement
	m.EffectiveDate = "2025-01-02"
	err = b.Movements().ReviseMovement(ctx, domain.MovementRevision{MovementID: buy.ID, PreviousRevisionID: audit.Revisions[0].ID, Action: "CORRECTION", Reason: "ENTRY_ERROR", Origin: "MANUAL", Movement: m})
	if err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	audit, err = reopened.Movements().MovementAudit(ctx, buy.ID)
	if err != nil || len(audit.Revisions) != 2 || audit.Revisions[1].PreviousRevisionID != audit.Revisions[0].ID || audit.Original.EffectiveDate != "2025-01-01" {
		t.Fatalf("reopened %#v %v", audit, err)
	}
	pos, err := reopened.Movements().Position(ctx, inv.ID)
	if err != nil || pos.Quantity.String() != string(m.Quantity) {
		t.Fatalf("projection %#v %v", pos, err)
	}
}
