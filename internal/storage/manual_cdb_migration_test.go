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

func TestManualCDBUnknownContractUpgradeAndRetry(t *testing.T) {
	ctx := context.Background()
	db := rawTestDB(t)
	files := fstest.MapFS{}
	names, err := migrations.ReadDir("migrations")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range names[:10] {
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
	existing := testCDB("existing", 1, "110")
	original, err := repo.Create(ctx, existing)
	if err != nil {
		t.Fatal(err)
	}
	if err := migrate(ctx, db, migrations); err != nil {
		t.Fatal(err)
	}
	again, err := repo.Create(ctx, existing)
	if err != nil || again.ID != original.ID || again.Contract == nil || again.Contract.Rate != "110" {
		t.Fatalf("existing retry: %+v %v", again, err)
	}
	unknown := testCDB("unknown", 1, "110")
	unknown.Method = domain.ValuationMANUAL
	unknown.Contract = nil
	created, err := repo.Create(ctx, unknown)
	if err != nil || created.Contract != nil {
		t.Fatalf("create: %+v %v", created, err)
	}
	retry, err := repo.Create(ctx, unknown)
	if err != nil || retry.ID != created.ID || retry.Contract != nil {
		t.Fatalf("retry: %+v %v", retry, err)
	}
	unknown.Method = domain.ValuationESTIMATIVA
	if _, err := repo.Create(ctx, unknown); !errors.Is(err, domain.ErrInvalidAsset) {
		t.Fatalf("estimate without contract: %v", err)
	}
}

func TestLegacyUnknownCategoryIsNotProvenConflict(t *testing.T) {
	ctx := context.Background()
	db := rawTestDB(t)
	if err := migrate(ctx, db, firstNineMigrations(t)); err != nil {
		t.Fatal(err)
	}
	execSQL(t, db, "INSERT INTO categories(id,code,name,archived) VALUES(1,'legacy','Legacy',0)")
	execSQL(t, db, "INSERT INTO assets(id,asset_class,name,currency) VALUES(1,'OUTROS','Legacy','BRL')")
	execSQL(t, db, "INSERT INTO investments(id,investment_code,asset_id,category_id,state,valuation_method) VALUES(1,'legacy',1,1,'ABERTO','MANUAL')")
	if err := migrate(ctx, db, migrations); err != nil {
		t.Fatal(err)
	}
	repo := &investments{db: db}
	candidate := domain.Investment{Code: "legacy", CategoryID: 1, State: domain.InvestmentOpen, Method: domain.ValuationMANUAL, Asset: domain.Asset{Class: domain.AssetOUTROS, Name: "Legacy", Currency: domain.BRL}}
	if _, err := repo.Create(ctx, candidate); !errors.Is(err, app.ErrUnknownCreationCategory) {
		t.Fatalf("unknown: %v", err)
	}
	candidate.Asset.Name = "Different"
	if _, err := repo.Create(ctx, candidate); !errors.Is(err, app.ErrConflict) {
		t.Fatalf("conflict: %v", err)
	}
}
