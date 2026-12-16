package domain

import "testing"

func TestIncomeValidationAndPendingClassification(t *testing.T) {
	zero := Money("0.00")
	amount := Money("12.34")
	date := CivilDate("2026-03-02")
	income := Income{InvestmentID: 1, Nature: IncomeUnclassified, Currency: USD, Gross: "100.00", ReceiptDate: "2026-03-01", Order: 1,
		Taxes: []IncomeTax{{Country: "US", Currency: USD, Amount: &amount, PaymentDate: &date}, {Country: "BR", Currency: BRL, Amount: &zero}, {Country: "US", Currency: USD}}}
	if err := income.Validate(); err != nil || !income.ClassificationPending() {
		t.Fatalf("valid unclassified income: %v", err)
	}
	if income.Taxes[1].Amount == nil || income.Taxes[2].Amount != nil {
		t.Fatal("explicit zero and unknown must remain distinct")
	}
	income.Nature = IncomeDividend
	if income.ClassificationPending() {
		t.Fatal("classified income marked pending")
	}
	income.Taxes[0].PaymentDate = nil
	if income.Validate() == nil {
		t.Fatal("positive tax without payment date accepted")
	}
}

func TestIncomeRejectsInvalidValues(t *testing.T) {
	base := Income{InvestmentID: 1, Nature: IncomeInterest, Currency: BRL, Gross: "1.00", ReceiptDate: "2026-01-01", Order: 1}
	tests := []func(*Income){
		func(i *Income) { i.Nature = "" },
		func(i *Income) { i.Gross = "0.001" },
		func(i *Income) { i.ReceiptDate = "2026-02-30" },
		func(i *Income) { i.Taxes = []IncomeTax{{Country: "XX", Currency: USD}} },
		func(i *Income) { i.Taxes = []IncomeTax{{Country: "BR", Currency: "EUR"}} },
	}
	for n, change := range tests {
		candidate := base
		change(&candidate)
		if candidate.Validate() == nil {
			t.Errorf("case %d accepted", n)
		}
	}
}

func TestIncomeTaxLimit(t *testing.T) {
	income := Income{InvestmentID: 1, Nature: IncomeInterest, Currency: USD, Gross: "10", ReceiptDate: "2026-01-01", Order: 1}
	for range MaxIncomeTaxes {
		income.Taxes = append(income.Taxes, IncomeTax{Country: "US", Currency: USD})
	}
	if err := income.Validate(); err != nil {
		t.Fatalf("maximum taxes rejected: %v", err)
	}
	income.Taxes = append(income.Taxes, IncomeTax{Country: "BR", Currency: BRL})
	if income.Validate() == nil {
		t.Fatal("oversized income accepted")
	}
}

func TestIncomeTaxAdjustmentValidation(t *testing.T) {
	amount := Money("0.00")
	date := CivilDate("2026-04-01")
	base := IncomeTax{Country: "US", Currency: USD, Amount: &amount, PaymentDate: &date,
		Adjustment: &TaxAdjustment{Amount: "1.25", Date: "2026-05-01", Description: "Restituição", DocumentReference: "comprovante"}}
	if err := base.Validate(); err != nil {
		t.Fatalf("valid adjustment: %v", err)
	}
	for name, adjustment := range map[string]TaxAdjustment{
		"invalid amount":      {Amount: "1.234", Date: "2026-05-01", Description: "Restituição"},
		"invalid date":        {Amount: "1.25", Date: "2026-02-30", Description: "Restituição"},
		"missing description": {Amount: "1.25", Date: "2026-05-01"},
	} {
		t.Run(name, func(t *testing.T) {
			candidate := base
			candidate.Adjustment = &adjustment
			if candidate.Validate() == nil {
				t.Fatal("invalid adjustment accepted")
			}
		})
	}
}

func TestIncomeOptionalFeesAndTaxes(t *testing.T) {
	income := Income{InvestmentID: 1, Nature: IncomeInterest, Currency: USD, Gross: "10.00", ReceiptDate: "2026-01-01", Order: 1}
	if err := income.Validate(); err != nil {
		t.Fatalf("absent fees and taxes: %v", err)
	}
	zero := Money("0.00")
	income.Fees = &IncomeFee{Currency: BRL, Amount: zero}
	income.Taxes = []IncomeTax{{Country: "US", Currency: USD, Amount: &zero}, {Country: "BR", Currency: BRL}}
	if err := income.Validate(); err != nil {
		t.Fatalf("explicit zero and unknown tax: %v", err)
	}
	income.Fees.Amount = "-1"
	if income.Validate() == nil {
		t.Fatal("negative fees accepted")
	}
	income.Fees = &IncomeFee{Currency: "EUR", Amount: "0"}
	if income.Validate() == nil {
		t.Fatal("unsupported fee currency accepted")
	}
}

func TestReinvestmentRequiresSeparateLaterPurchase(t *testing.T) {
	income := Income{ID: 2, InvestmentID: 1, Nature: IncomeUnclassified, Currency: USD, Gross: "10", ReceiptDate: "2026-01-01", Order: 1}
	purchase := Movement{ID: 3, InvestmentID: 1, Source: "manual", ExternalID: "x", Type: MovementPurchase, EffectiveDate: "2026-01-01", Order: 2, Quantity: "1", Gross: "10", Currency: USD}
	if err := ValidateReinvestment(income, purchase); err != nil {
		t.Fatal(err)
	}
	purchase.Order = 1
	if ValidateReinvestment(income, purchase) == nil {
		t.Fatal("purchase at same order accepted")
	}
	purchase.InvestmentID = 2
	if err := ValidateReinvestment(income, purchase); err != nil {
		t.Fatalf("same-day purchase in another investment: %v", err)
	}
	purchase.EffectiveDate = "2025-12-31"
	if ValidateReinvestment(income, purchase) == nil {
		t.Fatal("purchase before receipt accepted")
	}
	purchase.EffectiveDate = "2026-01-02"
	purchase.Type = MovementSale
	if ValidateReinvestment(income, purchase) == nil {
		t.Fatal("sale accepted as reinvestment")
	}
}
