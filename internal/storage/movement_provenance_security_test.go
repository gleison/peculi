package storage

import (
	"context"
	"errors"
	"testing"

	"github.com/gleison/peculi/internal/app"
	"github.com/gleison/peculi/internal/domain"
)

func TestNewMovementProvenanceAndMetadataBoundary(t *testing.T) {
	ctx := context.Background()
	s := openTestStore(t)
	c := newAssetCategory(t, s, "boundary")
	inv, err := s.Investments().Create(ctx, domain.Investment{Code: "boundary", CategoryID: c.ID, State: domain.InvestmentOpen, Method: domain.ValuationMANUAL, Asset: domain.Asset{Class: domain.AssetETF, Name: "ETF", Currency: domain.BRL}})
	if err != nil {
		t.Fatal(err)
	}
	repo := s.Movements()
	good := movementForStorage("boundary", inv.ID, domain.MovementPurchase, 1, "1", "10")
	for _, origin := range []domain.MovementOrigin{domain.OriginCSV, domain.OriginProvider, domain.OriginLegacy} {
		if _, err := repo.CreateMovementWithOrigin(ctx, good, origin); !errors.Is(err, app.ErrInvalidMovement) {
			t.Fatalf("origin %s: %v", origin, err)
		}
	}
	for _, bad := range []domain.Movement{func() domain.Movement { m := good; m.Source = "Authorization: Bearer secret"; return m }(), func() domain.Movement { m := good; m.ExternalID = "https://api.test/?key=secret"; return m }()} {
		if _, err := repo.CreateMovement(ctx, bad); !errors.Is(err, app.ErrInvalidMovement) {
			t.Fatalf("identity accepted: %v", err)
		}
	}
	assertCount(t, s.db, "movements", 0)
	fact, err := repo.CreateMovement(ctx, good)
	if err != nil {
		t.Fatal(err)
	}
	audit, err := repo.MovementAudit(ctx, fact.ID)
	if err != nil || audit.Origin != domain.OriginManual || audit.CreatedAt == nil {
		t.Fatalf("manual audit: %#v %v", audit, err)
	}
	for _, r := range []domain.MovementRevision{{MovementID: fact.ID, Action: "CANCELLATION", Reason: "OTHER", Origin: "MANUAL"}, {MovementID: fact.ID, Action: "CANCELLATION", Reason: "ENTRY_ERROR", Origin: "PROVIDER"}, {MovementID: fact.ID, Action: "CANCELLATION", Reason: "Bearer secret", Origin: "MANUAL"}} {
		if err := repo.ReviseMovement(ctx, r); !errors.Is(err, app.ErrInvalidMovement) {
			t.Fatalf("revision accepted: %v", err)
		}
	}
	assertCount(t, s.db, "movement_revisions", 0)

	// Force a storage failure after the replay and attempted insert.
	execSQL(t, s.db, `CREATE TRIGGER fail_revision AFTER INSERT ON movement_revisions BEGIN SELECT RAISE(ABORT,'forced failure'); END`)
	changed := fact
	changed.Quantity = "2"
	if err := repo.ReviseMovement(ctx, domain.MovementRevision{MovementID: fact.ID, Action: "CORRECTION", Reason: "ENTRY_ERROR", Origin: "MANUAL", Movement: changed}); err == nil {
		t.Fatal("forced insert failure accepted")
	}
	assertCount(t, s.db, "movement_revisions", 0)
	position, err := repo.Position(ctx, inv.ID)
	if err != nil || position.Quantity.String() != "1" || position.Cost.String() != "10" {
		t.Fatalf("position after failure: %#v %v", position, err)
	}
}
