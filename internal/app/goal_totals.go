package app

import (
	"context"

	"github.com/gleison/peculi/internal/domain"
)

// GoalTotals sums persisted goal facts independently per currency, including archived
// categories. Absent goals do not create a currency entry; failures return no totals.
func GoalTotals(ctx context.Context, repository CategoryRepository) (map[domain.Currency]domain.Decimal, error) {
	categories, err := repository.List(ctx)
	if err != nil {
		return nil, err
	}
	totals := make(map[domain.Currency]domain.Decimal)
	for _, category := range categories {
		if err := category.Validate(); err != nil {
			return nil, err
		}
		if category.Goal == nil {
			continue
		}
		value, err := category.Goal.Total.Decimal()
		if err != nil {
			return nil, err
		}
		currency := category.Goal.Currency
		if total, present := totals[currency]; present {
			value, err = total.Add(value)
			if err != nil {
				return nil, err
			}
		}
		totals[currency] = value
	}
	return totals, nil
}
