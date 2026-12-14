package storage

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/gleison/peculi/internal/app"
	"github.com/gleison/peculi/internal/domain"
)

func TestLegacyRetryThroughService(t *testing.T) {
	ctx := context.Background()
	s := openTestStore(t)
	c := newAssetCategory(t, s, "legacy-retry")
	inv, err := s.Investments().Create(ctx, domain.Investment{Code: "legacy-retry", CategoryID: c.ID, State: domain.InvestmentOpen, Method: domain.ValuationMANUAL, Asset: domain.Asset{Class: domain.AssetETF, Name: "ETF", Currency: domain.BRL}})
	if err != nil {
		t.Fatal(err)
	}
	service := app.NewMovementService(s.Movements(), s.Investments())
	for i, legacy := range []bool{true, false} {
		m := movementForStorage("legacy", inv.ID, domain.MovementPurchase, int64(i+1), "10", "100")
		if legacy {
			m.Source = "old-import"
			m.ExternalID = "old-id"
		} else {
			m.ExternalID = "1234567890abcdef1234567890abcdef"
		}
		args := movementArgs(m)[1:]
		result, e := s.db.ExecContext(ctx, `INSERT INTO movements(investment_id,source,external_id,movement_type,effective_date,movement_order,negotiation_date,settlement_date,quantity,unit_price,gross,currency,fees,tax_withheld,notes) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, args...)
		if e != nil {
			t.Fatal(e)
		}
		m.ID, e = result.LastInsertId()
		if e != nil {
			t.Fatal(e)
		}
		execSQL(t, s.db, "INSERT INTO movement_provenance(movement_id,origin,created_at) VALUES(?,'LEGACY',NULL)", m.ID)
		candidate := m
		candidate.ID = 0
		got, e := service.Create(ctx, candidate)
		if e != nil || !reflect.DeepEqual(got, m) {
			t.Fatalf("retry %#v %v", got, e)
		}
		different := candidate
		different.Gross = "101"
		if _, e = service.Create(ctx, different); !errors.Is(e, app.ErrConflict) {
			t.Fatalf("different: %v", e)
		}
		audit, e := s.Movements().MovementAudit(ctx, m.ID)
		if e != nil || audit.Origin != domain.OriginLegacy || audit.CreatedAt != nil || len(audit.Revisions) != 0 {
			t.Fatalf("audit %#v %v", audit, e)
		}
		corrected := m
		corrected.Gross = "110"
		if e = s.Movements().ReviseMovement(ctx, domain.MovementRevision{MovementID: m.ID, Action: "CORRECTION", Reason: "ENTRY_ERROR", Origin: "MANUAL", Movement: corrected}); e != nil {
			t.Fatal(e)
		}
		if _, e = service.Create(ctx, candidate); !errors.Is(e, app.ErrConflict) {
			t.Fatalf("revised retry: %v", e)
		}
		history, e := s.Movements().MovementHistory(ctx, m.ID)
		if e != nil || len(history) != 1 {
			t.Fatalf("history: %v %v", history, e)
		}
		if e = s.Movements().ReviseMovement(ctx, domain.MovementRevision{MovementID: m.ID, PreviousRevisionID: history[0].ID, Action: "CANCELLATION", Reason: "DUPLICATE", Origin: "MANUAL"}); e != nil {
			t.Fatal(e)
		}
		if _, e = service.Create(ctx, candidate); !errors.Is(e, app.ErrConflict) {
			t.Fatalf("cancelled retry: %v", e)
		}
	}
	absent := movementForStorage("absent", inv.ID, domain.MovementPurchase, 3, "1", "10")
	absent.Source = "old"
	absent.ExternalID = "missing"
	if _, err = service.Create(ctx, absent); !errors.Is(err, app.ErrInvalidMovement) {
		t.Fatalf("new legacy identity: %v", err)
	}
	assertCount(t, s.db, "movements", 2)
}

func TestOrphanRevisionMigrationRollback(t *testing.T) {
	for _, version := range []int{7, 8} {
		t.Run(string(rune('0'+version)), func(t *testing.T) {
			ctx := context.Background()
			s := openTestStore(t)
			c := newAssetCategory(t, s, "orphan")
			inv, err := s.Investments().Create(ctx, domain.Investment{Code: "orphan", CategoryID: c.ID, State: domain.InvestmentOpen, Method: domain.ValuationMANUAL, Asset: domain.Asset{Class: domain.AssetETF, Name: "ETF", Currency: domain.BRL}})
			if err != nil {
				t.Fatal(err)
			}
			original, err := s.Movements().CreateMovement(ctx, movementForStorage("orphan", inv.ID, domain.MovementPurchase, 1, "10", "100"))
			if err != nil {
				t.Fatal(err)
			}
			s.db.SetMaxOpenConns(1)
			if version == 7 {
				execSQL(t, s.db, "DROP TRIGGER movement_revisions_monotonic_id")
			}
			execSQL(t, s.db, "DROP TRIGGER movement_revisions_chain_guard")
			execSQL(t, s.db, "DELETE FROM schema_migrations WHERE version>?", version)
			execSQL(t, s.db, "PRAGMA foreign_keys=OFF")
			execSQL(t, s.db, `INSERT INTO movement_revisions(id,movement_id,action,reason,origin,movement_type,effective_date,movement_order,quantity,gross,currency) VALUES(91,999,'CORRECTION','ENTRY_ERROR','MANUAL','COMPRA','2025-01-01',1,'10','100','BRL')`)
			execSQL(t, s.db, "PRAGMA foreign_keys=ON")
			if err := migrate(ctx, s.db, migrations); err == nil {
				t.Fatal("orphan accepted")
			}
			assertCount(t, s.db, "movement_revisions", 1)
			assertCount(t, s.db, "movements", 1)
			preserved, err := loadMovement(ctx, s.db, original.ID)
			if err != nil || !reflect.DeepEqual(preserved, original) {
				t.Fatalf("original: %#v %v", preserved, err)
			}
			var v int
			if err := s.db.QueryRowContext(ctx, "SELECT max(version) FROM schema_migrations").Scan(&v); err != nil || v != version {
				t.Fatalf("version %d: %v", v, err)
			}
		})
	}
}

func TestValidMultipleRevisionMigration(t *testing.T) {
	ctx := context.Background()
	s := openTestStore(t)
	c := newAssetCategory(t, s, "valid-chain")
	inv, err := s.Investments().Create(ctx, domain.Investment{Code: "valid-chain", CategoryID: c.ID, State: domain.InvestmentOpen, Method: domain.ValuationMANUAL, Asset: domain.Asset{Class: domain.AssetETF, Name: "ETF", Currency: domain.BRL}})
	if err != nil {
		t.Fatal(err)
	}
	original, err := s.Movements().CreateMovement(ctx, movementForStorage("valid-chain", inv.ID, domain.MovementPurchase, 1, "10", "100"))
	if err != nil {
		t.Fatal(err)
	}
	m := original
	m.Quantity = "20"
	m.Gross = "200"
	r := domain.MovementRevision{MovementID: m.ID, Action: "CORRECTION", Reason: "ENTRY_ERROR", Origin: "MANUAL", Movement: m}
	if err = s.Movements().ReviseMovement(ctx, r); err != nil {
		t.Fatal(err)
	}
	h, err := s.Movements().MovementHistory(ctx, m.ID)
	if err != nil {
		t.Fatal(err)
	}
	r.PreviousRevisionID = h[0].ID
	r.Movement.Quantity = "30"
	r.Movement.Gross = "300"
	if err = s.Movements().ReviseMovement(ctx, r); err != nil {
		t.Fatal(err)
	}
	before, err := s.Movements().MovementAudit(ctx, m.ID)
	if err != nil {
		t.Fatal(err)
	}
	execSQL(t, s.db, "DROP TRIGGER movement_revisions_monotonic_id")
	execSQL(t, s.db, "DELETE FROM schema_migrations WHERE version>=8")
	if err = migrate(ctx, s.db, firstNineMigrations(t)); err != nil {
		t.Fatal(err)
	}
	after, err := s.Movements().MovementAudit(ctx, m.ID)
	if err != nil || !reflect.DeepEqual(before, after) || after.Revisions[1].PreviousRevisionID != after.Revisions[0].ID || !reflect.DeepEqual(after.Original, original) {
		t.Fatalf("audit %#v %v", after, err)
	}
	pos, err := s.Movements().Position(ctx, inv.ID)
	if err != nil || pos.Quantity.String() != "30" || pos.Cost.String() != "300" {
		t.Fatalf("position %#v %v", pos, err)
	}
}
