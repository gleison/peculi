// Isolated planning probes, not the application's implementation.
package validation

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/cockroachdb/apd/v3"
	_ "modernc.org/sqlite"
)

var decimalContext = apd.Context{Precision: 34, MaxExponent: 100, MinExponent: -100, Traps: apd.DefaultTraps, Rounding: apd.RoundHalfEven}

func decimal(t *testing.T, s string) *apd.Decimal {
	t.Helper()
	d, _, err := apd.NewFromString(s)
	if err != nil {
		t.Fatal(err)
	}
	return d
}
func equal(t *testing.T, got *apd.Decimal, want string) {
	t.Helper()
	if got.Cmp(decimal(t, want)) != 0 {
		t.Fatalf("got %s want %s", got, want)
	}
}
func TestDecimal(t *testing.T) {
	var result apd.Decimal
	if _, err := decimalContext.Add(&result, decimal(t, "0.1"), decimal(t, "0.2")); err != nil {
		t.Fatal(err)
	}
	equal(t, &result, "0.3")
	conditions, err := decimalContext.Quo(&result, decimal(t, "100"), decimal(t, "3"))
	if err != nil || !conditions.Inexact() {
		t.Fatalf("division: %v %v", conditions, err)
	}
	for _, tt := range []struct{ in, want string }{{"1.005", "1.00"}, {"1.015", "1.02"}} {
		if _, err := decimalContext.Quantize(&result, decimal(t, tt.in), -2); err != nil {
			t.Fatal(err)
		}
		equal(t, &result, tt.want)
	}
	var cost, lowered, sum, qty apd.Decimal
	cost.Set(decimal(t, "100"))
	qty.Set(decimal(t, "3"))
	for qty.Sign() > 0 {
		if qty.Cmp(decimal(t, "1")) == 0 {
			lowered.Set(&cost)
		} else if _, err := decimalContext.Quo(&lowered, &cost, &qty); err != nil {
			t.Fatal(err)
		}
		if _, err := decimalContext.Add(&sum, &sum, &lowered); err != nil {
			t.Fatal(err)
		}
		if _, err := decimalContext.Sub(&cost, &cost, &lowered); err != nil {
			t.Fatal(err)
		}
		if _, err := decimalContext.Sub(&qty, &qty, decimal(t, "1")); err != nil {
			t.Fatal(err)
		}
	}
	equal(t, &cost, "0")
	equal(t, &sum, "100")
}

// Mathematical feasibility only: not a bank reconciliation or contractual oracle.
func TestCDIDailyCompounding(t *testing.T) {
	var dailyFactor, result apd.Decimal
	// Synthetic daily CDI 1%, CDB 110%: 1 + (1/100)*(110/100) = 1.011.
	if _, err := decimalContext.Add(&dailyFactor, decimal(t, "1"), decimal(t, "0.011")); err != nil {
		t.Fatal(err)
	}
	result.Set(decimal(t, "10000"))
	for i := 0; i < 2; i++ {
		if _, err := decimalContext.Mul(&result, &result, &dailyFactor); err != nil {
			t.Fatal(err)
		}
	}
	equal(t, &result, "10221.21")
}

func openDB(t *testing.T) *sql.DB {
	t.Helper()
	dsn := "file:" + filepath.ToSlash(filepath.Join(t.TempDir(), "probe.sqlite")) + "?_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(4)
	t.Cleanup(func() { db.Close() })
	if _, err = db.Exec(`CREATE TABLE migration(version INTEGER PRIMARY KEY);
 CREATE TABLE parent(id INTEGER PRIMARY KEY, amount TEXT NOT NULL CHECK(typeof(amount)='text'));
 CREATE TABLE child(id INTEGER PRIMARY KEY, parent_id INTEGER REFERENCES parent(id));
 INSERT INTO migration VALUES(1);`); err != nil {
		t.Fatal(err)
	}
	return db
}
func TestSQLite(t *testing.T) {
	db := openDB(t)
	s := "123456789.12345678"
	if _, err := db.Exec("INSERT INTO parent(id,amount) VALUES(?,?)", 1, s); err != nil {
		t.Fatal(err)
	}
	var got, typ, mode string
	if err := db.QueryRow("SELECT amount,typeof(amount) FROM parent WHERE id=1").Scan(&got, &typ); err != nil {
		t.Fatal(err)
	}
	if got != s || typ != "text" {
		t.Fatalf("round trip %q %q", got, typ)
	}
	equal(t, decimal(t, got), s)
	if err := db.QueryRow("PRAGMA journal_mode").Scan(&mode); err != nil || mode != "wal" {
		t.Fatalf("WAL %s %v", mode, err)
	}
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	if _, err = tx.Exec("INSERT INTO parent VALUES(2,'0.10')"); err != nil {
		t.Fatal(err)
	}
	if _, err = tx.Exec("INSERT INTO parent VALUES(2,'0.20')"); err == nil {
		t.Fatal("duplicate should fail")
	}
	if err = tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	var count int
	if err = db.QueryRow("SELECT count(*) FROM parent WHERE id=2").Scan(&count); err != nil || count != 0 {
		t.Fatalf("rollback %d %v", count, err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	// Hold all connections to verify that pragmas apply on each, not only first.
	var connections []*sql.Conn
	for i := 0; i < 4; i++ {
		c, err := db.Conn(ctx)
		if err != nil {
			t.Fatal(err)
		}
		connections = append(connections, c)
		var fk int
		if err = c.QueryRowContext(ctx, "PRAGMA foreign_keys").Scan(&fk); err != nil || fk != 1 {
			t.Fatalf("foreign_keys %d %v", fk, err)
		}
	}
	for _, c := range connections {
		c.Close()
	}
	if _, err = db.Exec("INSERT INTO child VALUES(1,999)"); err == nil {
		t.Fatal("FK should fail")
	}
}
func TestConcurrentWrites(t *testing.T) {
	db := openDB(t)
	var wg sync.WaitGroup
	fail := make(chan error, 20)
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			_, err := db.Exec("INSERT INTO parent VALUES(?,?)", id, fmt.Sprint(id))
			if err != nil {
				fail <- err
			}
		}(i)
	}
	wg.Wait()
	close(fail)
	for err := range fail {
		t.Error(err)
	}
	var count int
	if err := db.QueryRow("SELECT count(*) FROM parent").Scan(&count); err != nil || count != 20 {
		t.Fatalf("count %d %v", count, err)
	}
}
