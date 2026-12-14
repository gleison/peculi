package localhttp

import (
	"bytes"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/gleison/peculi/internal/app"
	"github.com/gleison/peculi/internal/domain"
)

func TestAuditTemplateLabelsUnverifiedLegacyOrigin(t *testing.T) {
	var body bytes.Buffer
	data := movementAuditPage{Audit: domain.MovementAudit{Origin: domain.OriginCSV, Revisions: []domain.MovementRevision{{ID: 2, Origin: "PROVIDER", Reason: "OTHER"}}}, Canceled: true}
	if err := auditTemplate.Execute(&body, data); err != nil {
		t.Fatal(err)
	}
	if strings.Count(body.String(), "declarada, não verificada") != 2 || !strings.Contains(body.String(), "outro — detalhe não registrado") {
		t.Fatal(body.String())
	}
}

func TestMovementAuditHTTPRevisionRollbackAndCancellation(t *testing.T) {
	store, cfg, _ := openCategoryTestStore(t)
	defer store.Close()
	categories := app.NewCategoryService(store.Categories())
	category, err := categories.Create(t.Context(), "audit", "Auditoria")
	if err != nil {
		t.Fatal(err)
	}
	investments := app.NewInvestmentService(store.Investments())
	investment, err := investments.Create(t.Context(), domain.Investment{Code: "audit-http", CategoryID: category.ID, State: domain.InvestmentOpen, Method: domain.ValuationMANUAL, Asset: domain.Asset{Class: domain.AssetETF, Name: "ETF", Currency: domain.BRL}})
	if err != nil {
		t.Fatal(err)
	}
	movements := app.NewMovementService(store.Movements(), store.Investments())
	buy, err := movements.Create(t.Context(), domain.Movement{InvestmentID: investment.ID, Source: "manual", ExternalID: "00000000000000000000000000000001", Type: domain.MovementPurchase, EffectiveDate: "2025-01-01", Order: 1, Quantity: "10", Gross: "100", Currency: domain.BRL, Notes: "<script>alert(1)</script>"})
	if err != nil {
		t.Fatal(err)
	}
	sale, err := movements.Create(t.Context(), domain.Movement{InvestmentID: investment.ID, Source: "manual", ExternalID: "00000000000000000000000000000002", Type: domain.MovementSale, EffectiveDate: "2025-01-02", Order: 1, Quantity: "8", Gross: "80", Currency: domain.BRL})
	if err != nil {
		t.Fatal(err)
	}
	h, err := NewHandler(cfg, nil, categories, investments, movements)
	if err != nil {
		t.Fatal(err)
	}
	cookie, token := investmentSession(t, h)
	path := "/investimentos/" + strconvFormat(investment.ID) + "/movimentacoes/" + strconvFormat(buy.ID)
	form := url.Values{"version": {"0"}, "action": {"CORRECTION"}, "reason": {"ENTRY_ERROR"}, "type": {"COMPRA"}, "date": {"2025-01-01"}, "order": {"1"}, "quantity": {"5"}, "gross": {"100"}, "currency": {"BRL"}}
	result := perform(t, h, investmentFormRequest(http.MethodPost, path, form, cookie, token, false), http.StatusUnprocessableEntity)
	if !strings.Contains(result.Body.String(), "invalidaria uma venda") {
		t.Fatal("missing replay error")
	}
	cancel := url.Values{"version": {"0"}, "action": {"CANCELLATION"}, "reason": {"DUPLICATE"}}
	perform(t, h, investmentFormRequest(http.MethodPost, path, cancel, cookie, token, false), http.StatusUnprocessableEntity)
	audit, err := movements.Audit(t.Context(), buy.ID)
	if err != nil || len(audit.Revisions) != 0 {
		t.Fatalf("rollback: %#v %v", audit, err)
	}
	form.Set("quantity", "12")
	perform(t, h, investmentFormRequest(http.MethodPost, path, form, cookie, "invalid", false), http.StatusForbidden)
	perform(t, h, investmentFormRequest(http.MethodPost, path, form, cookie, token, false), http.StatusSeeOther)
	audit, err = movements.Audit(t.Context(), buy.ID)
	if err != nil || len(audit.Revisions) != 1 || audit.Original.Quantity != "10" || audit.Revisions[0].Movement.Quantity != "12" {
		t.Fatalf("audit: %#v %v", audit, err)
	}
	perform(t, h, investmentFormRequest(http.MethodPost, path, form, cookie, token, false), http.StatusUnprocessableEntity)
	get := request(http.MethodGet, "")
	get.URL.Path = path
	get.AddCookie(cookie)
	body := perform(t, h, get, http.StatusOK).Body.String()
	for _, text := range []string{"Original", "Revisões", "quantidade 10", "quantidade 12", "ENTRY_ERROR", "&lt;script&gt;alert(1)&lt;/script&gt;", "dados sensíveis legados"} {
		if !strings.Contains(body, text) {
			t.Fatalf("missing %s", text)
		}
	}
	if strings.Contains(body, "<script>alert(1)</script>") {
		t.Fatal("unescaped original notes")
	}
	position, err := movements.Position(t.Context(), investment.ID)
	if err != nil || position.Quantity.String() != "4" {
		t.Fatalf("position: %#v %v", position, err)
	}
	salePath := "/investimentos/" + strconvFormat(investment.ID) + "/movimentacoes/" + strconvFormat(sale.ID)
	perform(t, h, investmentFormRequest(http.MethodPost, salePath, cancel, cookie, token, false), http.StatusSeeOther)
	position, err = movements.Position(t.Context(), investment.ID)
	if err != nil || position.Quantity.String() != "12" {
		t.Fatalf("cancel position: %#v %v", position, err)
	}
	get = request(http.MethodGet, "")
	get.URL.Path = "/investimentos/" + strconvFormat(investment.ID)
	get.AddCookie(cookie)
	listing := perform(t, h, get, http.StatusOK).Body.String()
	if !strings.Contains(listing, "Auditoria de movimentações") || !strings.Contains(listing, salePath) || !strings.Contains(listing, "cancelada") {
		t.Fatal("cancelled movement missing from audit listing")
	}
	get = request(http.MethodGet, "")
	get.URL.Path = salePath
	get.AddCookie(cookie)
	if !strings.Contains(perform(t, h, get, http.StatusOK).Body.String(), "Movimentação cancelada") {
		t.Fatal("missing cancellation history")
	}
}
