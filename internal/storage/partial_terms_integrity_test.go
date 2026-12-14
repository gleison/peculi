package storage

import (
	"context"
	"fmt"
	"testing"
	"testing/fstest"

	"github.com/gleison/peculi/internal/domain"
)

func TestPartialTermsNULUpgradePreservesExistingFacts(t *testing.T) {
	ctx := context.Background()
	db := rawTestDB(t)
	files := fstest.MapFS{}
	names, err := migrations.ReadDir("migrations")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		if name.Name() >= "015_" {
			continue
		}
		path := fmt.Sprintf("migrations/%s", name.Name())
		data, err := migrations.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		files[path] = &fstest.MapFile{Data: data}
	}
	if err := migrate(ctx, db, files); err != nil {
		t.Fatal(err)
	}
	execSQL(t, db, "INSERT INTO categories(id,code,name,archived) VALUES(1,'c','Category',0)")
	repo := &investments{db: db}
	candidate := testCDB("nul-before-upgrade", 1, "110")
	candidate.Method = domain.ValuationMANUAL
	candidate.Contract = nil
	created, err := repo.Create(ctx, candidate)
	if err != nil {
		t.Fatal(err)
	}
	// Migration 014's GLOB and length checks do not see the suffix after NUL.
	legacy := "1\x00suffix"
	if _, err := db.Exec("INSERT INTO manual_cdb_terms(investment_id,rate_input_text) VALUES (?,?)", created.ID, legacy); err != nil {
		t.Fatalf("014 unexpectedly rejected NUL: %v", err)
	}
	if err := migrate(ctx, db, migrations); err != nil {
		t.Fatal(err)
	}
	ids, err := repo.LegacyCDBRatesWithNUL(ctx)
	if err != nil || len(ids) != 1 || ids[0] != created.ID {
		t.Fatalf("legacy diagnostic: %v, %v", ids, err)
	}
	var got string
	if err := db.QueryRow("SELECT rate_input_text FROM manual_cdb_terms WHERE investment_id=?", created.ID).Scan(&got); err != nil || got != legacy {
		t.Fatalf("legacy fact changed: %q, %v", got, err)
	}
	candidate.Code = "nul-after-upgrade"
	created, err = repo.Create(ctx, candidate)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("INSERT INTO manual_cdb_terms(investment_id,rate_input_text) VALUES (?,?)", created.ID, legacy); err == nil {
		t.Fatal("015 accepted NUL")
	}
}

func TestPartialTermsSQLIntegrity(t *testing.T) {
	store := openTestStore(t)
	execSQL(t, store.db, "INSERT INTO categories(id,code,name,archived) VALUES(1,'c','Category',0)")
	candidate := testCDB("sql-integrity", 1, "110")
	candidate.Method = domain.ValuationMANUAL
	candidate.Contract = nil
	created, err := store.Investments().Create(context.Background(), candidate)
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		column string
		value  any
	}{
		{"issuer", ""}, {"convention", "  "}, {"custom_indexer", ""},
		{"contracted_on", "2025-02-30"}, {"maturity", "not-a-date"},
		{"indexer", "INVALID"}, {"rate_unit", "INVALID"},
		{"rate_input_text", ""}, {"rate_input_text", "-1"}, {"rate_input_text", "01"},
		{"rate_input_text", "1e2"}, {"rate_input_text", "1.0000000"}, {"rate_input_text", "1000000"},
		{"rate_input_text", "1\x00suffix"},
	}
	for _, tc := range tests {
		t.Run(tc.column+"/"+tc.value.(string), func(t *testing.T) {
			_, err := store.db.Exec("INSERT INTO manual_cdb_terms(investment_id,"+tc.column+") VALUES (?,?)", created.ID, tc.value)
			if err == nil {
				t.Fatal("invalid terms accepted")
			}
		})
	}
	for _, values := range [][]any{{"CDI_PERCENT", "ANNUAL_PERCENT", nil}, {"PREFIXADO_ANUAL", nil, "other"}} {
		_, err := store.db.Exec("INSERT INTO manual_cdb_terms(investment_id,indexer,rate_unit,custom_indexer) VALUES (?,?,?,?)", created.ID, values[0], values[1], values[2])
		if err == nil {
			t.Fatal("inconsistent terms accepted")
		}
	}
	if _, err := store.db.Exec("INSERT INTO manual_cdb_terms(investment_id,rate_input_text) VALUES (?, '0')", created.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := store.db.Exec("UPDATE manual_cdb_terms SET rate_input_text=NULL WHERE investment_id=?", created.ID); err == nil {
		t.Fatal("update accepted")
	}
}
