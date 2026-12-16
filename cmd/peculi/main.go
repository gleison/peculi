package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/gleison/peculi/internal/app"
	"github.com/gleison/peculi/internal/config"
	localhttp "github.com/gleison/peculi/internal/http"
	"github.com/gleison/peculi/internal/storage"
)

const shutdownTimeout = 5 * time.Second

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := run(ctx, os.LookupEnv)
	stop()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(ctx context.Context, lookup func(string) (string, bool)) (result error) {
	cfg, err := config.Load(lookup)
	if err != nil {
		return err
	}
	store, err := storage.Open(ctx, cfg.DatabasePath())
	if err != nil {
		return err
	}
	defer func() {
		if err := store.Close(); err != nil && result == nil {
			result = err
		}
	}()
	investmentService := app.NewInvestmentService(store.Investments())
	movementService := app.NewMovementService(store.Movements(), store.Investments())
	incomeService := app.NewIncomeService(store.Incomes())
	handler, err := localhttp.NewHandlerWithIncome(cfg, nil, app.NewCategoryService(store.Categories()), investmentService, incomeService, movementService)
	if err != nil {
		return errors.New("HTTP initialization failed")
	}
	listener, err := net.Listen("tcp", cfg.Authority())
	if err != nil {
		return errors.New("listener startup failed")
	}
	return serve(ctx, localhttp.NewServer(cfg, handler), listener, shutdownTimeout)
}

// Shutdown needs an uncanceled context to drain active work before force-close.
func serve(ctx context.Context, server *http.Server, listener net.Listener, timeout time.Duration) error {
	defer listener.Close()
	defer server.Close()
	result := make(chan error, 1)
	go func() { result <- server.Serve(listener) }()
	select {
	case err := <-result:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return errors.New("HTTP serve failed")
	case <-ctx.Done():
		drain, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		if err := server.Shutdown(drain); err != nil {
			_ = server.Close()
			<-result
			return errors.New("HTTP shutdown failed")
		}
		if err := <-result; err != nil && !errors.Is(err, http.ErrServerClosed) {
			return errors.New("HTTP serve failed")
		}
		return nil
	}
}
