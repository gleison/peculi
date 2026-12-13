package storage

import (
	"context"
	"errors"
	"github.com/gleison/peculi/internal/app"
	"github.com/gleison/peculi/internal/domain"
	"sync"
	"testing"
)

func movementForStorage(id string, investment int64, typ domain.MovementType, order int64, qty, gross string) domain.Movement {
	return domain.Movement{InvestmentID: investment, Source: "manual", ExternalID: id, Type: typ, EffectiveDate: "2025-01-01", Order: order, Quantity: domain.Quantity(qty), Gross: domain.Money(gross), Currency: domain.BRL}
}
func TestMovementCurrencyMustMatchInvestmentAssetInSQLite(t *testing.T) {
	store := openTestStore(t)
	category := newAssetCategory(t, store, "movement-currency")
	investment, err := store.Investments().Create(context.Background(), domain.Investment{Code: "currency", CategoryID: category.ID, State: domain.InvestmentOpen, Method: domain.ValuationMANUAL, Asset: domain.Asset{Class: domain.AssetETF, Name: "ETF", Currency: domain.BRL}})
	if err != nil {
		t.Fatal(err)
	}
	_, err = store.db.Exec(`INSERT INTO movements(id,investment_id,source,external_id,movement_type,effective_date,movement_order,quantity,gross,currency) VALUES(?,?,?,?,?,?,?,?,?,?)`, 901, investment.ID, "manual", "wrong-currency", "COMPRA", "2025-01-01", 1, "1", "10", "USD")
	if err == nil {
		t.Fatal("inconsistent currency accepted by SQLite")
	}
}

func TestMovementPositionRejectsOutrosAssetClass(t *testing.T) {
	store := openTestStore(t)
	category := newAssetCategory(t, store, "unsupported-movement")
	investment, err := store.Investments().Create(context.Background(), domain.Investment{Code: "outros", CategoryID: category.ID, State: domain.InvestmentOpen, Method: domain.ValuationMANUAL, Asset: domain.Asset{Class: domain.AssetOUTROS, Name: "Outro", Currency: domain.BRL}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Movements().Position(context.Background(), investment.ID); !errors.Is(err, app.ErrInvalidMovement) {
		t.Fatalf("unsupported position err=%v", err)
	}
	if _, err := store.Movements().ListMovements(context.Background(), investment.ID); !errors.Is(err, app.ErrInvalidMovement) {
		t.Fatalf("unsupported list err=%v", err)
	}
}

func TestMovementRepositoryConcurrentIdempotentCreate(t *testing.T) {
	store := openTestStore(t)
	category := newAssetCategory(t, store, "concurrent-movements")
	investment, err := store.Investments().Create(context.Background(), domain.Investment{Code: "concurrent", CategoryID: category.ID, State: domain.InvestmentOpen, Method: domain.ValuationMANUAL, Asset: domain.Asset{Class: domain.AssetETF, Name: "ETF", Currency: domain.BRL}})
	if err != nil {
		t.Fatal(err)
	}
	candidate := movementForStorage("same", investment.ID, domain.MovementPurchase, 1, "1", "10")
	const workers = 8
	results := make(chan domain.Movement, workers)
	errorsCh := make(chan error, workers)
	var group sync.WaitGroup
	for i := 0; i < workers; i++ {
		group.Add(1)
		go func() {
			defer group.Done()
			value, createErr := store.Movements().CreateMovement(context.Background(), candidate)
			results <- value
			errorsCh <- createErr
		}()
	}
	group.Wait()
	close(results)
	close(errorsCh)
	for err := range errorsCh {
		if err != nil {
			t.Fatalf("concurrent retry failed: %v", err)
		}
	}
	var ids []int64
	for value := range results {
		ids = append(ids, value.ID)
	}
	if len(ids) != workers {
		t.Fatalf("results=%d", len(ids))
	}
	for _, id := range ids {
		if id != ids[0] {
			t.Fatalf("ids=%v", ids)
		}
	}
	items, err := store.Movements().ListMovements(context.Background(), investment.ID)
	if err != nil || len(items) != 1 {
		t.Fatalf("items=%#v err=%v", items, err)
	}
}

func TestMovementRepositoryIsIdempotentAndRejectsShortPosition(t *testing.T) {
	store := openTestStore(t)
	defer store.Close()
	category := newAssetCategory(t, store, "movements")
	investment, err := store.Investments().Create(context.Background(), domain.Investment{Code: "shares", CategoryID: category.ID, State: domain.InvestmentOpen, Method: domain.ValuationMANUAL, Asset: domain.Asset{Class: domain.AssetETF, Name: "ETF", Currency: domain.BRL}})
	if err != nil {
		t.Fatal(err)
	}
	repo := store.Movements()
	buy := movementForStorage("buy-1", investment.ID, domain.MovementPurchase, 1, "2.5", "250")
	first, err := repo.CreateMovement(context.Background(), buy)
	if err != nil {
		t.Fatal(err)
	}
	retry, err := repo.CreateMovement(context.Background(), buy)
	if err != nil || retry.ID != first.ID {
		t.Fatalf("retry=%#v err=%v", retry, err)
	}
	changed := buy
	changed.Gross = "251"
	if _, err := repo.CreateMovement(context.Background(), changed); !errors.Is(err, app.ErrConflict) {
		t.Fatalf("changed retry=%v", err)
	}
	sale := movementForStorage("sale-1", investment.ID, domain.MovementSale, 2, "2.5", "1")
	if _, err := repo.CreateMovement(context.Background(), sale); err != nil {
		t.Fatal(err)
	}
	short := movementForStorage("sale-2", investment.ID, domain.MovementSale, 3, "0.1", "1")
	if _, err := repo.CreateMovement(context.Background(), short); !errors.Is(err, app.ErrShortPosition) {
		t.Fatalf("short=%v", err)
	}
	position, err := repo.Position(context.Background(), investment.ID)
	if err != nil || position.Quantity.String() != "0" || position.Cost.String() != "0" {
		t.Fatalf("position=%v err=%v", position, err)
	}
}
