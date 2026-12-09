package main

import (
	"context"
	"io"
	"net"
	"net/http"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

func waitResult(t *testing.T, result <-chan error) error {
	t.Helper()
	select {
	case err := <-result:
		return err
	case <-time.After(3 * time.Second):
		t.Fatal("server did not terminate")
		return nil
	}
}

func listen(t *testing.T) net.Listener {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	return l
}

func await(t *testing.T, event <-chan struct{}) {
	t.Helper()
	select {
	case <-event:
	case <-time.After(3 * time.Second):
		t.Fatal("event timeout")
	}
}

func TestGracefulShutdownDrainsActiveRequest(t *testing.T) {
	l := listen(t)
	started, release, finished := make(chan struct{}), make(chan struct{}), make(chan struct{})
	defer close(release)
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-release
		_, _ = io.WriteString(w, "drained")
	})}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	result := make(chan error, 1)
	go func() { result <- serve(ctx, server, l, time.Second) }()
	clientResult := make(chan error, 1)
	transport := &http.Transport{Proxy: nil}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, Timeout: 2 * time.Second}
	go func() {
		defer close(finished)
		response, err := client.Get("http://" + l.Addr().String())
		if err == nil {
			defer response.Body.Close()
			var body []byte
			body, err = io.ReadAll(response.Body)
			if err == nil && string(body) != "drained" {
				err = io.ErrUnexpectedEOF
			}
		}
		clientResult <- err
	}()
	await(t, started)
	cancel()
	// Wait for the listener to close, proving shutdown started, not just cancellation.
	deadline := time.Now().Add(time.Second)
	for {
		connection, err := net.DialTimeout("tcp", l.Addr().String(), 20*time.Millisecond)
		if err != nil {
			break
		}
		connection.Close()
		if time.Now().After(deadline) {
			t.Fatal("listener still accepting during shutdown")
		}
		time.Sleep(time.Millisecond)
	}
	select {
	case err := <-result:
		t.Fatalf("returned before drain: %v", err)
	default:
	}
	// Sending rather than closing leaves the deferred close safe on test failure.
	release <- struct{}{}
	await(t, finished)
	if err := <-clientResult; err != nil {
		t.Fatalf("active request failed: %v", err)
	}
	if err := waitResult(t, result); err != nil {
		t.Fatal(err)
	}
}

func TestShutdownDeadlineForceClosesConnections(t *testing.T) {
	l := listen(t)
	started, disconnected := make(chan struct{}), make(chan struct{})
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-r.Context().Done()
		close(disconnected)
	})}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	result := make(chan error, 1)
	go func() { result <- serve(ctx, server, l, 30*time.Millisecond) }()
	clientResult := make(chan error, 1)
	transport := &http.Transport{Proxy: nil}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, Timeout: 2 * time.Second}
	go func() {
		response, err := client.Get("http://" + l.Addr().String())
		if response != nil {
			response.Body.Close()
		}
		clientResult <- err
	}()
	await(t, started)
	cancel()
	if err := waitResult(t, result); err == nil || err.Error() != "HTTP shutdown failed" {
		t.Fatalf("expected sanitized shutdown failure, got %v", err)
	}
	await(t, disconnected)
	if err := waitResult(t, clientResult); err == nil {
		t.Fatal("force-closed request unexpectedly succeeded")
	}
}

func TestServeAndStartupFailuresAreSanitized(t *testing.T) {
	l := listen(t)
	l.Close()
	if err := serve(context.Background(), &http.Server{}, l, shutdownTimeout); err == nil || err.Error() != "HTTP serve failed" {
		t.Fatalf("expected sanitized serve failure: %v", err)
	}
	if shutdownTimeout != 5*time.Second {
		t.Fatal("wrong production shutdown timeout")
	}
	if err := run(context.Background(), func(key string) (string, bool) { return "SYNTHETIC_PROVIDER_SENTINEL", key == "PECULI_HOST" }); err == nil || err.Error() != "invalid PECULI_HOST" {
		t.Fatal("invalid config accepted/leaked")
	}
	occupied := listen(t)
	port := strconv.Itoa(occupied.Addr().(*net.TCPAddr).Port)
	database := filepath.Join(startupTempDir(t), "startup.db")
	if err := run(context.Background(), func(key string) (string, bool) {
		switch key {
		case "PECULI_PORT":
			return port, true
		case "PECULI_DB_PATH":
			return database, true
		default:
			return "", false
		}
	}); err == nil || err.Error() != "listener startup failed" {
		t.Fatalf("bind error not sanitized: %v", err)
	}
	assertPoolClosed(t, database)
}

func TestAlreadyCanceledRunContext(t *testing.T) {
	l := listen(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := serve(ctx, &http.Server{}, l, shutdownTimeout); err != nil {
		t.Fatal(err)
	}
	if connection, err := net.DialTimeout("tcp", l.Addr().String(), time.Second); err == nil {
		connection.Close()
		t.Fatal("listener leaked")
	}
}
