package domain

import "errors"

var ErrInvalidIncome = errors.New("invalid income")

// MaxIncomeTaxes ensures every accepted snapshot can be edited in the manual form.
const MaxIncomeTaxes = 32

type IncomeNature string

const (
	IncomeDividend     IncomeNature = "DIVIDENDO"
	IncomeInterest     IncomeNature = "JUROS"
	IncomeJCP          IncomeNature = "JCP"
	IncomeUnclassified IncomeNature = "DISTRIBUICAO_NAO_CLASSIFICADA"
)

// Income records a receipt, not a position change or a cash balance.
type Income struct {
	ID           int64
	InvestmentID int64
	Nature       IncomeNature
	Currency     Currency
	Gross        Money
	Fees         *IncomeFee
	ReceiptDate  CivilDate
	Order        int64
	Taxes        []IncomeTax
}

// IncomeFee retains its own currency, which can differ from the receipt currency.
type IncomeFee struct {
	Currency Currency
	Amount   Money
}

// IncomeTax is a withholding or payment associated with an income receipt.
// A nil amount means unknown; a pointer to zero means explicitly zero.
type IncomeTax struct {
	Country           string
	Currency          Currency
	Amount            *Money
	PaymentDate       *CivilDate
	Nature            string
	DocumentReference string
	Adjustment        *TaxAdjustment
}

type TaxAdjustment struct {
	Amount            Money
	Date              CivilDate
	Description       string
	DocumentReference string
}

func (i Income) ClassificationPending() bool {
	return i.Nature == IncomeUnclassified
}

func supportedIncomeCurrency(c Currency) bool { return c == BRL || c == USD }

func optionalIncomeText(s string) bool {
	return s == "" || validText(s)
}

func (i Income) Validate() error {
	if i.InvestmentID <= 0 || i.Order <= 0 || !supportedIncomeCurrency(i.Currency) || len(i.Taxes) > MaxIncomeTaxes {
		return ErrInvalidIncome
	}
	switch i.Nature {
	case IncomeDividend, IncomeInterest, IncomeJCP, IncomeUnclassified:
	default:
		return ErrInvalidIncome
	}
	if _, err := ParseCivilDate(string(i.ReceiptDate)); err != nil {
		return ErrInvalidIncome
	}
	if _, err := i.Gross.Decimal(); err != nil {
		return ErrInvalidIncome
	}
	if i.Fees != nil {
		if !supportedIncomeCurrency(i.Fees.Currency) {
			return ErrInvalidIncome
		}
		if _, err := i.Fees.Amount.Decimal(); err != nil {
			return ErrInvalidIncome
		}
	}
	for _, tax := range i.Taxes {
		if err := tax.Validate(); err != nil {
			return err
		}
	}
	return nil
}

func (t IncomeTax) Validate() error {
	if t.Country == "" || !validCountry(t.Country) || !supportedIncomeCurrency(t.Currency) || !optionalIncomeText(t.Nature) || !optionalIncomeText(t.DocumentReference) {
		return ErrInvalidIncome
	}
	if t.Amount != nil {
		if _, err := t.Amount.Decimal(); err != nil {
			return ErrInvalidIncome
		}
	}
	if t.PaymentDate != nil {
		if _, err := ParseCivilDate(string(*t.PaymentDate)); err != nil {
			return ErrInvalidIncome
		}
	}
	if t.Amount != nil && t.PaymentDate == nil {
		amount, _ := t.Amount.Decimal()
		if !amount.IsZero() {
			return ErrInvalidIncome
		}
	}
	if t.Adjustment != nil {
		a := t.Adjustment
		if _, err := a.Amount.Decimal(); err != nil {
			return ErrInvalidIncome
		}
		if _, err := ParseCivilDate(string(a.Date)); err != nil || !validText(a.Description) || !optionalIncomeText(a.DocumentReference) {
			return ErrInvalidIncome
		}
	}
	return nil
}

// ValidateReinvestment checks a link to an independently recorded purchase.
// Callers must also verify that both facts are current and not canceled.
func ValidateReinvestment(income Income, purchase Movement) error {
	if income.ID <= 0 || income.Validate() != nil || purchase.ID <= 0 || purchase.Type != MovementPurchase || purchase.Validate(purchase.Currency) != nil {
		return ErrInvalidIncome
	}
	// Same-day order is scoped to an investment, so orders from different
	// investments cannot establish the relative sequence of the two facts.
	if purchase.EffectiveDate < income.ReceiptDate || purchase.InvestmentID == income.InvestmentID && purchase.EffectiveDate == income.ReceiptDate && purchase.Order <= income.Order {
		return ErrInvalidIncome
	}
	return nil
}
