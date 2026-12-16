package localhttp

import (
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/gleison/peculi/internal/app"
	"github.com/gleison/peculi/internal/domain"
)

func TestIncomeDetailAuditAndReinvestment(t *testing.T) {
	store, cfg, _ := openCategoryTestStore(t)
	defer store.Close()
	categories := app.NewCategoryService(store.Categories())
	category, err := categories.Create(t.Context(), "income-detail", "Categoria")
	if err != nil {
		t.Fatal(err)
	}
	investments := app.NewInvestmentService(store.Investments())
	item, err := investments.Create(t.Context(), domain.Investment{Code: "income-detail", CategoryID: category.ID, Method: domain.ValuationMANUAL, Asset: domain.Asset{Class: domain.AssetREIT, Name: "REIT", Currency: domain.USD}})
	if err != nil {
		t.Fatal(err)
	}
	incomes := app.NewIncomeService(store.Incomes())
	fact, err := incomes.Create(t.Context(), domain.Income{InvestmentID: item.ID, Nature: domain.IncomeUnclassified, Currency: domain.USD, Gross: "10", ReceiptDate: "2025-01-01", Order: 1}, "income-detail-create")
	if err != nil {
		t.Fatal(err)
	}
	purchase, err := store.Movements().CreateMovement(t.Context(), domain.Movement{InvestmentID: item.ID, Source: "manual", ExternalID: "0123456789abcdef0123456789abcdef", Type: domain.MovementPurchase, EffectiveDate: "2025-01-01", Order: 2, Quantity: "1", Gross: "10", Currency: domain.USD})
	if err != nil {
		t.Fatal(err)
	}
	h, err := NewHandlerWithIncome(cfg, nil, categories, investments, incomes, app.NewMovementService(store.Movements(), store.Investments()))
	if err != nil {
		t.Fatal(err)
	}
	cookie, token := investmentSession(t, h)
	path := "/investimentos/" + strconvFormat(item.ID) + "/proventos/" + strconvFormat(fact.ID)
	list := perform(t, h, investmentFormRequest(http.MethodGet, "/investimentos/"+strconvFormat(item.ID)+"/proventos", nil, cookie, token, false), http.StatusOK).Body.String()
	if !strings.Contains(list, "Distribuição não classificada") || strings.Contains(list, ">DISTRIBUICAO_NAO_CLASSIFICADA<") {
		t.Fatal("list must display the translated nature")
	}
	values := url.Values{"operation_id": {"link-detail"}, "action": {"link"}, "purchase_id": {"<invalid>"}}
	res := perform(t, h, investmentFormRequest(http.MethodPost, path, values, cookie, token, true), http.StatusUnprocessableEntity)
	if !strings.Contains(res.Body.String(), "&lt;invalid&gt;") || strings.Contains(res.Body.String(), "<!doctype") {
		t.Fatal("invalid fragment must preserve and escape input")
	}
	values.Set("purchase_id", strconvFormat(purchase.ID))
	perform(t, h, investmentFormRequest(http.MethodPost, path, values, cookie, "invalid", false), http.StatusForbidden)
	perform(t, h, investmentFormRequest(http.MethodPost, path, values, cookie, token, false), http.StatusSeeOther)
	perform(t, h, investmentFormRequest(http.MethodPost, path, values, cookie, token, true), http.StatusOK)
	links, err := incomes.ListReinvestments(t.Context(), fact.ID, 0)
	if err != nil || len(links) != 1 {
		t.Fatalf("links %v %v", links, err)
	}
	values.Set("operation_id", "unlink-detail")
	values.Set("action", "unlink")
	values.Set("reason", "ENTRY_ERROR")
	perform(t, h, investmentFormRequest(http.MethodPost, path, values, cookie, token, false), http.StatusSeeOther)
	body := perform(t, h, investmentFormRequest(http.MethodGet, path, nil, cookie, token, false), http.StatusOK).Body.String()
	for _, want := range []string{"Classificação pendente", "Distribuição não classificada", "Compra #" + strconvFormat(purchase.ID), "Cancelamento · Erro de lançamento", "Manual", `id="theme-toggle"`} {
		if !strings.Contains(body, want) {
			t.Fatalf("missing %q", want)
		}
	}
	if err := incomes.Revise(t.Context(), domain.IncomeRevision{IncomeID: fact.ID, Action: "CANCELLATION", Reason: "ENTRY_ERROR", Origin: "MANUAL"}, "cancel-detail"); err != nil {
		t.Fatal(err)
	}
	listPath := "/investimentos/" + strconvFormat(item.ID) + "/proventos"
	body = perform(t, h, investmentFormRequest(http.MethodGet, listPath, nil, cookie, token, false), http.StatusOK).Body.String()
	if !strings.Contains(body, path) {
		t.Fatal("canceled income must remain discoverable in audit")
	}
	body = perform(t, h, investmentFormRequest(http.MethodGet, path, nil, cookie, token, false), http.StatusOK).Body.String()
	if !strings.Contains(body, "Cancelamento · Erro de lançamento") || strings.Contains(body, ">CANCELLATION") || strings.Contains(body, ">MANUAL") {
		t.Fatal("missing translated cancellation history")
	}
}

func TestIncomeLabels(t *testing.T) {
	for code, want := range map[string]string{
		"CORRECTION": "Correção", "CANCELLATION": "Cancelamento", "REACTIVATION": "Reativação",
		"ENTRY_ERROR": "Erro de lançamento", "DUPLICATE": "Duplicidade", "MANUAL": "Manual",
	} {
		if got := incomeAuditLabel(code); got != want {
			t.Errorf("%s: got %q, want %q", code, got, want)
		}
	}
	for code, want := range map[string]string{"DIVIDENDO": "Dividendo", "JUROS": "Juros / cupom", "JCP": "JCP", "DISTRIBUICAO_NAO_CLASSIFICADA": "Distribuição não classificada"} {
		if got := incomeNatureLabel(code); got != want {
			t.Errorf("%s: got %q, want %q", code, got, want)
		}
	}
}

func TestIncomeRevisionFormsSQLite(t *testing.T) {
	store, cfg, _ := openCategoryTestStore(t)
	defer store.Close()
	categories := app.NewCategoryService(store.Categories())
	category, err := categories.Create(t.Context(), "revision-ui", "Categoria")
	if err != nil {
		t.Fatal(err)
	}
	investments := app.NewInvestmentService(store.Investments())
	item, err := investments.Create(t.Context(), domain.Investment{Code: "revision-ui", CategoryID: category.ID, Method: domain.ValuationMANUAL, Asset: domain.Asset{Class: domain.AssetREIT, Name: "REIT", Currency: domain.USD}})
	if err != nil {
		t.Fatal(err)
	}
	incomes := app.NewIncomeService(store.Incomes())
	zero := domain.Money("0")
	value := domain.Income{InvestmentID: item.ID, Nature: domain.IncomeUnclassified, Currency: domain.USD, Gross: "10", ReceiptDate: "2025-01-01", Order: 1, Taxes: []domain.IncomeTax{{Country: "US", Currency: domain.USD, Amount: &zero}, {Country: "BR", Currency: domain.BRL}}}
	for len(value.Taxes) < domain.MaxIncomeTaxes {
		value.Taxes = append(value.Taxes, domain.IncomeTax{Country: "US", Currency: domain.USD, DocumentReference: "last-tax"})
	}
	fact, err := incomes.Create(t.Context(), value, "revision-ui-create")
	if err != nil {
		t.Fatal(err)
	}
	purchase, err := store.Movements().CreateMovement(t.Context(), domain.Movement{InvestmentID: item.ID, Source: "manual", ExternalID: "abcdef0123456789abcdef0123456789", Type: domain.MovementPurchase, EffectiveDate: "2025-01-02", Order: 1, Quantity: "1", Gross: "10", Currency: domain.USD})
	if err != nil {
		t.Fatal(err)
	}
	if err = incomes.LinkReinvestment(t.Context(), domain.Reinvestment{IncomeID: fact.ID, PurchaseID: purchase.ID}, "revision-ui-link"); err != nil {
		t.Fatal(err)
	}
	h, err := NewHandlerWithIncome(cfg, nil, categories, investments, incomes, app.NewMovementService(store.Movements(), store.Investments()))
	if err != nil {
		t.Fatal(err)
	}
	cookie, token := investmentSession(t, h)
	path := "/investimentos/" + strconvFormat(item.ID) + "/proventos/" + strconvFormat(fact.ID)
	body := perform(t, h, investmentFormRequest(http.MethodGet, path, nil, cookie, token, false), http.StatusOK).Body.String()
	if !strings.Contains(body, `name="tax_0_amount" value="0"`) || !strings.Contains(body, `name="tax_1_currency" value="BRL"`) || !strings.Contains(body, `name="tax_31_document" value="last-tax"`) {
		t.Fatal("snapshot not prefilled")
	}
	values := incomeFormValues(fact)
	values.Set("operation_id", "revision-ui-correct")
	values.Set("previous_revision_id", "0")
	values.Set("action", "CORRECTION")
	values.Set("reason", "ENTRY_ERROR")
	values.Set("nature", "DIVIDENDO")
	values.Set("receipt_date", "2025-01-03")
	res := perform(t, h, investmentFormRequest(http.MethodPost, path+"/revisao", values, cookie, token, true), http.StatusUnprocessableEntity)
	if !strings.Contains(res.Body.String(), `value="2025-01-03"`) || strings.Contains(res.Body.String(), "<!doctype") {
		t.Fatal("conflict fragment lost input")
	}
	history, err := incomes.History(t.Context(), fact.ID)
	if err != nil || len(history) != 0 {
		t.Fatalf("conflict wrote history: %v %v", history, err)
	}
	values.Set("receipt_date", "2025-01-01")
	perform(t, h, investmentFormRequest(http.MethodPost, path+"/revisao", values, cookie, "invalid", false), http.StatusForbidden)
	perform(t, h, investmentFormRequest(http.MethodPost, path+"/revisao", values, cookie, token, false), http.StatusSeeOther)
	perform(t, h, investmentFormRequest(http.MethodPost, path+"/revisao", values, cookie, token, true), http.StatusOK)
	body = perform(t, h, investmentFormRequest(http.MethodGet, path, nil, cookie, token, false), http.StatusOK).Body.String()
	for _, want := range []string{"Correção · Erro de lançamento", "Distribuição não classificada", "Dividendo", "Manual"} {
		if !strings.Contains(body, want) {
			t.Fatalf("missing translated label %q", want)
		}
	}
	history, err = incomes.History(t.Context(), fact.ID)
	if err != nil || len(history) != 1 || len(history[0].Income.Taxes) != domain.MaxIncomeTaxes || history[0].Income.Taxes[31].DocumentReference != "last-tax" || history[0].Income.Taxes[0].Amount == nil || history[0].Income.Taxes[1].Amount != nil {
		t.Fatalf("history: %+v %v", history, err)
	}
	values.Set("operation_id", "revision-ui-stale")
	values.Set("gross", "<bad>")
	res = perform(t, h, investmentFormRequest(http.MethodPost, path+"/revisao", values, cookie, token, false), http.StatusUnprocessableEntity)
	if !strings.Contains(res.Body.String(), "&lt;bad&gt;") {
		t.Fatal("missing escaped input")
	}
	values.Set("gross", "11")
	perform(t, h, investmentFormRequest(http.MethodPost, path+"/revisao", values, cookie, token, false), http.StatusUnprocessableEntity)
	cancel := url.Values{"operation_id": {"revision-ui-cancel"}, "previous_revision_id": {strconvFormat(history[0].ID)}, "action": {"CANCELLATION"}, "reason": {"ENTRY_ERROR"}}
	res = perform(t, h, investmentFormRequest(http.MethodPost, path+"/revisao", cancel, cookie, token, false), http.StatusUnprocessableEntity)
	formPattern := regexp.MustCompile(`<form method="post" action="` + regexp.QuoteMeta(path) + `" hx-post="[^"]+"[^>]*><input type="hidden" name="csrf_token" value="[^"]*"><input type="hidden" name="operation_id" value="([0-9a-f]{32})"`)
	match := formPattern.FindStringSubmatch(res.Body.String())
	if len(match) != 2 {
		t.Fatal("revision error must render a reinvestment form with its own action and operation ID")
	}
	unlink := url.Values{"operation_id": {match[1]}, "purchase_id": {strconvFormat(purchase.ID)}, "action": {"unlink"}, "reason": {"ENTRY_ERROR"}}
	perform(t, h, investmentFormRequest(http.MethodPost, path, unlink, cookie, token, false), http.StatusSeeOther)
	links, err := incomes.ListReinvestments(t.Context(), fact.ID, 0)
	if err != nil || len(links) != 0 {
		t.Fatalf("unlink after revision error: %v %v", links, err)
	}
	perform(t, h, investmentFormRequest(http.MethodPost, path+"/revisao", cancel, cookie, token, false), http.StatusSeeOther)
	perform(t, h, investmentFormRequest(http.MethodPost, path+"/revisao", cancel, cookie, token, true), http.StatusOK)
	history, err = incomes.History(t.Context(), fact.ID)
	if err != nil || len(history) != 2 || len(history[1].Income.Taxes) != domain.MaxIncomeTaxes || history[1].Income.Taxes[31].DocumentReference != "last-tax" {
		t.Fatalf("cancellation history: %+v %v", history, err)
	}
}
