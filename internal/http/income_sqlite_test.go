package localhttp

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/gleison/peculi/internal/app"
	"github.com/gleison/peculi/internal/domain"
)

func TestIncomeEntrySecuredSQLite(t *testing.T) {
	store, cfg, _ := openCategoryTestStore(t)
	defer store.Close()
	categories := app.NewCategoryService(store.Categories())
	category, err := categories.Create(t.Context(), "income-test", "Categoria")
	if err != nil {
		t.Fatal(err)
	}
	investments := app.NewInvestmentService(store.Investments())
	item, err := investments.Create(t.Context(), domain.Investment{Code: "income-test", CategoryID: category.ID, Method: domain.ValuationMANUAL, Asset: domain.Asset{Class: domain.AssetREIT, Name: "REIT", Currency: domain.USD}})
	if err != nil {
		t.Fatal(err)
	}
	income := app.NewIncomeService(store.Incomes())
	h, err := NewHandlerWithIncome(cfg, nil, categories, investments, income, app.NewMovementService(store.Movements(), store.Investments()))
	if err != nil {
		t.Fatal(err)
	}
	cookie, token := investmentSession(t, h)
	path := "/investimentos/" + strconvFormat(item.ID) + "/proventos"
	values := url.Values{"operation_id": {"test-op"}, "nature": {"DISTRIBUICAO_NAO_CLASSIFICADA"}, "currency": {"USD"}, "gross": {"10.00"}, "receipt_date": {"2025-01-01"}, "order": {"1"}, "tax_0_country": {"US"}, "tax_0_currency": {"USD"}, "tax_0_amount": {"0"}, "tax_1_country": {"BR"}, "tax_1_currency": {"BRL"}}
	perform(t, h, investmentFormRequest(http.MethodPost, path, values, cookie, "invalid", false), http.StatusForbidden)
	perform(t, h, investmentFormRequest(http.MethodPost, path, values, cookie, token, false), http.StatusSeeOther)
	perform(t, h, investmentFormRequest(http.MethodPost, path, values, cookie, token, true), http.StatusOK)
	facts, err := income.List(t.Context(), item.ID)
	if err != nil || len(facts) != 1 || len(facts[0].Taxes) != 2 || facts[0].Taxes[0].Amount == nil || facts[0].Taxes[1].Amount != nil || !facts[0].ClassificationPending() {
		t.Fatalf("facts: %+v err %v", facts, err)
	}
	get := request(http.MethodGet, "")
	get.URL.Path = path
	get.AddCookie(cookie)
	body := perform(t, h, get, http.StatusOK).Body.String()
	if !strings.Contains(body, "Classificação pendente") || !strings.Contains(body, "valor desconhecido") {
		t.Fatal(body)
	}
	values.Set("operation_id", "many-taxes")
	values.Set("order", "2")
	for i := 2; i < 6; i++ {
		values.Set("tax_"+strconvFormat(int64(i))+"_country", "US")
		values.Set("tax_"+strconvFormat(int64(i))+"_currency", "USD")
	}
	perform(t, h, investmentFormRequest(http.MethodPost, path, values, cookie, token, false), http.StatusSeeOther)
	facts, err = income.List(t.Context(), item.ID)
	if err != nil || len(facts) != 2 || len(facts[1].Taxes) != 6 {
		t.Fatalf("multiple taxes: %+v err %v", facts, err)
	}
	values.Set("operation_id", "bad-op")
	values.Set("gross", "<invalid>")
	result := perform(t, h, investmentFormRequest(http.MethodPost, path, values, cookie, token, false), http.StatusUnprocessableEntity)
	if !strings.Contains(result.Body.String(), "&lt;invalid&gt;") {
		t.Fatal("input not preserved or escaped")
	}
	result = perform(t, h, investmentFormRequest(http.MethodPost, path, values, cookie, token, true), http.StatusUnprocessableEntity)
	body = result.Body.String()
	if strings.Contains(strings.ToLower(body), "<!doctype html") || !strings.Contains(body, "&lt;invalid&gt;") || !strings.Contains(body, `name="tax_5_country" value="US"`) {
		t.Fatal("HTMX fragment did not preserve escaped inputs")
	}
}
