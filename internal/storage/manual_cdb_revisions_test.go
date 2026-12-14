package storage

import (
	"context"
	"errors"
	"io/fs"
	"testing"
	"testing/fstest"

	"github.com/gleison/peculi/internal/app"
	"github.com/gleison/peculi/internal/domain"
)

func TestManualCDBRevisionUpgradeAndRetry(t *testing.T) {
	ctx := context.Background()
	db := rawTestDB(t)
	names, err := fs.Glob(migrations, "migrations/*.sql")
	if err != nil {
		t.Fatal(err)
	}
	subset := func(n int) fstest.MapFS {
		m := fstest.MapFS{}
		for _, name := range names[:n] {
			b, e := fs.ReadFile(migrations, name)
			if e != nil {
				t.Fatal(e)
			}
			m[name] = &fstest.MapFile{Data: b}
		}
		return m
	}
	if err := migrate(ctx, db, subset(14)); err != nil {
		t.Fatal(err)
	}
	execSQL(t, db, "INSERT INTO categories(id,code,name,archived) VALUES(1,'c','C',0)")
	s := &Store{db: db}
	candidate := testCDB("legacy-nul", 1, "110")
	candidate.Method = domain.ValuationMANUAL
	candidate.Contract = nil
	created, err := s.Investments().Create(ctx, candidate)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("INSERT INTO manual_cdb_terms(investment_id,rate_input_text) VALUES(?,?)", created.ID, "1\x002"); err != nil {
		t.Fatal(err)
	}
	if err := migrate(ctx, db, subset(20)); err != nil {
		t.Fatal(err)
	}
	if err := migrate(ctx, db, migrations); err != nil {
		t.Fatal(err)
	}
	execSQL(t, db, "PRAGMA recursive_triggers=OFF")
	r := ManualCDBRevision{Version: 1, Terms: domain.Contract{Kind: domain.AssetCDB, Rate: "0"}, Reason: "Correção", Origin: "Documento"}
	if err := s.ReviseManualCDB(ctx, created.ID, r); err != nil {
		t.Fatal(err)
	}
	r2 := r
	r2.Version = 2
	r2.Terms.Rate = ""
	if err := s.ReviseManualCDB(ctx, created.ID, r2); err != nil {
		t.Fatal(err)
	}
	if err := s.ReviseManualCDB(ctx, created.ID, r); err != nil {
		t.Fatalf("retry: %v", err)
	}
	bad := r
	bad.Terms.Rate = "1"
	if err := s.ReviseManualCDB(ctx, created.ID, bad); !errors.Is(err, app.ErrConflict) {
		t.Fatalf("conflict: %v", err)
	}
	bad.Version = 4
	if err := s.ReviseManualCDB(ctx, created.ID, bad); !errors.Is(err, app.ErrConflict) {
		t.Fatalf("sequence: %v", err)
	}
	history, err := s.ManualCDBRevisionHistory(ctx, created.ID)
	if err != nil || len(history) != 2 || history[0].Terms.Rate != "0" || history[1].Terms.Rate != "" {
		t.Fatalf("history: %+v %v", history, err)
	}
	var original string
	if err := db.QueryRow("SELECT rate_input_text FROM manual_cdb_terms WHERE investment_id=?", created.ID).Scan(&original); err != nil || original != "1\x002" {
		t.Fatalf("original: %q %v", original, err)
	}
	ordinary := testCDB("ordinary", 1, "110")
	ordinary.Method = domain.ValuationMANUAL
	ordinary.Contract = &domain.Contract{Kind: domain.AssetCDB, Issuer: "Banco"}
	other, err := s.Investments().Create(ctx, ordinary)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.ReviseManualCDB(ctx, other.ID, r); err != nil {
		t.Fatal(err)
	}
	retried, err := s.Investments().Create(ctx, ordinary)
	if err != nil || retried.ID != other.ID {
		t.Fatalf("original creation retry: %+v %v", retried, err)
	}
	for _, q := range []string{"UPDATE manual_cdb_term_revisions SET reason='x'", "DELETE FROM manual_cdb_term_revisions", "INSERT OR REPLACE INTO manual_cdb_term_revisions(investment_id,version,reason,origin) VALUES(1,1,'x','x')"} {
		if _, err := db.Exec(q); err == nil {
			t.Fatalf("mutable: %s", q)
		}
	}
}
