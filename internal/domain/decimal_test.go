package domain

import (
	"errors"
	"strings"
	"testing"
)

func decimal(t *testing.T, text string) Decimal {
	t.Helper()
	value, err := ParseDecimal(text)
	if err != nil {
		t.Fatal(err)
	}
	return value
}
func equalDecimal(t *testing.T, value Decimal, want string) {
	t.Helper()
	comparison, err := value.Cmp(decimal(t, want))
	if err != nil || comparison != 0 {
		t.Fatalf("got %s want %s: %v", value, want, err)
	}
}

func TestInputBoundaryMatrix(t *testing.T) {
	parsers := []struct {
		name                string
		integers, fractions int
		positive            bool
		parse               func(string) (Decimal, error)
		sentinel            error
	}{
		{"money", 15, 2, false, func(s string) (Decimal, error) {
			v, e := ParseMoney(s)
			if e != nil {
				return Decimal{}, e
			}
			return v.Decimal()
		}, ErrInvalidGoal},
		{"quantity", 12, 8, false, func(s string) (Decimal, error) {
			v, e := ParseQuantity(s)
			if e != nil {
				return Decimal{}, e
			}
			return v.Decimal()
		}, ErrInvalidDecimal},
		{"price", 12, 8, false, func(s string) (Decimal, error) {
			v, e := ParsePrice(s)
			if e != nil {
				return Decimal{}, e
			}
			return v.Decimal()
		}, ErrInvalidDecimal},
		{"rate", 6, 6, false, func(s string) (Decimal, error) {
			v, e := ParseRate(s)
			if e != nil {
				return Decimal{}, e
			}
			return v.Decimal()
		}, ErrInvalidDecimal},
		{"fx", 6, 8, true, func(s string) (Decimal, error) {
			v, e := ParseFX(s)
			if e != nil {
				return Decimal{}, e
			}
			return v.Decimal()
		}, ErrInvalidDecimal},
	}
	for _, parser := range parsers {
		t.Run(parser.name, func(t *testing.T) {
			maximum := strings.Repeat("9", parser.integers) + "." + strings.Repeat("9", parser.fractions)
			for _, text := range []string{"1", "1.0", "1." + strings.Repeat("0", parser.fractions), "0." + strings.Repeat("0", parser.fractions-1) + "1", maximum} {
				value, err := parser.parse(text)
				if err != nil || value.String() != text {
					t.Fatalf("text not retained %q: %v", text, err)
				}
			}
			invalid := []string{"", "+1", "-1", "-0", " 1", "1 ", "1\n", "01", "00.1", ".1", "1.", "1..0", "1e2", "1E2", "NaN", "sNaN", "Inf", "Infinity", "1,000", "１", "1\x00", strings.Repeat("9", 257), "1" + strings.Repeat("0", parser.integers), "0." + strings.Repeat("0", parser.fractions) + "1", "1." + strings.Repeat("0", parser.fractions+1)}
			for _, text := range invalid {
				_, err := parser.parse(text)
				if err != parser.sentinel || !errors.Is(err, parser.sentinel) {
					t.Fatalf("invalid %q: %v", text, err)
				}
			}
			for _, text := range []string{"0", "0.0", "0." + strings.Repeat("0", parser.fractions)} {
				value, err := parser.parse(text)
				if parser.positive {
					if err != parser.sentinel {
						t.Fatal("zero FX accepted")
					}
				} else if err != nil || !value.IsZero() || value.String() != text {
					t.Fatal("zero lost")
				}
			}
		})
	}
	value, err := Rate("110").Decimal()
	if err != nil {
		t.Fatal(err)
	}
	equalDecimal(t, value, "110")
}

func TestDefensiveInputConversions(t *testing.T) {
	for _, text := range []string{"", "-1", "1e2", "private-invalid", "1.000000000"} {
		for _, convert := range []func() (Decimal, error){Money(text).Decimal, Quantity(text).Decimal, Price(text).Decimal, Rate(text).Decimal, FX(text).Decimal} {
			_, err := convert()
			if err == nil || strings.Contains(err.Error(), text) && text != "" {
				t.Fatalf("invalid conversion: %v", err)
			}
		}
	}
	_, err := Money("invalid").Decimal()
	if err != ErrInvalidGoal {
		t.Fatal("Money sentinel changed")
	}
	_, err = ParseMoney("invalid")
	if err != ErrInvalidGoal || !errors.Is(err, ErrInvalidGoal) {
		t.Fatal("direct sentinel changed")
	}
	if err := (Goal{Total: "invalid", Currency: BRL}).Validate(); err != ErrInvalidGoal {
		t.Fatal("goal sentinel changed")
	}
}

func TestInternalParserBounds(t *testing.T) {
	large := "1" + strings.Repeat("0", 100)
	small := "0." + strings.Repeat("0", 99) + "1"
	for _, text := range []string{"0", "0.00", "-0.1", "-1", large, "-" + large, small, strings.Repeat("9", 34), strings.Repeat("9", 34) + strings.Repeat("0", 67), "0." + strings.Repeat("0", 99) + "1234567890123456789012345678901234", "1." + strings.Repeat("0", 33), "0." + strings.Repeat("0", 100)} {
		value, err := ParseDecimal(text)
		if err != nil || value.String() != text {
			t.Fatalf("valid internal %q: %v", text, err)
		}
	}
	for _, text := range []string{"", "-0", "-0.00", "+1", "01", "-.1", "1e100", "NaN", "Inf", " 1", "1\n", "1.", ".1", large + "0", "0." + strings.Repeat("0", 100) + "1", strings.Repeat("9", 35), "1." + strings.Repeat("0", 34), "0." + strings.Repeat("0", 101), strings.Repeat("1", 1000000)} {
		if _, err := ParseDecimal(text); err != ErrInvalidDecimal {
			t.Fatalf("internal accepted %q", text)
		}
	}
}

func TestArithmeticAndPresentation(t *testing.T) {
	a, b := decimal(t, "0.1"), decimal(t, "0.2")
	sum, err := a.Add(b)
	if err != nil {
		t.Fatal(err)
	}
	equalDecimal(t, sum, "0.3")
	third, err := decimal(t, "1").Quo(decimal(t, "3"))
	if err != nil || third.String() != "0."+strings.Repeat("3", 34) {
		t.Fatalf("third %s %v", third, err)
	}
	negative, err := a.Sub(b)
	if err != nil {
		t.Fatal(err)
	}
	equalDecimal(t, negative, "-0.1")
	product, err := a.Mul(b)
	if err != nil {
		t.Fatal(err)
	}
	equalDecimal(t, product, "0.02")
	for _, test := range []struct{ in, want string }{{"1.005", "1.00"}, {"1.015", "1.02"}, {"-1.005", "-1.00"}, {"0", "0.00"}, {"-0.001", "0.00"}, {"12", "12.00"}} {
		value := decimal(t, test.in)
		got, err := value.FormatMoney()
		if err != nil || got != test.want || value.String() != test.in {
			t.Fatalf("format %s: %s %v", test.in, got, err)
		}
	}
	large := decimal(t, "1"+strings.Repeat("0", 100))
	before := large.String()
	if got, err := large.FormatMoney(); got != "" || err != ErrDecimalArithmetic || large.String() != before {
		t.Fatal("unsupported display must fail without mutation")
	}
}

func TestArithmeticInvalidAndExponentClosure(t *testing.T) {
	one, zero := decimal(t, "1"), decimal(t, "0")
	var invalid Decimal
	if invalid.IsZero() {
		t.Fatal("invalid is not zero")
	}
	if _, err := invalid.Cmp(zero); err != ErrDecimalArithmetic {
		t.Fatal("invalid compares as zero")
	}
	if _, err := zero.Cmp(invalid); err != ErrDecimalArithmetic {
		t.Fatal("invalid operand accepted")
	}
	for _, operation := range []func(Decimal) (Decimal, error){invalid.Add, invalid.Sub, invalid.Mul, invalid.Quo, one.Add, one.Sub, one.Mul, one.Quo} {
		if _, err := operation(invalid); err != ErrDecimalArithmetic {
			t.Fatal("invalid arithmetic accepted")
		}
	}
	if _, err := invalid.FormatMoney(); err != ErrDecimalArithmetic {
		t.Fatal("invalid format accepted")
	}
	for _, numerator := range []Decimal{one, zero} {
		if _, err := numerator.Quo(zero); err != ErrDecimalArithmetic {
			t.Fatal("division by zero accepted")
		}
	}
	large := decimal(t, "1"+strings.Repeat("0", 100))
	small := decimal(t, "0."+strings.Repeat("0", 99)+"1")
	if _, err := large.Mul(decimal(t, "10")); err != ErrDecimalArithmetic {
		t.Fatal("overflow accepted")
	}
	if _, err := small.Quo(decimal(t, "10")); err != ErrDecimalArithmetic {
		t.Fatal("underflow accepted")
	}
	for _, input := range []Decimal{large, small, decimal(t, strings.Repeat("9", 34)+strings.Repeat("0", 67))} {
		result, err := input.Mul(one)
		if err != nil {
			t.Fatal(err)
		}
		parsed, err := ParseDecimal(result.String())
		if err != nil {
			t.Fatal(err)
		}
		equalDecimal(t, parsed, input.String())
	}
	// Division produces trailing arithmetic zeros at the low exponent boundary.
	result, err := small.Quo(one)
	if err != nil {
		t.Fatal(err)
	}
	equalDecimal(t, result, small.String())
	if _, err := ParseDecimal(result.String()); err != nil {
		t.Fatal("calculated fractional closure", err)
	}
}
