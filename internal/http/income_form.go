package localhttp

import (
	"fmt"
	"net/url"
	"strconv"

	"github.com/gleison/peculi/internal/domain"
)

func incomeFormFields() map[string]bool {
	fields := map[string]bool{"csrf_token": true, "operation_id": true, "nature": true, "currency": true, "gross": true, "receipt_date": true, "order": true, "fee_amount": true, "fee_currency": true, "action": true, "reason": true, "previous_revision_id": true}
	for i := 0; i < domain.MaxIncomeTaxes; i++ {
		for _, field := range incomeTaxFields(i) {
			fields[field.Name] = true
		}
	}
	return fields
}

func normalizedIncomeForm(values url.Values) url.Values {
	normalized := url.Values{}
	for k, v := range values {
		normalized[k] = v
	}
	count := 0
	for i := 0; i < domain.MaxIncomeTaxes; i++ {
		nonempty := false
		for _, field := range incomeTaxFields(i) {
			if values.Get(field.Name) != "" {
				nonempty = true
			}
		}
		if !nonempty {
			continue
		}
		for j, field := range incomeTaxFields(i) {
			normalized.Set(incomeTaxFields(count)[j].Name, values.Get(field.Name))
		}
		count++
	}
	normalized.Set("tax_count", strconv.Itoa(count))
	return normalized
}

func incomeFormValues(income domain.Income) url.Values {
	values := url.Values{"nature": {string(income.Nature)}, "currency": {string(income.Currency)}, "gross": {string(income.Gross)}, "receipt_date": {string(income.ReceiptDate)}, "order": {strconv.FormatInt(income.Order, 10)}}
	if income.Fees != nil {
		values.Set("fee_amount", string(income.Fees.Amount))
		values.Set("fee_currency", string(income.Fees.Currency))
	}
	for i, tax := range income.Taxes {
		p := fmt.Sprintf("tax_%d_", i)
		values.Set(p+"country", tax.Country)
		values.Set(p+"currency", string(tax.Currency))
		values.Set(p+"nature", tax.Nature)
		values.Set(p+"document", tax.DocumentReference)
		if tax.Amount != nil {
			values.Set(p+"amount", string(*tax.Amount))
		}
		if tax.PaymentDate != nil {
			values.Set(p+"date", string(*tax.PaymentDate))
		}
		if a := tax.Adjustment; a != nil {
			values.Set(p+"adjustment_amount", string(a.Amount))
			values.Set(p+"adjustment_date", string(a.Date))
			values.Set(p+"adjustment_description", a.Description)
			values.Set(p+"adjustment_document", a.DocumentReference)
		}
	}
	return values
}

// incomeFromForm converts a complete submitted snapshot without interpreting an
// omitted amount as zero. The caller retains values for redisplay on failure.
func incomeFromForm(values url.Values, investmentID int64) (domain.Income, error) {
	order, err := strconv.ParseInt(values.Get("order"), 10, 64)
	if err != nil || strconv.FormatInt(order, 10) != values.Get("order") {
		return domain.Income{}, domain.ErrInvalidIncome
	}
	income := domain.Income{
		InvestmentID: investmentID,
		Nature:       domain.IncomeNature(values.Get("nature")),
		Currency:     domain.Currency(values.Get("currency")),
		Gross:        domain.Money(values.Get("gross")),
		ReceiptDate:  domain.CivilDate(values.Get("receipt_date")),
		Order:        order,
	}
	feeAmount, feeCurrency := values.Get("fee_amount"), values.Get("fee_currency")
	if feeAmount != "" || feeCurrency != "" {
		income.Fees = &domain.IncomeFee{Currency: domain.Currency(feeCurrency), Amount: domain.Money(feeAmount)}
	}
	count, err := strconv.Atoi(values.Get("tax_count"))
	if err != nil || count < 0 || count > domain.MaxIncomeTaxes || strconv.Itoa(count) != values.Get("tax_count") {
		return domain.Income{}, domain.ErrInvalidIncome
	}
	for index := range count {
		prefix := fmt.Sprintf("tax_%d_", index)
		get := func(field string) string { return values.Get(prefix + field) }
		tax := domain.IncomeTax{Country: get("country"), Currency: domain.Currency(get("currency")), Nature: get("nature"), DocumentReference: get("document")}
		if amount := get("amount"); amount != "" {
			value := domain.Money(amount)
			tax.Amount = &value
		}
		if date := get("date"); date != "" {
			value := domain.CivilDate(date)
			tax.PaymentDate = &value
		}
		amount, date, description, document := get("adjustment_amount"), get("adjustment_date"), get("adjustment_description"), get("adjustment_document")
		if amount != "" || date != "" || description != "" || document != "" {
			tax.Adjustment = &domain.TaxAdjustment{Amount: domain.Money(amount), Date: domain.CivilDate(date), Description: description, DocumentReference: document}
		}
		income.Taxes = append(income.Taxes, tax)
	}
	if err := income.Validate(); err != nil {
		return domain.Income{}, err
	}
	return income, nil
}
