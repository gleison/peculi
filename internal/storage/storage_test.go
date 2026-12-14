package storage

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/gleison/peculi/internal/config"
	"github.com/gleison/peculi/internal/domain"
)

func tempDir(t *testing.T) string {
	t.Helper()
	path, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return path
}

func testPath(t *testing.T, filename string) config.DatabasePath {
	t.Helper()
	path, err := config.ParseDatabasePath(filename)
	if err != nil {
		t.Fatal(err)
	}
	return path
}

func openTestStore(t *testing.T) *Store {
	t.Helper()
	store, err := Open(context.Background(), testPath(t, filepath.Join(tempDir(t), "data", "test.db")))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := store.Close(); err != nil {
			t.Error(err)
		}
	})
	return store
}

func rawTestDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", databaseDSN(filepath.Join(tempDir(t), "test.db")))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func execSQL(t *testing.T, db *sql.DB, query string, args ...any) {
	t.Helper()
	if _, err := db.Exec(query, args...); err != nil {
		t.Fatal(err)
	}
}

func assertCount(t *testing.T, db *sql.DB, table string, want int) {
	t.Helper()
	// Only test-owned constant table identifiers are used here.
	var count int
	if err := db.QueryRow("SELECT count(*) FROM " + table).Scan(&count); err != nil || count != want {
		t.Fatalf("%s count=%d want=%d: %v", table, count, want, err)
	}
}

func firstMigration(t *testing.T) fstest.MapFS {
	t.Helper()
	data, err := migrations.ReadFile("migrations/001_categories.sql")
	if err != nil {
		t.Fatal(err)
	}
	return fstest.MapFS{"migrations/001_categories.sql": &fstest.MapFile{Data: data}}
}

func twoMigrations(t *testing.T) fstest.MapFS {
	t.Helper()
	first, err := migrations.ReadFile("migrations/001_categories.sql")
	if err != nil {
		t.Fatal(err)
	}
	second, err := migrations.ReadFile("migrations/002_goals.sql")
	if err != nil {
		t.Fatal(err)
	}
	return fstest.MapFS{"migrations/001_categories.sql": &fstest.MapFile{Data: first}, "migrations/002_goals.sql": &fstest.MapFile{Data: second}}
}

func TestGeneratedColumnVersionGate(t *testing.T) {
	for _, tc := range []struct {
		version string
		want    bool
	}{{"3.30.9", false}, {"3.31.0", true}, {"3.40.1", true}, {"4.0.0", true}, {"unknown", false}} {
		if got := supportsGeneratedColumns(tc.version); got != tc.want {
			t.Errorf("supportsGeneratedColumns(%q)=%v want %v", tc.version, got, tc.want)
		}
	}
}

func TestNewDatabaseAndUpgrade(t *testing.T) {
	store := openTestStore(t)
	assertCount(t, store.db, "schema_migrations", 21)
	assertCount(t, store.db, "categories", 0)
	assertCount(t, store.db, "category_goals", 0)
	db := rawTestDB(t)
	if err := migrate(context.Background(), db, firstMigration(t)); err != nil {
		t.Fatal(err)
	}
	if err := migrate(context.Background(), db, twoMigrations(t)); err != nil {
		t.Fatal(err)
	}
	execSQL(t, db, "INSERT INTO categories(id,code,name,archived) VALUES (7,?,?,?)", "original", "Preserved", true)
	execSQL(t, db, "INSERT INTO category_goals(category_id,total,currency,target_date) VALUES (7,?,?,?)", "123.45", "USD", "2030-04-05")
	if err := migrate(context.Background(), db, migrations); err != nil {
		t.Fatal(err)
	}
	assertCount(t, db, "schema_migrations", 21)
	var code, name, currency, total, date string
	var archived bool
	if err := db.QueryRow(`SELECT c.code,c.name,c.archived,g.total,g.currency,g.target_date FROM categories c JOIN category_goals g ON g.category_id=c.id WHERE c.id=7`).Scan(&code, &name, &archived, &total, &currency, &date); err != nil || code != "original" || name != "Preserved" || !archived || total != "123.45" || currency != "USD" || date != "2030-04-05" {
		t.Fatalf("upgrade changed category/goal data: %q %q %v %q %q %q %v", code, name, archived, total, currency, date, err)
	}
	if err := migrate(context.Background(), db, migrations); err != nil {
		t.Fatal(err)
	}
	assertCount(t, db, "categories", 1)
}

func TestMigrationWholeChainRollback(t *testing.T) {
	db := rawTestDB(t)
	if err := migrate(context.Background(), db, firstMigration(t)); err != nil {
		t.Fatal(err)
	}
	execSQL(t, db, "INSERT INTO categories(code,name,archived) VALUES ('original','Before',0)")
	source := firstMigration(t)
	source["migrations/002_change.sql"] = &fstest.MapFile{Data: []byte("UPDATE categories SET name='After'; CREATE TABLE partial(value TEXT);")}
	source["migrations/003_fail.sql"] = &fstest.MapFile{Data: []byte("CREATE TABLE also_partial(value TEXT); INSERT INTO missing_table VALUES (1);")}
	if err := migrate(context.Background(), db, source); err == nil {
		t.Fatal("failed migration accepted")
	}
	assertCount(t, db, "schema_migrations", 1)
	var name string
	if err := db.QueryRow("SELECT name FROM categories").Scan(&name); err != nil || name != "Before" {
		t.Fatal("data not rolled back")
	}
	for _, table := range []string{"partial", "also_partial"} {
		var count int
		if err := db.QueryRow("SELECT count(*) FROM sqlite_schema WHERE name=?", table).Scan(&count); err != nil || count != 0 {
			t.Fatal("DDL not rolled back")
		}
	}
	fresh := rawTestDB(t)
	source["migrations/002_change.sql"] = &fstest.MapFile{Data: []byte("CREATE TABLE partial(value TEXT);")}
	if err := migrate(context.Background(), fresh, source); err == nil {
		t.Fatal("failed fresh chain accepted")
	}
	var count int
	if err := fresh.QueryRow("SELECT count(*) FROM sqlite_schema WHERE name NOT LIKE 'sqlite_%'").Scan(&count); err != nil || count != 0 {
		t.Fatalf("fresh failure left schema: %d %v", count, err)
	}
}

func TestRejectInvalidMigrationSequences(t *testing.T) {
	for _, versions := range [][]int{{2}, {1, 3}, {1, 2, 4}} {
		t.Run(fmt.Sprint(versions), func(t *testing.T) {
			db := rawTestDB(t)
			execSQL(t, db, "CREATE TABLE schema_migrations(version INTEGER PRIMARY KEY)")
			for _, version := range versions {
				execSQL(t, db, "INSERT INTO schema_migrations VALUES (?)", version)
			}
			if err := migrate(context.Background(), db, migrations); err == nil {
				t.Fatal("invalid recorded versions accepted")
			}
			assertCount(t, db, "schema_migrations", len(versions))
		})
	}
	for _, source := range []fstest.MapFS{
		{},
		{"migrations/002_gap.sql": &fstest.MapFile{Data: []byte("SELECT 1;")}},
		{"migrations/001_a.sql": &fstest.MapFile{Data: []byte("SELECT 1;")}, "migrations/001_b.sql": &fstest.MapFile{Data: []byte("SELECT 1;")}},
		{"migrations/001_empty.sql": &fstest.MapFile{Data: []byte(" ")}},
	} {
		if err := migrate(context.Background(), rawTestDB(t), source); err == nil {
			t.Fatal("invalid migration files accepted")
		}
	}
}

func TestEveryPhysicalConnectionPolicy(t *testing.T) {
	store := openTestStore(t)
	if store.db.Stats().MaxOpenConnections != maxConnections || maxConnections != 4 || busyTimeoutMS != 5000 {
		t.Fatal("pool/timeout policy changed")
	}
	var connections []*sql.Conn
	defer func() {
		for _, conn := range connections {
			conn.Close()
		}
	}()
	for i := 0; i < maxConnections; i++ {
		conn, err := store.db.Conn(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		connections = append(connections, conn)
	}
	check := func(conn *sql.Conn) {
		t.Helper()
		for _, item := range []struct {
			pragma string
			want   any
		}{{"foreign_keys", 1}, {"busy_timeout", busyTimeoutMS}, {"journal_mode", "wal"}} {
			var actual any
			if err := conn.QueryRowContext(context.Background(), "PRAGMA "+item.pragma).Scan(&actual); err != nil {
				t.Fatal(err)
			}
			switch expected := item.want.(type) {
			case int:
				if actual != int64(expected) {
					t.Fatalf("%s=%v", item.pragma, actual)
				}
			case string:
				if actual != expected {
					t.Fatalf("%s=%v", item.pragma, actual)
				}
			}
		}
		if _, err := conn.ExecContext(context.Background(), "INSERT INTO category_goals(category_id,total,currency) VALUES (98765,'1.00','BRL')"); err == nil {
			t.Fatal("FK disabled")
		}
	}
	for _, conn := range connections {
		check(conn)
	}
	// All four connections are leased: the bounded pool must not create a fifth.
	limited, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	if extra, err := store.db.Conn(limited); !errors.Is(err, context.DeadlineExceeded) {
		if extra != nil {
			extra.Close()
		}
		t.Fatalf("pool exceeded bound: %v", err)
	}
	// Force discard, not merely return to idle; the next lease is a new physical connection.
	if err := connections[0].Raw(func(any) error { return driver.ErrBadConn }); !errors.Is(err, driver.ErrBadConn) {
		t.Fatal(err)
	}
	replacement, err := store.db.Conn(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer replacement.Close()
	check(replacement)
}

func TestBusyTimeoutWaitsForCompetingHandle(t *testing.T) {
	filename := filepath.Join(tempDir(t), "busy.db")
	path := testPath(t, filename)
	one, err := Open(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	defer one.Close()
	two, err := Open(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	defer two.Close()
	tx, err := one.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	result := make(chan error, 1)
	go func() {
		_, err := two.Categories().Create(context.Background(), domain.Category{Code: "wait", Name: "Wait"})
		result <- err
	}()
	select {
	case err := <-result:
		t.Fatalf("writer did not wait: %v", err)
	case <-time.After(100 * time.Millisecond):
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-result:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(6 * time.Second):
		t.Fatal("writer never resumed")
	}
}

func TestConcurrentOpenMigrateAndWrites(t *testing.T) {
	path := testPath(t, filepath.Join(tempDir(t), "concurrent", "db"))
	var wg sync.WaitGroup
	results := make(chan error, 12)
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			store, err := Open(context.Background(), path)
			if err != nil {
				results <- err
				return
			}
			defer store.Close()
			_, err = store.Categories().Create(context.Background(), domain.Category{Code: fmt.Sprint(i), Name: "Concurrent"})
			results <- err
		}(i)
	}
	wg.Wait()
	close(results)
	for err := range results {
		if err != nil {
			t.Fatal(err)
		}
	}
	store, err := Open(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	assertCount(t, store.db, "schema_migrations", 21)
	assertCount(t, store.db, "categories", 12)
}

func TestMigrationProcessHelper(t *testing.T) {
	filename := os.Getenv("PECULI_STORAGE_TEST_PATH")
	if filename == "" {
		return
	}
	store, err := Open(context.Background(), testPath(t, filename))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if _, err := store.Categories().Create(context.Background(), domain.Category{Code: os.Getenv("PECULI_STORAGE_TEST_CODE"), Name: "Process"}); err != nil {
		t.Fatal(err)
	}
}

func TestConcurrentProcesses(t *testing.T) {
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	filename := filepath.Join(tempDir(t), "processes", "db")
	var wg sync.WaitGroup
	failures := make(chan string, 4)
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			command := exec.CommandContext(ctx, executable, "-test.run=^TestMigrationProcessHelper$", "-test.timeout=20s")
			command.Env = append(os.Environ(), "PECULI_STORAGE_TEST_PATH="+filename, "PECULI_STORAGE_TEST_CODE="+fmt.Sprint(i))
			if output, err := command.CombinedOutput(); err != nil {
				failures <- fmt.Sprintf("%v: %s", err, output)
			}
		}(i)
	}
	wg.Wait()
	close(failures)
	for failure := range failures {
		t.Error(failure)
	}
	store, err := Open(context.Background(), testPath(t, filename))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	assertCount(t, store.db, "categories", 4)
	assertCount(t, store.db, "schema_migrations", 21)
}

func TestFileSecurityAndEncodedFilename(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX permissions")
	}
	root := tempDir(t)
	if err := os.Chmod(root, 0755); err != nil {
		t.Fatal(err)
	}
	filename := filepath.Join(root, "private", "nested", "quote '#%&=.db")
	store, err := Open(context.Background(), testPath(t, filename))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	for path, want := range map[string]os.FileMode{root: 0755, filepath.Join(root, "private"): 0700, filepath.Dir(filename): 0700, filename: 0600, filename + "-wal": 0600, filename + "-shm": 0600} {
		info, err := os.Stat(path)
		if err != nil || info.Mode().Perm() != want {
			t.Fatalf("permission %s: %v %v", path, info, err)
		}
	}
	if err := os.Chmod(filename, 0666); err != nil {
		t.Fatal(err)
	}
	second, err := Open(context.Background(), testPath(t, filename))
	if err != nil {
		t.Fatal(err)
	}
	second.Close()
	info, err := os.Stat(filename)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("unsafe existing database not tightened")
	}
}

func TestUnsafeTargetsAndOpenFailureSanitized(t *testing.T) {
	root := tempDir(t)
	filename := filepath.Join(root, "db")
	path := testPath(t, filename)
	// Change filesystem state after validation to exercise the open-time recheck.
	if err := os.Symlink(filepath.Join(root, "other"), filename); err != nil {
		t.Skip("symlinks unavailable")
	}
	if _, err := Open(context.Background(), path); !errors.Is(err, ErrOpen) || strings.Contains(err.Error(), root) {
		t.Fatalf("unsafe path: %v", err)
	}
	if err := os.Remove(filename); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filename, 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(context.Background(), path); !errors.Is(err, ErrOpen) {
		t.Fatal("directory accepted")
	}
	if err := os.Remove(filename); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(root, "other"), filename+"-wal"); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(context.Background(), path); !errors.Is(err, ErrOpen) {
		t.Fatal("symlink sidecar accepted")
	}
	if _, err := Open(context.Background(), config.DatabasePath{}); !errors.Is(err, ErrOpen) {
		t.Fatal("zero path accepted")
	}
	corrupt := filepath.Join(root, "corrupt")
	if err := os.WriteFile(corrupt, []byte("synthetic private contents"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(context.Background(), testPath(t, corrupt)); err != ErrOpen {
		t.Fatalf("corrupt error: %v", err)
	}
}
