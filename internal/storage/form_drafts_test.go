package storage

import (
	"context"
	"errors"
	"testing"

	"github.com/gleison/peculi/internal/app"
)

func TestFormDraftUpgradeAndLostResponse(t *testing.T) {
	ctx := context.Background()
	db := rawTestDB(t)
	if err := migrate(ctx, db, firstNineMigrations(t)); err != nil {
		t.Fatal(err)
	}
	execSQL(t, db, `INSERT INTO categories(id,code,name,archived) VALUES(1,'one','One',0)`)
	if err := migrate(ctx, db, migrations); err != nil {
		t.Fatal(err)
	}
	s := &Store{db: db}
	draft := FormDraft{Kind: "investment", Identity: "0123456789abcdef0123456789abcdef", Version: 1, Payload: `{"name":"Primeiro","rate":"0"}`}
	if err := s.SaveFormDraft(ctx, draft); err != nil {
		t.Fatal(err)
	}
	// Simulate losing the first response and retrying after a subsequent save.
	next := draft
	next.Version = 2
	next.Payload = `{"name":"Segundo","rate":""}`
	if err := s.SaveFormDraft(ctx, next); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveFormDraft(ctx, draft); err != nil {
		t.Fatalf("retry: %v", err)
	}
	draft.Payload = `{}`
	if err := s.SaveFormDraft(ctx, draft); !errors.Is(err, app.ErrConflict) {
		t.Fatalf("stale write: %v", err)
	}
	draft.Version = 4
	if err := s.SaveFormDraft(ctx, draft); !errors.Is(err, app.ErrConflict) {
		t.Fatalf("skipped version: %v", err)
	}
	got, err := s.LatestFormDraft(ctx, next.Kind, next.Identity)
	if err != nil || got.Version != 2 || got.Payload != next.Payload || got.RecordedAt == "" {
		t.Fatalf("latest: %+v %v", got, err)
	}
	execSQL(t, db, `PRAGMA recursive_triggers=OFF`)
	for _, q := range []string{`UPDATE form_draft_revisions SET payload='{}'`, `DELETE FROM form_draft_revisions`, `INSERT OR REPLACE INTO form_draft_revisions(kind,identity,version,payload) VALUES('investment','0123456789abcdef0123456789abcdef',1,'{}')`} {
		if _, err := db.Exec(q); err == nil {
			t.Fatalf("mutable draft: %s", q)
		}
	}
	var count int
	if err := db.QueryRow(`SELECT count(*) FROM categories WHERE id=1`).Scan(&count); err != nil || count != 1 {
		t.Fatalf("upgrade lost category: %d %v", count, err)
	}
}

func TestDraftConfirmationVersionAndRetry(t *testing.T) {
	ctx := context.Background()
	db := rawTestDB(t)
	if err := migrate(ctx, db, migrations); err != nil {
		t.Fatal(err)
	}
	store := &Store{db: db}
	for _, kind := range []string{"investment", "movement"} {
		t.Run(kind, func(t *testing.T) {
			first := FormDraft{Kind: kind, Identity: "0123456789abcdef0123456789abcdef", Version: 1, Payload: `{"value":"first"}`}
			second := first
			second.Version = 2
			second.Payload = `{"value":"second"}`
			if err := store.SaveFormDraft(ctx, first); err != nil {
				t.Fatal(err)
			}
			if err := store.SaveFormDraft(ctx, second); err != nil {
				t.Fatal(err)
			}
			attempt := func(d FormDraft, commit bool) error {
				tx, err := db.BeginTx(ctx, nil)
				if err != nil {
					return err
				}
				defer tx.Rollback()
				request := app.WithDraftConfirmation(ctx, d)
				already, err := checkDraftConfirmation(request, tx, kind, d.Identity)
				if err != nil {
					return err
				}
				if err = recordDraftConfirmation(request, tx, already, 42); err != nil {
					return err
				}
				if commit {
					return tx.Commit()
				}
				return nil
			}
			if err := attempt(first, true); !errors.Is(err, app.ErrConflict) {
				t.Fatalf("stale confirmation: %v", err)
			}
			if err := attempt(second, false); err != nil {
				t.Fatal(err)
			}
			var count int
			if err := db.QueryRow(`SELECT count(*) FROM form_draft_confirmations WHERE kind=?`, kind).Scan(&count); err != nil || count != 0 {
				t.Fatalf("rollback: %d %v", count, err)
			}
			if err := attempt(second, true); err != nil {
				t.Fatal(err)
			}
			third := second
			third.Version = 3
			third.Payload = `{"value":"third"}`
			if err := store.SaveFormDraft(ctx, third); err != nil {
				t.Fatal(err)
			}
			if err := attempt(second, true); err != nil {
				t.Fatalf("lost response retry: %v", err)
			}
			if err := attempt(first, true); !errors.Is(err, app.ErrConflict) {
				t.Fatalf("unconfirmed old version: %v", err)
			}
		})
	}
}
