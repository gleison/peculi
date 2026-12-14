package storage

import (
	"context"
	"errors"
	"testing"

	"github.com/gleison/peculi/internal/app"
	"github.com/gleison/peculi/internal/domain"
)

func TestLegacyCreationCategoryReconciliation(t *testing.T) {
	ctx := context.Background()
	db := rawTestDB(t)
	if err := migrate(ctx, db, firstNineMigrations(t)); err != nil {
		t.Fatal(err)
	}
	execSQL(t, db, "INSERT INTO categories(id,code,name,archived) VALUES(1,'legacy','Legacy',0),(2,'other','Other',0)")
	execSQL(t, db, "INSERT INTO assets(id,asset_class,name,currency) VALUES(1,'OUTROS','Legacy','BRL')")
	execSQL(t, db, "INSERT INTO investments(id,investment_code,asset_id,category_id,state,valuation_method) VALUES(1,'legacy',1,1,'ABERTO','MANUAL')")
	if err := migrate(ctx, db, migrations); err != nil {
		t.Fatal(err)
	}
	execSQL(t, db, "PRAGMA recursive_triggers=OFF")
	store := &Store{db: db}
	if err := store.ReconcileCreationCategory(ctx, 1, 1, " "); !errors.Is(err, app.ErrInvalidInvestment) {
		t.Fatalf("missing evidence: %v", err)
	}
	if err := store.ReconcileCreationCategory(ctx, 1, 999, "documento"); !errors.Is(err, app.ErrNotFound) {
		t.Fatalf("missing category: %v", err)
	}
	candidate := domain.Investment{Code: "legacy", CategoryID: 1, State: domain.InvestmentOpen, Method: domain.ValuationMANUAL, Asset: domain.Asset{Class: domain.AssetOUTROS, Name: "Legacy", Currency: domain.BRL}}
	if _, err := store.Investments().Create(ctx, candidate); !errors.Is(err, app.ErrUnknownCreationCategory) {
		t.Fatalf("before: %v", err)
	}
	if err := store.ReconcileCreationCategory(ctx, 1, 1, "Documento original conferido"); err != nil {
		t.Fatal(err)
	}
	if err := store.ReconcileCreationCategory(ctx, 1, 1, "Documento original conferido"); err != nil {
		t.Fatal(err)
	}
	if err := store.ReconcileCreationCategory(ctx, 1, 2, "Documento original conferido"); !errors.Is(err, app.ErrConflict) {
		t.Fatalf("changed decision: %v", err)
	}
	if err := store.ReconcileCreationCategory(ctx, 1, 1, "different"); !errors.Is(err, app.ErrConflict) {
		t.Fatalf("changed evidence: %v", err)
	}
	if got, err := store.Investments().Create(ctx, candidate); err != nil || got.ID != 1 {
		t.Fatalf("retry: %+v %v", got, err)
	}
	candidate.CategoryID = 2
	if _, err := store.Investments().Create(ctx, candidate); !errors.Is(err, app.ErrConflict) {
		t.Fatalf("wrong category: %v", err)
	}
	var unknown bool
	if err := db.QueryRow("SELECT category_id IS NULL FROM investment_creation_categories WHERE investment_id=1").Scan(&unknown); err != nil || !unknown {
		t.Fatalf("original modified: %v", err)
	}
	for _, q := range []string{
		"UPDATE investment_creation_category_reconciliations SET category_id=2",
		"DELETE FROM investment_creation_category_reconciliations",
		"INSERT OR REPLACE INTO investment_creation_category_reconciliations(investment_id,category_id,evidence) VALUES(1,2,'forged')",
	} {
		if _, err := db.Exec(q); err == nil {
			t.Fatalf("mutable audit: %s", q)
		}
	}
	var category int64
	var evidence string
	if err := db.QueryRow("SELECT category_id,evidence FROM investment_creation_category_reconciliations WHERE investment_id=1").Scan(&category, &evidence); err != nil || category != 1 || evidence != "Documento original conferido" {
		t.Fatalf("declaration changed: %d %q %v", category, evidence, err)
	}
}

func TestCanonicalDecimalZero(t *testing.T) {
	for _, input := range []string{"0", "0.0", "0.00"} {
		if got := canonicalDecimal(input); got != "0" {
			t.Errorf("%q = %q", input, got)
		}
	}
}
