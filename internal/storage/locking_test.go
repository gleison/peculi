package storage

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

func TestCompetingOpenPreservesActiveTransactionLock(t *testing.T) {
	path := testPath(t, filepath.Join(tempDir(t), "locking.db"))
	first, err := Open(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()
	tx, err := first.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if _, err := tx.Exec("INSERT INTO categories(code,name,archived) VALUES ('held','Before',0)"); err != nil {
		t.Fatal(err)
	}
	type result struct {
		store *Store
		err   error
	}
	opened := make(chan result, 1)
	go func() { store, err := Open(context.Background(), path); opened <- result{store, err} }()
	select {
	case got := <-opened:
		if got.store != nil {
			got.store.Close()
		}
		t.Fatalf("competing migration bypassed active write lock: %v", got.err)
	case <-time.After(100 * time.Millisecond):
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-opened:
		if got.err != nil {
			t.Fatal(got.err)
		}
		defer got.store.Close()
		assertCount(t, got.store.db, "categories", 1)
		scripts, err := migrationScripts(migrations)
		if err != nil {
			t.Fatal(err)
		}
		assertCount(t, got.store.db, "schema_migrations", len(scripts))
	case <-time.After(6 * time.Second):
		t.Fatal("competing migration never acquired lock")
	}
}
