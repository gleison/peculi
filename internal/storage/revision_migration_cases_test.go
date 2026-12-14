package storage

import (
	"context"
	"testing"

	"github.com/gleison/peculi/internal/domain"
)

func TestMigration008RejectsInvalidHistoriesAtomically(t *testing.T) {
	cases := []struct {
		name string
		rows [][4]any
	}{
		{"fork", [][4]any{{10, 1, nil, "CORRECTION"}, {11, 1, nil, "CORRECTION"}}},
		{"missing predecessor", [][4]any{{10, 1, 999, "CORRECTION"}}},
		{"other movement predecessor", [][4]any{{10, 1, nil, "CORRECTION"}, {11, 2, 10, "CORRECTION"}}},
		{"incorrect predecessor", [][4]any{{10, 1, nil, "CORRECTION"}, {11, 1, 10, "CORRECTION"}, {12, 1, 10, "CORRECTION"}}},
		{"after cancellation", [][4]any{{10, 1, nil, "CANCELLATION"}, {11, 1, 10, "CORRECTION"}}},
		{"ids reversed", [][4]any{{20, 1, nil, "CORRECTION"}, {10, 1, 20, "CORRECTION"}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			s := openTestStore(t)
			c := newAssetCategory(t, s, "chain-case")
			inv, err := s.Investments().Create(ctx, domain.Investment{Code: "chain-case", CategoryID: c.ID, State: domain.InvestmentOpen, Method: domain.ValuationMANUAL, Asset: domain.Asset{Class: domain.AssetETF, Name: "ETF", Currency: domain.BRL}})
			if err != nil {
				t.Fatal(err)
			}
			a, err := s.Movements().CreateMovement(ctx, movementForStorage("a", inv.ID, domain.MovementPurchase, 1, "10", "100"))
			if err != nil {
				t.Fatal(err)
			}
			b, err := s.Movements().CreateMovement(ctx, movementForStorage("b", inv.ID, domain.MovementPurchase, 2, "10", "100"))
			if err != nil {
				t.Fatal(err)
			}
			execSQL(t, s.db, "DROP TRIGGER movement_revisions_monotonic_id")
			execSQL(t, s.db, "DROP TRIGGER movement_revisions_chain_guard")
			execSQL(t, s.db, "DELETE FROM schema_migrations WHERE version>=8")
			// Simulate an old database written with foreign keys disabled.
			if tc.name == "missing predecessor" {
				s.db.SetMaxOpenConns(1)
				execSQL(t, s.db, "PRAGMA foreign_keys=OFF")
			}
			for _, row := range tc.rows {
				mid := a.ID
				if row[1].(int) == 2 {
					mid = b.ID
				}
				execSQL(t, s.db, `INSERT INTO movement_revisions(id,movement_id,previous_revision_id,action,reason,origin,movement_type,effective_date,movement_order,quantity,gross,currency) VALUES(?,?,?,?,'ENTRY_ERROR','MANUAL','COMPRA','2025-01-01',1,'10','100','BRL')`, row[0], mid, row[2], row[3])
			}
			if tc.name == "missing predecessor" {
				execSQL(t, s.db, "PRAGMA foreign_keys=ON")
			}
			if err := migrate(ctx, s.db, migrations); err == nil {
				t.Fatal("invalid chain accepted")
			}
			assertCount(t, s.db, "movement_revisions", len(tc.rows))
			assertCount(t, s.db, "movements", 2)
			var version int
			if err := s.db.QueryRowContext(ctx, "SELECT max(version) FROM schema_migrations").Scan(&version); err != nil || version != 7 {
				t.Fatalf("version %d: %v", version, err)
			}
			var guards int
			if err := s.db.QueryRowContext(ctx, "SELECT count(*) FROM sqlite_master WHERE type='trigger' AND name='movement_revisions_monotonic_id'").Scan(&guards); err != nil || guards != 0 {
				t.Fatalf("migration not rolled back: %d %v", guards, err)
			}
		})
	}
}
