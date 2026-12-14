package storage

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"testing/fstest"

	"github.com/gleison/peculi/internal/app"
)

func firstNineMigrations(t *testing.T) fstest.MapFS {
	t.Helper()
	files := fstest.MapFS{}
	names, err := migrations.ReadDir("migrations")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range names[:9] {
		path := fmt.Sprintf("migrations/%s", name.Name())
		data, err := migrations.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		files[path] = &fstest.MapFile{Data: data}
	}
	return files
}

func TestInvestmentRetryAfterCategoryArchive(t *testing.T) {
	ctx := context.Background()
	store := openTestStore(t)
	category := newAssetCategory(t, store, "retry-archive")
	candidate := testCDB("retry-archive", category.ID, "110")
	original, err := store.Investments().Create(ctx, candidate)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Categories().Archive(ctx, category.ID); err != nil {
		t.Fatal(err)
	}
	retry, err := store.Investments().Create(ctx, candidate)
	if err != nil || retry.ID != original.ID {
		t.Fatalf("retry=%+v err=%v", retry, err)
	}
	changed := candidate
	changed.Asset.Name = "different"
	if _, err := store.Investments().Create(ctx, changed); !errors.Is(err, app.ErrConflict) {
		t.Fatalf("changed retry: %v", err)
	}
	newCandidate := testCDB("new-archived", category.ID, "110")
	if _, err := store.Investments().Create(ctx, newCandidate); !errors.Is(err, app.ErrArchivedCategory) {
		t.Fatalf("new creation: %v", err)
	}
}

func TestInvestmentRetryAfterReclassification(t *testing.T) {
	ctx := context.Background()
	store := openTestStore(t)
	originalCategory := newAssetCategory(t, store, "original-category")
	newCategory := newAssetCategory(t, store, "new-category")
	candidate := testCDB("reclassified", originalCategory.ID, "110")
	original, err := store.Investments().Create(ctx, candidate)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Investments().ChangeCategory(ctx, original.ID, newCategory.ID); err != nil {
		t.Fatal(err)
	}
	retry, err := store.Investments().Create(ctx, candidate)
	if err != nil || retry.ID != original.ID || retry.CategoryID != newCategory.ID {
		t.Fatalf("retry=%+v err=%v", retry, err)
	}
	candidate.CategoryID = newCategory.ID
	if _, err := store.Investments().Create(ctx, candidate); !errors.Is(err, app.ErrConflict) {
		t.Fatalf("changed creation category: %v", err)
	}
	var oldID, newID int64
	if err := store.db.QueryRow("SELECT old_category_id,new_category_id FROM investment_category_changes WHERE investment_id=?", original.ID).Scan(&oldID, &newID); err != nil || oldID != originalCategory.ID || newID != newCategory.ID {
		t.Fatalf("audit %d %d %v", oldID, newID, err)
	}
	if _, err := store.db.Exec("DELETE FROM investment_category_changes"); err == nil {
		t.Fatal("audit deletable")
	}
}

func TestCategoryAuditMigrationDoesNotInventOriginal(t *testing.T) {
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
	var unknown bool
	if err := db.QueryRow("SELECT category_id IS NULL FROM investment_creation_categories WHERE investment_id=1").Scan(&unknown); err != nil || !unknown {
		t.Fatalf("original fabricated: %v %v", unknown, err)
	}
}
