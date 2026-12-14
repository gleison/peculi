package storage

import (
	"context"
	"errors"
	"testing"

	"github.com/gleison/peculi/internal/app"
	"github.com/gleison/peculi/internal/domain"
)

func TestPartialManualCDBRoundTripAndRetry(t *testing.T) {
	ctx := context.Background()
	store := openTestStore(t)
	execSQL(t, store.db, "PRAGMA recursive_triggers=OFF")
	execSQL(t, store.db, "INSERT INTO categories(id,code,name,archived) VALUES(1,'c','Category',0)")
	repo := store.Investments()
	cases := []domain.Contract{
		{Kind: domain.AssetCDB, Issuer: "Banco"},
		{Kind: domain.AssetCDB, ContractedOn: "2025-01-01"},
		{Kind: domain.AssetCDB, Maturity: "2030-01-01"},
		{Kind: domain.AssetCDB, Indexer: domain.IndexerOutroManual},
		{Kind: domain.AssetCDB, Rate: "0"},
		{Kind: domain.AssetCDB, RateUnit: domain.RateUnitPercentCDI},
		{Kind: domain.AssetCDB, Convention: "informada"},
		{Kind: domain.AssetCDB, CustomIndexer: "índice informado"},
	}
	for n, c := range cases {
		candidate := testCDB(string(rune('a'+n)), 1, "110")
		candidate.Method = domain.ValuationMANUAL
		candidate.Contract = &c
		created, err := repo.Create(ctx, candidate)
		if err != nil || created.Contract == nil || *created.Contract != c {
			t.Fatalf("case %d: %+v %v", n, created.Contract, err)
		}
		retry, err := repo.Create(ctx, candidate)
		if err != nil || retry.ID != created.ID {
			t.Fatalf("retry %d: %+v %v", n, retry, err)
		}
		if c.Rate == "0" {
			if _, err := store.db.ExecContext(ctx, "INSERT OR REPLACE INTO manual_cdb_terms(investment_id, rate_input_text) VALUES(?, '1')", created.ID); err == nil {
				t.Fatal("REPLACE altered immutable terms")
			}
			var value *string
			if err := store.db.QueryRowContext(ctx, "SELECT rate_input_text FROM manual_cdb_terms WHERE investment_id=?", created.ID).Scan(&value); err != nil || value == nil || *value != "0" {
				t.Fatalf("zero: %v %v", value, err)
			}
			candidate.Contract = nil
			if _, err := repo.Create(ctx, candidate); !errors.Is(err, app.ErrConflict) {
				t.Fatalf("zero versus unknown: %v", err)
			}
		}
	}
}
