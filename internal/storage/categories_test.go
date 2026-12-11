package storage

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/gleison/peculi/internal/app"
	"github.com/gleison/peculi/internal/domain"
)

func TestRepositoryRoundTripAndLifecycle(t *testing.T) {
	filename := filepath.Join(tempDir(t), "exact.db")
	path := testPath(t, filename)
	store, err := Open(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	ctx := context.Background()
	repo := store.Categories()
	date := domain.CivilDate("2028-02-29")
	input := domain.Category{Code: "x'); DROP TABLE categories;--", Name: "Literal '; UPDATE categories SET name='bad' --", Goal: &domain.Goal{Total: "999999999999999.99", Currency: domain.USD, TargetDate: &date}}
	created, err := repo.Create(ctx, input)
	if err != nil || created.ID <= 0 {
		t.Fatalf("create: %v", err)
	}
	expected := input
	expected.ID = created.ID
	got, err := repo.Get(ctx, created.ID)
	if err != nil || !reflect.DeepEqual(got, expected) {
		t.Fatalf("get: %#v %v", got, err)
	}
	var total, kind string
	if err := store.db.QueryRow("SELECT total,typeof(total) FROM category_goals WHERE category_id=?", created.ID).Scan(&total, &kind); err != nil || kind != "text" || total != string(input.Goal.Total) {
		t.Fatalf("not exact TEXT: %s %s %v", total, kind, err)
	}
	absent, err := repo.Create(ctx, domain.Category{Code: "no-goal", Name: "Absent"})
	if err != nil {
		t.Fatal(err)
	}
	got, err = repo.Get(ctx, absent.ID)
	if err != nil || got.Goal != nil {
		t.Fatal("absent goal fabricated")
	}
	created.Name = "Renamed"
	created.Archived = true
	created.Goal = &domain.Goal{Total: "10.20", Currency: domain.BRL}
	if err := repo.Rename(ctx, created.ID, created.Name); err != nil {
		t.Fatal(err)
	}
	if err := repo.Archive(ctx, created.ID); err != nil {
		t.Fatal(err)
	}
	if err := repo.SetGoal(ctx, created.ID, created.Goal); err != nil {
		t.Fatal(err)
	}
	got, err = repo.Get(ctx, created.ID)
	if err != nil || !reflect.DeepEqual(got, created) {
		t.Fatal("update not exact")
	}
	var target any
	if err := store.db.QueryRow("SELECT target_date FROM category_goals WHERE category_id=?", created.ID).Scan(&target); err != nil || target != nil {
		t.Fatal("absent date not NULL")
	}
	list, err := repo.List(ctx)
	if err != nil || len(list) != 2 || list[0].ID != created.ID || list[1].ID != absent.ID || !list[0].Archived {
		t.Fatalf("list order/archived: %#v %v", list, err)
	}
	if _, err := repo.Create(ctx, input); !errors.Is(err, app.ErrConflict) {
		t.Fatalf("duplicate: %v", err)
	}
	created.Goal = nil
	if err := repo.SetGoal(ctx, created.ID, nil); err != nil {
		t.Fatal(err)
	}
	got, err = repo.Get(ctx, created.ID)
	if err != nil || got.Goal != nil {
		t.Fatal("goal removal failed")
	}
	assertCount(t, store.db, "category_goals", 0)
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	got, err = reopened.Categories().Get(ctx, created.ID)
	if err != nil || !reflect.DeepEqual(got, created) {
		t.Fatal("durable state differs")
	}
	if _, err := reopened.Categories().Get(ctx, 99999); !errors.Is(err, app.ErrNotFound) {
		t.Fatal("not found error")
	}
	missing := created
	missing.ID = 99999
	if err := reopened.Categories().Rename(ctx, missing.ID, "Missing"); !errors.Is(err, app.ErrNotFound) {
		t.Fatal("update not found error")
	}
}

func TestAtomicFieldUpdatesPreserveInterleavedCategoryChanges(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()
	first, second := store.Categories(), store.Categories()
	created, err := first.Create(ctx, domain.Category{Code: "race", Name: "Before", Goal: &domain.Goal{Total: "1.00", Currency: domain.BRL}})
	if err != nil {
		t.Fatal(err)
	}
	staleFirst, err := first.Get(ctx, created.ID)
	if err != nil {
		t.Fatal(err)
	}
	staleSecond, err := second.Get(ctx, created.ID)
	if err != nil {
		t.Fatal(err)
	}
	newGoal := &domain.Goal{Total: "2.00", Currency: domain.USD}
	if err := first.Rename(ctx, created.ID, "Renamed"); err != nil {
		t.Fatal(err)
	}
	if err := second.Archive(ctx, staleSecond.ID); err != nil {
		t.Fatal(err)
	}
	if err := first.SetGoal(ctx, staleFirst.ID, newGoal); err != nil {
		t.Fatal(err)
	}
	got, err := second.Get(ctx, created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != "Renamed" || !got.Archived || got.Goal == nil || *got.Goal != *newGoal {
		t.Fatalf("interleaved updates lost another field: %#v", got)
	}
}

func TestExactFractionalScaleRoundTrips(t *testing.T) {
	store := openTestStore(t)
	for i, total := range []domain.Money{"1", "1.0", "1.00", "0.01", "10.20"} {
		c, err := store.Categories().Create(context.Background(), domain.Category{Code: fmt.Sprint(i), Name: "Scale", Goal: &domain.Goal{Total: total, Currency: domain.BRL}})
		if err != nil {
			t.Fatal(err)
		}
		got, err := store.Categories().Get(context.Background(), c.ID)
		if err != nil || got.Goal.Total != total {
			t.Fatal("scale not preserved")
		}
	}
}

func TestGoalTotalsPersistedReopenAndCorruption(t *testing.T) {
	ctx := context.Background()
	path := testPath(t, filepath.Join(tempDir(t), "totals.db"))
	store, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	for i, goal := range []*domain.Goal{nil, {Total: "0.1", Currency: domain.BRL}, {Total: "0.20", Currency: domain.BRL}, {Total: "999999999999999.99", Currency: domain.USD}, {Total: "999999999999999.99", Currency: domain.USD}} {
		_, err := store.Categories().Create(ctx, domain.Category{Code: fmt.Sprint(i), Name: "Totals", Archived: i == 2, Goal: goal})
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	store, err = Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	facts, err := store.Categories().List(ctx)
	if err != nil || facts[0].Goal != nil || facts[2].Goal.Total != "0.20" || facts[3].Goal.Total != "999999999999999.99" {
		t.Fatalf("reopened facts: %v", err)
	}
	totals, err := app.GoalTotals(ctx, store.Categories())
	if err != nil || totals[domain.BRL].String() != "0.3" || totals[domain.USD].String() != "1999999999999999.98" {
		t.Fatalf("persisted totals: %v %v", totals, err)
	}
	// Simulate an externally corrupted file; production never disables checks.
	execSQL(t, store.db, "PRAGMA ignore_check_constraints=ON")
	for _, text := range []string{"private-malformed-value", "1e2", "0", "1.000"} {
		if _, err := store.db.Exec("UPDATE category_goals SET total=? WHERE category_id=2", text); err != nil {
			t.Fatal(err)
		}
		if _, err := store.Categories().Get(ctx, 2); err != app.ErrStorage {
			t.Fatalf("corrupt read not sanitized: %v", err)
		}
		result, err := app.GoalTotals(ctx, store.Categories())
		if err != app.ErrStorage || result != nil {
			t.Fatalf("corruption produced partial totals: %v %v", result, err)
		}
	}
}

func TestRepositoryMultiWriteRollback(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()
	repo := store.Categories()
	c, err := repo.Create(ctx, domain.Category{Code: "original", Name: "Before", Goal: &domain.Goal{Total: "1.00", Currency: domain.BRL}})
	if err != nil {
		t.Fatal(err)
	}
	// A test-only database fault occurs after the category write, not validation.
	execSQL(t, store.db, `CREATE TRIGGER fail_goal_insert BEFORE INSERT ON category_goals BEGIN SELECT RAISE(ABORT,'synthetic private SQL data'); END`)
	execSQL(t, store.db, `CREATE TRIGGER fail_goal_delete BEFORE DELETE ON category_goals BEGIN SELECT RAISE(ABORT,'synthetic private SQL data'); END`)
	_, err = repo.Create(ctx, domain.Category{Code: "rollback", Name: "New", Goal: &domain.Goal{Total: "2", Currency: domain.USD}})
	if err != app.ErrStorage {
		t.Fatalf("create error not sanitized: %v", err)
	}
	assertCount(t, store.db, "categories", 1)
	if err := repo.SetGoal(ctx, c.ID, &domain.Goal{Total: "2", Currency: domain.USD}); err != app.ErrStorage {
		t.Fatalf("goal update error not sanitized: %v", err)
	}
	got, err := repo.Get(ctx, c.ID)
	if err != nil || !reflect.DeepEqual(got, c) {
		t.Fatal("goal update partially committed")
	}
	if err := repo.SetGoal(ctx, c.ID, nil); err != app.ErrStorage {
		t.Fatal("delete fault missing")
	}
	got, err = repo.Get(ctx, c.ID)
	if err != nil || !reflect.DeepEqual(got, c) {
		t.Fatal("goal removal partially committed")
	}
}

func TestRepositoryValidationAndCancellation(t *testing.T) {
	store := openTestStore(t)
	repo := store.Categories()
	for _, c := range []domain.Category{{}, {ID: 1, Code: "code", Name: "Name"}, {Code: "code", Name: "Name", Goal: &domain.Goal{Total: "0", Currency: domain.BRL}}, {Code: "code", Name: "Name", Goal: &domain.Goal{Total: "1e2", Currency: domain.BRL}}} {
		if _, err := repo.Create(context.Background(), c); err == nil {
			t.Fatal("invalid category accepted")
		}
	}
	assertCount(t, store.db, "categories", 0)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	c := domain.Category{Code: "code", Name: "Name"}
	if _, err := repo.Create(ctx, c); !errors.Is(err, context.Canceled) {
		t.Fatalf("create context: %v", err)
	}
	if _, err := repo.Get(ctx, 1); !errors.Is(err, context.Canceled) {
		t.Fatalf("get context: %v", err)
	}
	if _, err := repo.List(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("list context: %v", err)
	}
	c.ID = 1
	if err := repo.Rename(ctx, c.ID, c.Name); !errors.Is(err, context.Canceled) {
		t.Fatalf("update context: %v", err)
	}
}

func TestSchemaConstraintsRejectInvalidFacts(t *testing.T) {
	store := openTestStore(t)
	execSQL(t, store.db, "INSERT INTO categories(code,name,archived) VALUES ('code','Name',0)")
	for _, total := range []string{"0", "0.0", "0.00", "+1", "-1", " 1", "1 ", "01", "00.1", "1e2", "1.001", ".1", "1.", "1000000000000000", "1..0", "1a"} {
		if _, err := store.db.Exec("INSERT INTO category_goals(category_id,total,currency) VALUES (1,?,'BRL')", total); err == nil {
			t.Errorf("schema accepted %q", total)
		}
	}
	for _, date := range []string{"", "0000-01-01", "2025-02-29", "2024-04-31", "2024-1-01", "2024-13-01", "2024-01-01T00:00:00Z"} {
		if _, err := store.db.Exec("INSERT INTO category_goals(category_id,total,currency,target_date) VALUES (1,'1','USD',?)", date); err == nil {
			t.Errorf("schema accepted date %q", date)
		}
	}
	if _, err := store.db.Exec("INSERT INTO category_goals(category_id,total,currency) VALUES (1,'1','EUR')"); err == nil {
		t.Fatal("currency constraint missing")
	}
	execSQL(t, store.db, "INSERT INTO category_goals(category_id,total,currency,target_date) VALUES (1,'0.01','BRL','2024-02-29')")
	if _, err := store.db.Exec("DELETE FROM categories WHERE id=1"); err == nil {
		t.Fatal("FK deletion restriction missing")
	}
	if _, err := store.db.Exec("INSERT INTO categories(code,name,archived) VALUES ('code','Duplicate',0)"); err == nil {
		t.Fatal("database uniqueness missing")
	}
}
