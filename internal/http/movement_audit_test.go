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
	if !strings.Contains(result.Body.String(), "invalidaria uma venda") || !strings.Contains(result.Body.String(), `name="quantity" value="5"`) {
		t.Fatal("missing replay error or submitted quantity")
	}
	invalid := url.Values{"version": {"0"}, "action": {"CORRECTION"}, "reason": {"DUPLICATE"}, "type": {"VENDA"}, "date": {"<inválida>"}, "order": {"xyz"}, "quantity": {"1,5"}, "gross": {"99"}, "currency": {"BRL"}}
	for _, hx := range []bool{false, true} {
		response := perform(t, h, investmentFormRequest(http.MethodPost, path, invalid, cookie, token, hx), http.StatusUnprocessableEntity)
		for _, want := range []string{`name="date" value="&lt;inválida&gt;"`, `name="order" value="xyz"`, `name="quantity" value="1,5"`, `value="DUPLICATE" selected`, `value="VENDA" selected`} {
			if !strings.Contains(response.Body.String(), want) {
				t.Fatalf("missing submitted value %q", want)
			}
		}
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
	form.Set("quantity", "13")
	conflict := perform(t, h, investmentFormRequest(http.MethodPost, path, form, cookie, token, false), http.StatusUnprocessableEntity)
	for _, want := range []string{`name="quantity" value="13"`, `name="version" value="0"`, "quantidade 12"} {
		if !strings.Contains(conflict.Body.String(), want) {
			t.Fatalf("missing conflict value %q", want)
		}
	}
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
	// The correction was prepared against version zero, before the concurrent cancellation.
	proposal := url.Values{"version": {"0"}, "action": {"CORRECTION"}, "reason": {"ENTRY_ERROR"}, "type": {"VENDA"}, "date": {"2025-01-02"}, "order": {"1"}, "quantity": {"7"}, "gross": {"80"}, "currency": {"BRL"}}
	for _, hx := range []bool{false, true} {
		response := perform(t, h, investmentFormRequest(http.MethodPost, salePath, proposal, cookie, token, hx), http.StatusUnprocessableEntity)
		for _, want := range []string{"Proposta não aplicada", "<dd>7</dd>", "<dd>0</dd>", "não pode ser aplicada"} {
			if !strings.Contains(response.Body.String(), want) {
				t.Fatalf("missing canceled proposal %q", want)
			}
		}
		if strings.Contains(response.Body.String(), "<form") || strings.Contains(response.Body.String(), "reapply_version") {
			t.Fatal("canceled movement exposes a correction form")
		}
	}
	proposal.Set("quantity", "<script>alert(1)</script>")
	responseCanceled := perform(t, h, investmentFormRequest(http.MethodPost, salePath, proposal, cookie, token, false), http.StatusUnprocessableEntity)
	if !strings.Contains(responseCanceled.Body.String(), "&lt;script&gt;alert(1)&lt;/script&gt;") || strings.Contains(responseCanceled.Body.String(), "<script>alert(1)</script>") {
		t.Fatal("canceled proposal was not escaped")
	}
	saleAudit, err := movements.Audit(t.Context(), sale.ID)
	if err != nil || len(saleAudit.Revisions) != 1 || saleAudit.Revisions[0].Action != "CANCELLATION" {
		t.Fatalf("canceled movement changed: %#v %v", saleAudit, err)
	}
	proposal.Set("quantity", "7")
	proposal.Set("reapply_version", strconvFormat(saleAudit.Revisions[0].ID))
	perform(t, h, investmentFormRequest(http.MethodPost, salePath, proposal, cookie, token, false), http.StatusUnprocessableEntity)
	saleAudit, err = movements.Audit(t.Context(), sale.ID)
	if err != nil || len(saleAudit.Revisions) != 1 {
		t.Fatalf("forged confirmation changed canceled movement: %#v %v", saleAudit, err)
	}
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

	// A stale proposal is not rebased until the user explicitly confirms the displayed version.
	form.Set("reapply_version", strconvFormat(audit.Revisions[0].ID))
	perform(t, h, investmentFormRequest(http.MethodPost, path, form, cookie, "invalid", false), http.StatusForbidden)
	perform(t, h, investmentFormRequest(http.MethodPost, path, form, cookie, token, true), http.StatusSeeOther)
	latest, err := movements.Audit(t.Context(), buy.ID)
	if err != nil || len(latest.Revisions) != 2 || latest.Revisions[1].Movement.Quantity != "13" || latest.Revisions[1].PreviousRevisionID != audit.Revisions[0].ID {
		t.Fatalf("confirmed revision: %#v %v", latest, err)
	}
	form.Set("quantity", "14")
	response := perform(t, h, investmentFormRequest(http.MethodPost, path, form, cookie, token, false), http.StatusUnprocessableEntity)
	for _, want := range []string{`name="quantity" value="14"`, `name="version" value="0"`, `name="reapply_version" value="` + strconvFormat(latest.Revisions[1].ID) + `"`, "quantidade 13"} {
		if !strings.Contains(response.Body.String(), want) {
			t.Fatalf("missing concurrent conflict value %q", want)
		}
	}
	unchanged, err := movements.Audit(t.Context(), buy.ID)
	if err != nil || len(unchanged.Revisions) != 2 {
		t.Fatalf("stale confirmation changed history: %#v %v", unchanged, err)
	}
}
