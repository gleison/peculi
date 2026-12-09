package storage

import (
	"database/sql"

	"github.com/gleison/peculi/internal/app"
	"github.com/gleison/peculi/internal/domain"
)

func decimalText(value *domain.Decimal) (any, error) {
	if value == nil {
		return nil, nil
	}
	if _, err := domain.ParseDecimal(value.String()); err != nil {
		return nil, app.ErrStorage
	}
	return value.String(), nil
}

func scanDecimalText(text sql.NullString) (*domain.Decimal, error) {
	if !text.Valid {
		return nil, nil
	}
	value, err := domain.ParseDecimal(text.String)
	if err != nil {
		return nil, app.ErrStorage
	}
	return &value, nil
}
