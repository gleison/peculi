package service

import (
	"math"
	"sort"

	"github.com/gleison/peculi/internal/model"
)

func AveragePrice(trades []model.Trade) float32 {
	trades = append([]model.Trade(nil), trades...)
	sort.Stable(ByDate(trades))
	var totalQuantity uint16 = 0
	var totalCost float32 = 0.0
	for _, trade := range trades {
		switch trade.Operation {
		case model.BUY:
			totalCost += trade.Cost
			totalQuantity += trade.Quantity
		case model.SELL:
			partialAveragePrice := totalCost / float32(totalQuantity)
			totalCost -= float32(trade.Quantity) * partialAveragePrice
			totalQuantity -= trade.Quantity
		}
	}
	averagePrice := totalCost / float32(totalQuantity)
	return roundTwoDecimals(averagePrice)
}

func roundTwoDecimals(f float32) float32 {
	return float32(math.Round(float64(f)*100) / 100)
}

type ByDate []model.Trade

func (trades ByDate) Len() int {
	return len(trades)
}

func (trades ByDate) Less(i, j int) bool {
	return trades[i].Date.Before(trades[j].Date)
}

func (trades ByDate) Swap(i, j int) {
	trades[i], trades[j] = trades[j], trades[i]
}
