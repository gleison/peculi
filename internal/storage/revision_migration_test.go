package storage

import (
	"context"
	"testing"

	"github.com/gleison/peculi/internal/domain"
)

func TestRevisionMigrationRejectsCorruptExistingChain(t *testing.T) {
	ctx := context.Background()
	s := openTestStore(t)
	category := newAssetCategory(t, s, "migration-chain")
	investment, err := s.Investments().Create(ctx, domain.Investment{Code: "migration-chain", CategoryID: category.ID, State: domain.InvestmentOpen, Method: domain.ValuationMANUAL, Asset: domain.Asset{Class: domain.AssetETF, Name: "ETF", Currency: domain.BRL}})
	if err != nil {
		t.Fatal(err)
	}
	m, err := s.Movements().CreateMovement(ctx, movementForStorage("migration", investment.ID, domain.MovementPurchase, 1, "10", "100"))
	if err != nil {
		t.Fatal(err)
	}
	execSQL(t, s.db, "DROP TRIGGER movement_revisions_monotonic_id")
	execSQL(t, s.db, "DROP TRIGGER movement_revisions_chain_guard")
	execSQL(t, s.db, "DELETE FROM schema_migrations WHERE version>=8")
	query := `INSERT INTO movement_revisions(movement_id,action,reason,origin,movement_type,effective_date,movement_order,quantity,gross,currency) VALUES(?,'CORRECTION','ENTRY_ERROR','MANUAL','COMPRA','2025-01-01',1,'10','100','BRL')`
	execSQL(t, s.db, query, m.ID)
	if err := migrate(ctx, s.db, firstNineMigrations(t)); err != nil {
		t.Fatalf("valid history rejected: %v", err)
	}
	execSQL(t, s.db, "DROP TRIGGER movement_revisions_monotonic_id")
	execSQL(t, s.db, "DELETE FROM schema_migrations WHERE version>=8")
	execSQL(t, s.db, query, m.ID)
	if err := migrate(ctx, s.db, migrations); err == nil {
		t.Fatal("migration accepted a forked history")
	}
	assertCount(t, s.db, "movement_revisions", 2)
	var count int
	if err := s.db.QueryRowContext(ctx, "SELECT count(*) FROM schema_migrations WHERE version=8").Scan(&count); err != nil || count != 0 {
		t.Fatalf("migration not rolled back: %d %v", count, err)
	}
}
