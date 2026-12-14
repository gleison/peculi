package storage

import (
	"context"
	"testing"

	"github.com/gleison/peculi/internal/domain"
)

func TestRevisionChainDatabaseGuard(t *testing.T) {
	ctx := context.Background()
	s := openTestStore(t)
	category := newAssetCategory(t, s, "chain-guard")
	investment, err := s.Investments().Create(ctx, domain.Investment{Code: "chain-guard", CategoryID: category.ID, State: domain.InvestmentOpen, Method: domain.ValuationMANUAL, Asset: domain.Asset{Class: domain.AssetETF, Name: "ETF", Currency: domain.BRL}})
	if err != nil {
		t.Fatal(err)
	}
	repo := s.Movements()
	first, err := repo.CreateMovement(ctx, movementForStorage("first", investment.ID, domain.MovementPurchase, 1, "10", "100"))
	if err != nil {
		t.Fatal(err)
	}
	second, err := repo.CreateMovement(ctx, movementForStorage("second", investment.ID, domain.MovementPurchase, 2, "10", "100"))
	if err != nil {
		t.Fatal(err)
	}
	revised := first
	revised.Quantity = "11"
	if err := repo.ReviseMovement(ctx, domain.MovementRevision{MovementID: first.ID, Action: "CORRECTION", Reason: "ENTRY_ERROR", Origin: "MANUAL", Movement: revised}); err != nil {
		t.Fatal(err)
	}
	history, err := repo.MovementHistory(ctx, first.ID)
	if err != nil || len(history) != 1 {
		t.Fatalf("history: %v %v", history, err)
	}
	insert := `INSERT INTO movement_revisions(movement_id,previous_revision_id,action,reason,origin,movement_type,effective_date,movement_order,quantity,gross,currency) VALUES(?,?,?,'ENTRY_ERROR','MANUAL','COMPRA','2025-01-01',1,'10','100','BRL')`
	for _, tc := range []struct {
		name     string
		movement int64
		previous any
	}{
		{"fork", first.ID, nil},
		{"other movement", second.ID, history[0].ID},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := s.db.ExecContext(ctx, insert, tc.movement, tc.previous, "CORRECTION"); err == nil {
				t.Fatal("invalid chain accepted")
			}
		})
	}
	if _, err := s.db.ExecContext(ctx, `INSERT INTO movement_revisions(id,movement_id,previous_revision_id,action,reason,origin,movement_type,effective_date,movement_order,quantity,gross,currency) VALUES(?,?,?,'CORRECTION','ENTRY_ERROR','MANUAL','COMPRA','2025-01-01',1,'10','100','BRL')`, -2, first.ID, history[0].ID); err == nil {
		t.Fatal("non-monotonic explicit id accepted")
	}
	if err := repo.ReviseMovement(ctx, domain.MovementRevision{MovementID: first.ID, PreviousRevisionID: history[0].ID, Action: "CANCELLATION", Reason: "DUPLICATE", Origin: "MANUAL"}); err != nil {
		t.Fatal(err)
	}
	history, err = repo.MovementHistory(ctx, first.ID)
	if err != nil || len(history) != 2 {
		t.Fatalf("history after cancellation: %v %v", history, err)
	}
	if _, err := s.db.ExecContext(ctx, insert, first.ID, history[1].ID, "CORRECTION"); err == nil {
		t.Fatal("revision after cancellation accepted")
	}
	history, err = repo.MovementHistory(ctx, first.ID)
	if err != nil || len(history) != 2 {
		t.Fatalf("history changed: %v %v", history, err)
	}
}
