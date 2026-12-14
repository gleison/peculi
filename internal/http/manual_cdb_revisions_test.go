package localhttp

import (
	"database/sql"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/gleison/peculi/internal/app"
)

func TestManualCDBRevisionHTTPRecovery(t *testing.T) {
	store, cfg, filename := openCategoryTestStore(t)
	defer store.Close()
	categories := app.NewCategoryService(store.Categories())
	category, err := categories.Create(t.Context(), "revision", "Revisão")
	if err != nil {
		t.Fatal(err)
	}
	investments := app.NewInvestmentService(store.Investments())
	handler, err := NewHandler(cfg, nil, categories, investments)
	if err != nil {
		t.Fatal(err)
	}
	cookie, token := investmentSession(t, handler)
	form := basicInvestmentForm("cdb-revision", "CDB", category.ID)
	form.Del("identifier_scheme")
	form.Del("identifier_value")
	form.Set("issuer", "Original")
	perform(t, handler, investmentFormRequest(http.MethodPost, "/investimentos", form, cookie, token, false), http.StatusSeeOther)
	items, err := investments.List(t.Context())
	if err != nil || len(items) != 1 {
		t.Fatalf("items: %v %v", items, err)
	}
	perform(t, handler, investmentFormRequest(http.MethodPost, "/investimentos", form, cookie, token, false), http.StatusSeeOther)
	db, err := sql.Open("sqlite", filename)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	_, err = db.Exec(`DROP TRIGGER manual_cdb_terms_no_update; UPDATE manual_cdb_terms SET rate_input_text=? WHERE investment_id=?; CREATE TRIGGER manual_cdb_terms_no_update BEFORE UPDATE ON manual_cdb_terms BEGIN SELECT RAISE(ABORT,'manual terms are immutable'); END`, "1\x002", items[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	path := fmt.Sprintf("/investimentos/%d", items[0].ID)
	endpoint := path + "/termos-cdb"
	page := perform(t, handler, investmentFormRequest(http.MethodGet, path, nil, cookie, token, false), http.StatusOK)
	if !strings.Contains(page.Body.String(), "taxa original contém NUL") || strings.Contains(page.Body.String(), "1\x002") {
		t.Fatal("invalid original must be diagnosed, not rendered")
	}
	proposal := url.Values{"version": {"1"}, "issuer": {"Novo"}, "rate": {"0"}, "reason": {"Correção <documento>"}, "origin": {"Contrato"}}
	for _, mode := range []string{"csrf", "origin", "host"} {
		req := investmentFormRequest(http.MethodPost, endpoint, proposal, cookie, token, false)
		switch mode {
		case "csrf":
			req = investmentFormRequest(http.MethodPost, endpoint, proposal, cookie, "", false)
		case "origin":
			req.Header.Set("Origin", "http://evil.example")
		case "host":
			req.Host = "evil.example"
		}
		perform(t, handler, req, http.StatusForbidden)
	}
	handler.ServeHTTP(&lostResponse{header: make(http.Header)}, investmentFormRequest(http.MethodPost, endpoint, proposal, cookie, token, false))
	for _, hx := range []bool{false, true} {
		page := perform(t, handler, investmentFormRequest(http.MethodGet, path, nil, cookie, token, hx), http.StatusOK)
		for _, want := range []string{"Correção &lt;documento&gt;", "Taxa: 0", `name="version" value="2"`} {
			if !strings.Contains(page.Body.String(), want) {
				t.Fatalf("missing %q", want)
			}
		}
		perform(t, handler, investmentFormRequest(http.MethodPost, endpoint, proposal, cookie, token, hx), http.StatusSeeOther)
	}
	second := url.Values{"version": {"2"}, "issuer": {"Novo"}, "reason": {"Outra"}, "origin": {"Contrato"}}
	perform(t, handler, investmentFormRequest(http.MethodPost, endpoint, second, cookie, token, false), http.StatusSeeOther)
	perform(t, handler, investmentFormRequest(http.MethodPost, endpoint, proposal, cookie, token, false), http.StatusSeeOther)
	proposal.Set("rate", "1")
	for _, hx := range []bool{false, true} {
		response := perform(t, handler, investmentFormRequest(http.MethodPost, endpoint, proposal, cookie, token, hx), http.StatusConflict)
		if !strings.Contains(response.Body.String(), `value="1"`) || !strings.Contains(response.Body.String(), "Próxima versão no histórico: 3") {
			t.Fatal("conflict proposal lost")
		}
	}
	history, err := investments.(app.ManualCDBRevisionService).ManualCDBRevisionHistory(t.Context(), items[0].ID)
	if err != nil || len(history) != 2 || history[0].Terms.Rate != "0" || history[1].Terms.Rate != "" {
		t.Fatalf("history: %+v %v", history, err)
	}
	item, err := investments.Get(t.Context(), items[0].ID)
	if err != nil || item.Contract.Issuer != "Original" || item.Contract.Rate != "1\x002" {
		t.Fatalf("original: %+v %v", item, err)
	}
}
