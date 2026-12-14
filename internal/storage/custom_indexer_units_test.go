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

func TestCustomIndexerUnitUpgradeAndRetry(t *testing.T) {
	ctx := context.Background()
	db := rawTestDB(t)
	files := fstest.MapFS{}
	names, err := migrations.ReadDir("migrations")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range names[:11] {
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
	candidate := testCDB("legacy-unit", 1, "110")
	candidate.Method = domain.ValuationMANUAL
	candidate.Contract.Indexer = domain.IndexerOutroManual
	candidate.Contract.CustomIndexer = "custom"
	candidate.Contract.RateUnit = domain.RateUnitAnnualPercent
	original, err := repo.Create(ctx, candidate)
	if err != nil {
		t.Fatal(err)
	}
	execSQL(t, db, "DROP TRIGGER contracts_immutable")
	execSQL(t, db, "UPDATE contracts SET rate_unit='legacy arbitrary' WHERE id=1")
	execSQL(t, db, "CREATE TRIGGER contracts_immutable BEFORE UPDATE ON contracts BEGIN SELECT RAISE(ABORT,'contract facts are immutable'); END")
	candidate.Contract.RateUnit = "legacy arbitrary"
	if err := migrate(ctx, db, migrations); err != nil {
		t.Fatal(err)
	}
	got, err := repo.Create(ctx, candidate)
	if err != nil || got.ID != original.ID || got.Contract.RateUnit != "legacy arbitrary" {
		t.Fatalf("retry: %+v %v", got, err)
	}
	candidate.Code = "new-invalid"
	if _, err := repo.Create(ctx, candidate); !errors.Is(err, app.ErrInvalidInvestment) {
		t.Fatalf("invalid new unit: %v", err)
	}
	for _, unit := range []domain.RateUnit{domain.RateUnitAnnualPercent, domain.RateUnitAnnualSpreadPercent} {
		candidate.Code = string(unit)
		candidate.Contract.RateUnit = unit
		if _, err := repo.Create(ctx, candidate); err != nil {
			t.Fatalf("unit %s: %v", unit, err)
		}
	}
}
