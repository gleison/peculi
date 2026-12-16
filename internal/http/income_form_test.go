package localhttp

import (
	"net/url"
	"reflect"
	"testing"

	"github.com/gleison/peculi/internal/domain"
)

func TestIncomeFormMultipleTaxesAndMissingVersusZero(t *testing.T) {
	values := url.Values{
		"nature": {"DISTRIBUICAO_NAO_CLASSIFICADA"}, "currency": {"USD"}, "gross": {"25.00"},
		"receipt_date": {"2025-01-03"}, "order": {"2"}, "fee_currency": {"BRL"}, "fee_amount": {"0"},
		"tax_count": {"2"}, "tax_0_country": {"US"}, "tax_0_currency": {"USD"},
		"tax_0_amount": {"0"}, "tax_1_country": {"BR"}, "tax_1_currency": {"BRL"},
		"tax_1_adjustment_amount": {"1.25"}, "tax_1_adjustment_date": {"2025-03-01"},
		"tax_1_adjustment_description": {"Restituição"}, "tax_1_adjustment_document": {"doc"},
	}
	before := make(url.Values)
	for key, v := range values {
		before[key] = append([]string(nil), v...)
	}
	income, err := incomeFromForm(values, 1)
	if err != nil {
		t.Fatal(err)
	}
	if income.Nature != domain.IncomeUnclassified || !income.ClassificationPending() || len(income.Taxes) != 2 {
		t.Fatalf("unexpected income: %+v", income)
	}
	if income.Taxes[0].Amount == nil || *income.Taxes[0].Amount != "0" || income.Taxes[1].Amount != nil || income.Fees == nil || income.Fees.Amount != "0" {
		t.Fatalf("missing and zero confused: %+v", income)
	}
	if income.Taxes[1].Adjustment == nil || income.Taxes[1].Adjustment.Amount != "1.25" {
		t.Fatalf("adjustment lost: %+v", income.Taxes[1])
	}
	if !reflect.DeepEqual(values, before) {
		t.Fatal("submitted values changed")
	}
}

func TestIncomeFormRejectsIncompleteAndInvalidFacts(t *testing.T) {
	base := url.Values{"nature": {"JUROS"}, "currency": {"USD"}, "gross": {"10.00"}, "receipt_date": {"2025-01-03"}, "order": {"1"}, "tax_count": {"1"}, "tax_0_country": {"US"}, "tax_0_currency": {"USD"}}
	for name, changes := range map[string]url.Values{
		"positive tax without date": {"tax_0_amount": {"1"}},
		"partial adjustment":        {"tax_0_adjustment_amount": {"0"}},
		"partial fee":               {"fee_amount": {"0"}},
		"bad gross":                 {"gross": {"1.234"}},
		"bad count":                 {"tax_count": {"33"}},
		"noncanonical order":        {"order": {"01"}},
	} {
		t.Run(name, func(t *testing.T) {
			values := make(url.Values)
			for k, v := range base {
				values[k] = v
			}
			for k, v := range changes {
				values[k] = v
			}
			if _, err := incomeFromForm(values, 1); err == nil {
				t.Fatal("expected validation failure")
			}
		})
	}
}
