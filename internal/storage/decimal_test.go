package storage

import (
	"context"
	"database/sql"
	"strings"
	"testing"

	"github.com/gleison/peculi/internal/app"
	"github.com/gleison/peculi/internal/domain"
)

func internalDecimal(t *testing.T, text string) domain.Decimal {
	t.Helper()
	value, err := domain.ParseDecimal(text)
	if err != nil {
		t.Fatal(err)
	}
	return value
}
func TestDecimalCodecSQLiteRoundTrips(t *testing.T) {
	store := openTestStore(t)
	// A test-only table, not a speculative production financial schema.
	execSQL(t, store.db, "CREATE TABLE decimal_probe(id INTEGER PRIMARY KEY, value TEXT) STRICT")
	typed := []interface {
		Decimal() (domain.Decimal, error)
	}{
		domain.Money("999999999999999.99"), domain.Money("0.00"), domain.Quantity("123456789012.12345678"), domain.Price("12.12345678"), domain.Rate("110.123456"), domain.FX("5.12345678"),
	}
	values := []*domain.Decimal{nil}
	for _, input := range typed {
		value, err := input.Decimal()
		if err != nil {
			t.Fatal(err)
		}
		values = append(values, &value)
	}
	third, err := internalDecimal(t, "1").Quo(internalDecimal(t, "3"))
	if err != nil {
		t.Fatal(err)
	}
	values = append(values, &third)
	for _, text := range []string{"1" + strings.Repeat("0", 100), strings.Repeat("9", 34) + strings.Repeat("0", 67), "0." + strings.Repeat("0", 99) + "1", "0." + strings.Repeat("0", 99) + "1234567890123456789012345678901234", "1.000000000000000000000000000000000"} {
		input := internalDecimal(t, text)
		values = append(values, &input)
		calculated, err := input.Mul(internalDecimal(t, "1"))
		if err != nil {
			t.Fatal(err)
		}
		values = append(values, &calculated)
	}
	for id, value := range values {
		encoded, err := decimalText(value)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := store.db.Exec("INSERT INTO decimal_probe(id,value) VALUES(?,?)", id, encoded); err != nil {
			t.Fatal(err)
		}
		var text sql.NullString
		var kind string
		if err := store.db.QueryRow("SELECT value,typeof(value) FROM decimal_probe WHERE id=?", id).Scan(&text, &kind); err != nil {
			t.Fatal(err)
		}
		decoded, err := scanDecimalText(text)
		if err != nil {
			t.Fatal(err)
		}
		if value == nil {
			if decoded != nil || kind != "null" {
				t.Fatal("absence became zero")
			}
			continue
		}
		if decoded == nil || decoded.String() != value.String() || kind != "text" {
			t.Fatalf("TEXT lost: %v %v %s", value, decoded, kind)
		}
		if _, err := domain.ParseDecimal(decoded.String()); err != nil {
			t.Fatal("codec parse closure", err)
		}
		comparison, err := decoded.Cmp(*value)
		if err != nil || comparison != 0 {
			t.Fatal("numeric value changed")
		}
	}
}
func TestDecimalCodecSanitizedFailures(t *testing.T) {
	store := openTestStore(t)
	execSQL(t, store.db, "CREATE TABLE malformed_decimal(value TEXT) STRICT")
	for _, text := range []string{"private-invalid-value", "", "NaN", "Inf", "1e2", "01", "1.0000000000000000000000000000000000", "1" + strings.Repeat("0", 101), "0." + strings.Repeat("0", 100) + "1"} {
		if _, err := store.db.Exec("INSERT INTO malformed_decimal(value) VALUES (?)", text); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := store.db.QueryContext(context.Background(), "SELECT value FROM malformed_decimal")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var text sql.NullString
		if err := rows.Scan(&text); err != nil {
			t.Fatal(err)
		}
		value, err := scanDecimalText(text)
		if err != app.ErrStorage || value != nil {
			t.Fatalf("malformed not sanitized: %v", err)
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	var invalid domain.Decimal
	value, err := decimalText(&invalid)
	if value != nil || err != app.ErrStorage {
		t.Fatal("invalid Decimal encoded")
	}
	zero := internalDecimal(t, "0.00")
	encoded, err := decimalText(&zero)
	if err != nil || encoded != "0.00" {
		t.Fatal("zero not TEXT")
	}
	decoded, err := scanDecimalText(sql.NullString{String: "0.00", Valid: true})
	if err != nil || decoded == nil || !decoded.IsZero() {
		t.Fatal("zero became absent")
	}
}
