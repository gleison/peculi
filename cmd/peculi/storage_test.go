package main

import (
	"context"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/gleison/peculi/internal/config"
	"github.com/gleison/peculi/internal/storage"
)

func startupTempDir(t *testing.T) string {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return root
}

func assertPoolClosed(t *testing.T, database string) {
	t.Helper()
	for _, suffix := range []string{"-wal", "-shm"} {
		if _, err := os.Stat(database + suffix); !os.IsNotExist(err) {
			t.Fatalf("last connection not closed (%s): %v", suffix, err)
		}
	}
}

func TestRunStorageLifecycleAndSafeMethods(t *testing.T) {
	listener := listen(t)
	authority := listener.Addr().String()
	port := strconv.Itoa(listener.Addr().(*net.TCPAddr).Port)
	listener.Close()
	filename := filepath.Join(startupTempDir(t), "run", "startup.db")
	lookup := func(key string) (string, bool) {
		switch key {
		case "PECULI_DB_PATH":
			return filename, true
		case "PECULI_PORT":
			return port, true
		default:
			return "", false
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	result := make(chan error, 1)
	go func() { result <- run(ctx, lookup) }()
	transport := &http.Transport{Proxy: nil}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, Timeout: time.Second}
	deadline := time.Now().Add(5 * time.Second)
	for {
		response, err := client.Get("http://" + authority + "/")
		if err == nil {
			io.Copy(io.Discard, response.Body)
			response.Body.Close()
			if response.StatusCode != http.StatusOK {
				t.Fatal(response.Status)
			}
			break
		}
		select {
		case err := <-result:
			t.Fatalf("startup: %v", err)
		default:
		}
		if time.Now().After(deadline) {
			t.Fatal("startup timeout")
		}
		time.Sleep(10 * time.Millisecond)
	}
	response, err := client.Head("http://" + authority + "/")
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatal(response.Status)
	}
	cancel()
	if err := waitResult(t, result); err != nil {
		t.Fatal(err)
	}
	assertPoolClosed(t, filename)
	cfg, err := config.Load(lookup)
	if err != nil {
		t.Fatal(err)
	}
	store, err := storage.Open(context.Background(), cfg.DatabasePath())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	categories, err := store.Categories().List(context.Background())
	if err != nil || len(categories) != 0 {
		t.Fatal("safe methods wrote business data")
	}
}

func TestRunStorageFailureSanitized(t *testing.T) {
	filename := filepath.Join(startupTempDir(t), "corrupt.db")
	if err := os.WriteFile(filename, []byte("synthetic private contents"), 0600); err != nil {
		t.Fatal(err)
	}
	err := run(context.Background(), func(key string) (string, bool) { return filename, key == "PECULI_DB_PATH" })
	if err != storage.ErrOpen {
		t.Fatalf("unexpected storage error: %v", err)
	}
	assertPoolClosed(t, filename)
}
