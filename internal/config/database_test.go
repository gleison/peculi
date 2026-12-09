package config

import (
	"os"
	"path/filepath"
	"testing"
)

func databaseTempDir(t *testing.T) string {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return root
}

func TestDatabasePathConfiguration(t *testing.T) {
	cfg, err := Load(lookup(nil))
	expected, _ := filepath.Abs("data/peculi.db")
	if err != nil || cfg.DatabasePath().Filename() != expected {
		t.Fatalf("default: %v", err)
	}
	root := databaseTempDir(t)
	path := filepath.Join(root, "not-created", "local # quote'%.db")
	cfg, err = Load(lookup(map[string]string{"PECULI_DB_PATH": path}))
	if err != nil || cfg.DatabasePath().Filename() != path {
		t.Fatalf("custom: %v", err)
	}
	if _, err := os.Stat(filepath.Dir(path)); !os.IsNotExist(err) {
		t.Fatal("config created directory")
	}
	for _, path := range []string{"", " ", " db", "db ", "file:test.db", "FILE:test.db", ":memory:", "file::memory:?cache=shared", "db?mode=memory", "a\x00b", ".", "..", "/", root, root + "/", filepath.Join(root, "child") + "/.."} {
		if _, err := Load(lookup(map[string]string{"PECULI_DB_PATH": path})); err == nil || err.Error() != "invalid PECULI_DB_PATH" {
			t.Errorf("invalid path not sanitized: %q: %v", path, err)
		}
	}
}

func TestRejectUnsafeExistingPaths(t *testing.T) {
	root := databaseTempDir(t)
	file := filepath.Join(root, "file")
	if err := os.WriteFile(file, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := ParseDatabasePath(filepath.Join(file, "child.db")); err == nil {
		t.Fatal("non-directory ancestor")
	}
	if err := os.Symlink(file, filepath.Join(root, "link")); err != nil {
		t.Skip("symlinks unavailable")
	}
	if _, err := ParseDatabasePath(filepath.Join(root, "link")); err == nil {
		t.Fatal("symlink database")
	}
	if err := os.Symlink(root, filepath.Join(root, "dirlink")); err != nil {
		t.Fatal(err)
	}
	if _, err := ParseDatabasePath(filepath.Join(root, "dirlink", "db")); err == nil {
		t.Fatal("symlink ancestor")
	}
}
