package storage

import (
	"context"
	"errors"
	"testing"

	"github.com/gleison/peculi/internal/app"
	"github.com/gleison/peculi/internal/domain"
)

func TestCreationCategoryRevisionRetryAndHistory(t *testing.T) {
	ctx := context.Background()
	db := rawTestDB(t)
	if err := migrate(ctx, db, firstNineMigrations(t)); err != nil {
		t.Fatal(err)
	}
	execSQL(t, db, "INSERT INTO categories(id,code,name,archived) VALUES(1,'one','One',0),(2,'two','Two',0)")
	execSQL(t, db, "INSERT INTO assets(id,asset_class,name,currency) VALUES(1,'OUTROS','Legacy','BRL')")
	execSQL(t, db, "INSERT INTO investments(id,investment_code,asset_id,category_id,state,valuation_method) VALUES(1,'legacy',1,1,'ABERTO','MANUAL')")
	if err := migrate(ctx, db, migrations); err != nil {
		t.Fatal(err)
	}
	execSQL(t, db, "PRAGMA recursive_triggers=OFF")
	s := &Store{db: db}
	if err := s.ReconcileCreationCategory(ctx, 1, 1, "first evidence"); err != nil {
		t.Fatal(err)
	}
	if err := s.ReviseCreationCategory(ctx, 1, 1, 2, "corrected evidence"); err != nil {
		t.Fatal(err)
	}
	if err := s.ReviseCreationCategory(ctx, 1, 2, 1, "further evidence"); err != nil {
		t.Fatal(err)
	}
	if err := s.ReviseCreationCategory(ctx, 1, 1, 2, "corrected evidence"); err != nil {
		t.Fatalf("lost response retry: %v", err)
	}
	if err := s.ReviseCreationCategory(ctx, 1, 1, 1, "different"); !errors.Is(err, app.ErrConflict) {
		t.Fatalf("conflicting retry: %v", err)
	}
	if err := s.ReviseCreationCategory(ctx, 1, 4, 1, "skipped"); !errors.Is(err, app.ErrConflict) {
		t.Fatalf("skipped version: %v", err)
	}
	candidate := domain.Investment{Code: "legacy", CategoryID: 1, State: domain.InvestmentOpen, Method: domain.ValuationMANUAL, Asset: domain.Asset{Class: domain.AssetOUTROS, Name: "Legacy", Currency: domain.BRL}}
	if _, err := s.Investments().Create(ctx, candidate); err != nil {
		t.Fatal(err)
	}
	candidate.CategoryID = 2
	if _, err := s.Investments().Create(ctx, candidate); !errors.Is(err, app.ErrConflict) {
		t.Fatalf("old declaration used: %v", err)
	}
	for _, q := range []string{
		"UPDATE creation_category_revisions SET category_id=1",
		"DELETE FROM creation_category_revisions",
		"INSERT OR REPLACE INTO creation_category_revisions(investment_id,version,category_id,evidence) VALUES(1,1,1,'forged')",
	} {
		if _, err := db.Exec(q); err == nil {
			t.Fatalf("mutable history: %s", q)
		}
	}
	var n int
	if err := db.QueryRow("SELECT count(*) FROM creation_category_revisions WHERE investment_id=1").Scan(&n); err != nil || n != 2 {
		t.Fatalf("history: %d %v", n, err)
	}
}
