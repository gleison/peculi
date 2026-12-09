package domain

import (
	"errors"
	"strings"

	"github.com/cockroachdb/apd/v3"
)

var (
	ErrInvalidDecimal    = errors.New("invalid decimal")
	ErrDecimalArithmetic = errors.New("decimal arithmetic failed")
)

// Input values retain supplied scale. Empty values are invalid, not zero.
type Money string
type Quantity string
type Price string

// Rate is a percentage: 110 means 110%, not 1.10%.
type Rate string

// FX is strictly positive BRL per unit of original currency.
type FX string

func plainParts(text string) (integer, fraction string, ok bool) {
	if text == "" || len(text) > 256 {
		return "", "", false
	}
	integer, fraction, dotted := strings.Cut(text, ".")
	if integer == "" || len(integer) > 1 && integer[0] == '0' || dotted && fraction == "" {
		return "", "", false
	}
	for _, part := range []string{integer, fraction} {
		for i := range len(part) {
			if part[i] < '0' || part[i] > '9' {
				return "", "", false
			}
		}
	}
	return integer, fraction, true
}

func validInput(text string, integers, fractions int, positive bool) bool {
	i, f, ok := plainParts(text)
	return ok && len(i) <= integers && len(f) <= fractions && (!positive || strings.Trim(text, "0.") != "")
}

func ParseMoney(text string) (Money, error) {
	if !validInput(text, 15, 2, false) {
		return "", ErrInvalidGoal
	}
	return Money(text), nil
}
func ParseQuantity(text string) (Quantity, error) {
	if !validInput(text, 12, 8, false) {
		return "", ErrInvalidDecimal
	}
	return Quantity(text), nil
}
func ParsePrice(text string) (Price, error) {
	if !validInput(text, 12, 8, false) {
		return "", ErrInvalidDecimal
	}
	return Price(text), nil
}
func ParseRate(text string) (Rate, error) {
	if !validInput(text, 6, 6, false) {
		return "", ErrInvalidDecimal
	}
	return Rate(text), nil
}
func ParseFX(text string) (FX, error) {
	if !validInput(text, 6, 8, true) {
		return "", ErrInvalidDecimal
	}
	return FX(text), nil
}

func (v Money) Decimal() (Decimal, error) {
	if _, err := ParseMoney(string(v)); err != nil {
		return Decimal{}, err
	}
	return ParseDecimal(string(v))
}
func (v Quantity) Decimal() (Decimal, error) {
	if _, err := ParseQuantity(string(v)); err != nil {
		return Decimal{}, err
	}
	return ParseDecimal(string(v))
}
func (v Price) Decimal() (Decimal, error) {
	if _, err := ParsePrice(string(v)); err != nil {
		return Decimal{}, err
	}
	return ParseDecimal(string(v))
}
func (v Rate) Decimal() (Decimal, error) {
	if _, err := ParseRate(string(v)); err != nil {
		return Decimal{}, err
	}
	return ParseDecimal(string(v))
}
func (v FX) Decimal() (Decimal, error) {
	if _, err := ParseFX(string(v)); err != nil {
		return Decimal{}, err
	}
	return ParseDecimal(string(v))
}

// Decimal is immutable plain decimal text. Its zero value is invalid.
// Integer trailing zeros do not consume coefficient precision; fractional ones do.
type Decimal struct{ text string }

func ParseDecimal(text string) (Decimal, error) {
	if len(text) > 256 {
		return Decimal{}, ErrInvalidDecimal
	}
	unsigned := strings.TrimPrefix(text, "-")
	i, f, ok := plainParts(unsigned)
	if !ok {
		return Decimal{}, ErrInvalidDecimal
	}
	digits := strings.TrimLeft(i+f, "0")
	if digits == "" {
		if unsigned != text || len(f) > 100 {
			return Decimal{}, ErrInvalidDecimal
		}
	} else {
		adjusted := len(digits) - len(f) - 1
		if f == "" {
			digits = strings.TrimRight(digits, "0")
		}
		if len(digits) > 34 || adjusted < -100 || adjusted > 100 {
			return Decimal{}, ErrInvalidDecimal
		}
	}
	return Decimal{text: text}, nil
}

func (d Decimal) String() string { return d.text }

func (d Decimal) number() (*apd.Decimal, error) {
	if _, err := ParseDecimal(d.text); err != nil {
		return nil, ErrDecimalArithmetic
	}
	v, _, err := apd.NewFromString(d.text)
	if err != nil || v.Form != apd.Finite {
		return nil, ErrDecimalArithmetic
	}
	v.Reduce(v)
	return v, nil
}

func arithmeticContext() apd.Context {
	return apd.Context{Precision: 34, Rounding: apd.RoundHalfEven, MinExponent: -100, MaxExponent: 100, Traps: apd.DefaultTraps}
}

func calculated(v *apd.Decimal, conditions apd.Condition, err error) (Decimal, error) {
	if err != nil || v.Form != apd.Finite || conditions&(apd.InvalidOperation|apd.DivisionByZero|apd.Overflow|apd.Underflow|apd.SystemOverflow|apd.SystemUnderflow) != 0 {
		return Decimal{}, ErrDecimalArithmetic
	}
	var normalized apd.Decimal
	normalized.Reduce(v)
	if normalized.IsZero() {
		return Decimal{text: "0"}, nil
	}
	result, parseErr := ParseDecimal(normalized.Text('f'))
	if parseErr != nil {
		return Decimal{}, ErrDecimalArithmetic
	}
	return result, nil
}

func (d Decimal) operate(other Decimal, operation byte) (Decimal, error) {
	x, err := d.number()
	if err != nil {
		return Decimal{}, err
	}
	y, err := other.number()
	if err != nil {
		return Decimal{}, err
	}
	ctx := arithmeticContext()
	var result apd.Decimal
	var conditions apd.Condition
	switch operation {
	case '+':
		conditions, err = ctx.Add(&result, x, y)
	case '-':
		conditions, err = ctx.Sub(&result, x, y)
	case '*':
		conditions, err = ctx.Mul(&result, x, y)
	case '/':
		conditions, err = ctx.Quo(&result, x, y)
	}
	return calculated(&result, conditions, err)
}
func (d Decimal) Add(v Decimal) (Decimal, error) { return d.operate(v, '+') }
func (d Decimal) Sub(v Decimal) (Decimal, error) { return d.operate(v, '-') }
func (d Decimal) Mul(v Decimal) (Decimal, error) { return d.operate(v, '*') }
func (d Decimal) Quo(v Decimal) (Decimal, error) { return d.operate(v, '/') }
func (d Decimal) Cmp(other Decimal) (int, error) {
	x, err := d.number()
	if err != nil {
		return 0, err
	}
	y, err := other.number()
	if err != nil {
		return 0, err
	}
	return x.Cmp(y), nil
}
func (d Decimal) IsZero() bool { v, err := d.number(); return err == nil && v.IsZero() }

func (d Decimal) quantize(scale int32) (*apd.Decimal, error) {
	x, err := d.number()
	if err != nil {
		return nil, err
	}
	ctx := arithmeticContext()
	var result apd.Decimal
	conditions, err := ctx.Quantize(&result, x, -scale)
	if _, err := calculated(&result, conditions, err); err != nil {
		return nil, err
	}
	if result.IsZero() {
		result.Negative = false
	}
	return &result, nil
}

// FormatMoney rounds only a local copy; unsupported display precision errors.
func (d Decimal) FormatMoney() (string, error) {
	v, err := d.quantize(2)
	if err != nil {
		return "", err
	}
	return v.Text('f'), nil
}
