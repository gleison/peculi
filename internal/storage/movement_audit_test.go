package storage

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"testing/fstest"

	"github.com/gleison/peculi/internal/app"
	"github.com/gleison/peculi/internal/domain"
)

func TestAuditEffectiveOrderAndImportIdentity(t *testing.T) {
	ctx := context.Background()
	s := openTestStore(t)
	c := newAssetCategory(t, s, "audit")
	inv, err := s.Investments().Create(ctx, domain.Investment{Code: "audit", CategoryID: c.ID, State: domain.InvestmentOpen, Method: domain.ValuationMANUAL, Asset: domain.Asset{Class: domain.AssetETF, Name: "ETF", Currency: domain.BRL}})
	if err != nil {
		t.Fatal(err)
	}
	repo := s.Movements()
	input := movementForStorage("csv-1", inv.ID, domain.MovementPurchase, 1, "10", "100")
	buy, err := repo.CreateMovementWithOrigin(ctx, input, domain.OriginManual)
	if err != nil {
		t.Fatal(err)
	}
	audit, err := repo.MovementAudit(ctx, buy.ID)
	if err != nil || audit.Original != buy || audit.Origin != domain.OriginManual || audit.CreatedAt == nil || len(audit.Revisions) != 0 {
		t.Fatalf("audit: %#v %v", audit, err)
	}
	if _, err = repo.CreateMovementWithOrigin(ctx, input, domain.OriginManual); err != nil {
		t.Fatal(err)
	}
	if _, err = repo.CreateMovementWithOrigin(ctx, input, domain.OriginProvider); !errors.Is(err, app.ErrInvalidMovement) {
		t.Fatalf("origin mismatch: %v", err)
	}
	revised := buy
	revised.Order = 2
	if err = repo.ReviseMovement(ctx, domain.MovementRevision{MovementID: buy.ID, Action: "CORRECTION", Reason: "ENTRY_ERROR", Origin: "MANUAL", Movement: revised}); err != nil {
		t.Fatal(err)
	}
	if _, err = repo.CreateMovementWithOrigin(ctx, input, domain.OriginManual); !errors.Is(err, app.ErrConflict) {
		t.Fatalf("reimport revised fact: %v", err)
	}
	replacement, err := repo.CreateMovement(ctx, movementForStorage("replacement", inv.ID, domain.MovementPurchase, 1, "3", "30"))
	if err != nil {
		t.Fatalf("reuse corrected order: %v", err)
	}
	if err = repo.ReviseMovement(ctx, domain.MovementRevision{MovementID: replacement.ID, Action: "CANCELLATION", Reason: "DUPLICATE", Origin: "MANUAL"}); err != nil {
		t.Fatal(err)
	}
	entries, err := repo.ListMovementAudit(ctx, inv.ID)
	if err != nil || len(entries) != 2 || entries[0].ID != buy.ID || entries[0].Canceled || entries[1].ID != replacement.ID || !entries[1].Canceled {
		t.Fatalf("audit listing: %#v %v", entries, err)
	}
	_, err = repo.CreateMovement(ctx, movementForStorage("replacement-2", inv.ID, domain.MovementPurchase, 1, "4", "40"))
	if err != nil {
		t.Fatalf("reuse cancelled order: %v", err)
	}
	audit, err = repo.MovementAudit(ctx, buy.ID)
	if err != nil || audit.Original.Order != 1 || len(audit.Revisions) != 1 || audit.Revisions[0].Movement.Order != 2 {
		t.Fatalf("audit revised: %#v %v", audit, err)
	}
	pos, err := repo.Position(ctx, inv.ID)
	if err != nil || pos.Quantity.String() != "14" || pos.Cost.String() != "140" {
		t.Fatalf("position: %#v %v", pos, err)
	}
}

func TestMigrationPreservesLegacyFactsAndRevisions(t *testing.T) {
	ctx := context.Background()
	db := rawTestDB(t)
	old := fstest.MapFS{}
	for i, name := range []string{"categories", "goals", "assets_investments", "movements", "movement_revisions"} {
		path := fmt.Sprintf("migrations/%03d_%s.sql", i+1, name)
		data, err := migrations.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		old[path] = &fstest.MapFile{Data: data}
	}
	if err := migrate(ctx, db, old); err != nil {
		t.Fatal(err)
	}
	s := &Store{db: db}
	c := newAssetCategory(t, s, "old")
	inv, err := s.Investments().Create(ctx, domain.Investment{Code: "old", CategoryID: c.ID, State: domain.InvestmentOpen, Method: domain.ValuationMANUAL, Asset: domain.Asset{Class: domain.AssetETF, Name: "ETF", Currency: domain.BRL}})
	if err != nil {
		t.Fatal(err)
	}
	execSQL(t, db, `INSERT INTO movements(id,investment_id,source,external_id,movement_type,effective_date,movement_order,quantity,gross,currency,notes) VALUES(9,?,'old','old','COMPRA','2025-01-01',1,'10','100','BRL','')`, inv.ID)
	execSQL(t, db, `INSERT INTO movement_revisions(id,movement_id,action,reason,origin,movement_type,effective_date,movement_order,quantity,gross,currency) VALUES(11,9,'CORRECTION','OTHER','PROVIDER','COMPRA','2025-01-01',2,'20','200','BRL')`)
	if err := migrate(ctx, db, migrations); err != nil {
		t.Fatal(err)
	}
	audit, err := s.Movements().MovementAudit(ctx, 9)
	if err != nil || audit.Origin != domain.OriginLegacy || audit.CreatedAt != nil || audit.Original.Quantity != "10" || len(audit.Revisions) != 1 || audit.Revisions[0].ID != 11 || audit.Revisions[0].Reason != "OTHER" || audit.Revisions[0].Origin != "PROVIDER" {
		t.Fatalf("legacy: %#v %v", audit, err)
	}
	retry := audit.Original
	retry.ID = 0
	if _, err := s.Movements().CreateMovement(ctx, retry); !errors.Is(err, app.ErrConflict) {
		t.Fatalf("legacy identity retry: %v", err)
	}
	p, err := s.Movements().Position(ctx, inv.ID)
	if err != nil || p.Quantity.String() != "20" {
		t.Fatalf("legacy projection: %#v %v", p, err)
	}
	var problems int
	rows, err := db.QueryContext(ctx, "PRAGMA foreign_key_check")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		problems++
	}
	if problems != 0 {
		t.Fatalf("foreign key violations: %d", problems)
	}
}
