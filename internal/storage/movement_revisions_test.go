package storage

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/gleison/peculi/internal/app"
	"github.com/gleison/peculi/internal/domain"
)

func TestMovementRevisionReplayAndRollback(t *testing.T) {
	ctx := context.Background()
	s := openTestStore(t)
	category := newAssetCategory(t, s, "revision")
	investment, err := s.Investments().Create(ctx, domain.Investment{Code: "revision", CategoryID: category.ID, State: domain.InvestmentOpen, Method: domain.ValuationMANUAL, Asset: domain.Asset{Class: domain.AssetETF, Name: "ETF", Currency: domain.BRL}})
	if err != nil {
		t.Fatal(err)
	}
	repo := s.Movements()
	buy, err := repo.CreateMovement(ctx, movementForStorage("buy", investment.ID, domain.MovementPurchase, 1, "10", "100"))
	if err != nil {
		t.Fatal(err)
	}
	_, err = repo.CreateMovement(ctx, movementForStorage("sale", investment.ID, domain.MovementSale, 2, "8", "80"))
	if err != nil {
		t.Fatal(err)
	}
	correction := buy
	correction.Quantity = "5"
	correction.Gross = "50"
	revision := domain.MovementRevision{MovementID: buy.ID, Action: "CORRECTION", Reason: "ENTRY_ERROR", Origin: "MANUAL", Movement: correction}
	secret := revision
	secret.Origin = "provider-token-must-not-be-persisted"
	if err := repo.ReviseMovement(ctx, secret); !errors.Is(err, app.ErrInvalidMovement) {
		t.Fatalf("secret metadata accepted: %v", err)
	}
	if err = repo.ReviseMovement(ctx, revision); !errors.Is(err, app.ErrShortPosition) {
		t.Fatalf("correction rollback: %v", err)
	}
	if err = repo.ReviseMovement(ctx, domain.MovementRevision{MovementID: buy.ID, Action: "CANCELLATION", Reason: "DUPLICATE", Origin: "MANUAL"}); !errors.Is(err, app.ErrShortPosition) {
		t.Fatalf("cancellation rollback: %v", err)
	}
	history, err := repo.MovementHistory(ctx, buy.ID)
	if err != nil || len(history) != 0 {
		t.Fatalf("history after rollback: %v %v", history, err)
	}
	correction.Quantity = "20"
	correction.Gross = "400"
	revision.Movement = correction
	if err = repo.ReviseMovement(ctx, revision); err != nil {
		t.Fatal(err)
	}
	position, err := repo.Position(ctx, investment.ID)
	if err != nil || position.Quantity.String() != "12" || position.Cost.String() != "240" {
		t.Fatalf("replay: %#v %v", position, err)
	}
	original, err := loadMovement(ctx, s.db, buy.ID)
	if err != nil || original.Quantity != "10" {
		t.Fatalf("original: %#v %v", original, err)
	}
	history, err = repo.MovementHistory(ctx, buy.ID)
	if err != nil || len(history) != 1 || history[0].Movement.Quantity != "20" {
		t.Fatalf("history: %#v %v", history, err)
	}
	if err = repo.ReviseMovement(ctx, revision); !errors.Is(err, app.ErrConflict) {
		t.Fatalf("stale revision: %v", err)
	}
	// Cancellation of the sale remains valid and replays the corrected purchase.
	items, err := repo.ListMovements(ctx, investment.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err = repo.ReviseMovement(ctx, domain.MovementRevision{MovementID: items[1].ID, Action: "CANCELLATION", Reason: "DUPLICATE", Origin: "MANUAL"}); err != nil {
		t.Fatal(err)
	}
	position, err = repo.Position(ctx, investment.ID)
	if err != nil || position.Quantity.String() != "20" || position.Cost.String() != "400" {
		t.Fatalf("cancellation replay: %#v %v", position, err)
	}
}

func TestMovementConcurrentRevisionsOnlyOneWins(t *testing.T) {
	ctx := context.Background()
	s := openTestStore(t)
	category := newAssetCategory(t, s, "revision-race")
	investment, err := s.Investments().Create(ctx, domain.Investment{Code: "revision-race", CategoryID: category.ID, State: domain.InvestmentOpen, Method: domain.ValuationMANUAL, Asset: domain.Asset{Class: domain.AssetETF, Name: "ETF", Currency: domain.BRL}})
	if err != nil {
		t.Fatal(err)
	}
	repo := s.Movements()
	buy, err := repo.CreateMovement(ctx, movementForStorage("buy", investment.ID, domain.MovementPurchase, 1, "10", "100"))
	if err != nil {
		t.Fatal(err)
	}
	results := make(chan error, 2)
	var wg sync.WaitGroup
	for _, qty := range []domain.Quantity{"11", "12"} {
		wg.Add(1)
		go func(q domain.Quantity) {
			defer wg.Done()
			candidate := buy
			candidate.Quantity = q
			results <- repo.ReviseMovement(ctx, domain.MovementRevision{MovementID: buy.ID, Action: "CORRECTION", Reason: "ENTRY_ERROR", Origin: "MANUAL", Movement: candidate})
		}(qty)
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
		t.Fatalf("success %d conflict %d", success, conflict)
	}
}
