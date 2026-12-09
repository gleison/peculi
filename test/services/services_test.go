package test

import (
	"slices"
	"testing"
	"time"

	"github.com/gleison/peculi/internal/model"
	"github.com/gleison/peculi/internal/service"
	test "github.com/gleison/peculi/test/data"
)

func TestAveragePrice(t *testing.T) {
	var expected float32 = 57.33
	got := service.AveragePrice(test.Trades)
	if expected != got {
		t.Errorf("got %f, expected %f", got, expected)
	}
}

func TestAveragePricePreservesInputAndSameDayOrder(t *testing.T) {
	day := time.Date(2025, 1, 2, 0, 0, 0, 0, time.UTC)
	trades := []model.Trade{
		{Date: day, Operation: model.SELL, Quantity: 1},
		{Date: day.AddDate(0, 0, -1), Operation: model.BUY, Quantity: 2, Cost: 20},
		{Date: day, Operation: model.BUY, Quantity: 1, Cost: 20},
	}
	original := slices.Clone(trades)
	if got := service.AveragePrice(trades); got != 15 {
		t.Errorf("got %v, expected 15", got)
	}
	if !slices.Equal(trades, original) {
		t.Error("AveragePrice changed the input order")
	}
}
