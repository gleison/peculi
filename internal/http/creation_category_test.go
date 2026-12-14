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

func TestCreationCategoryReconciliationHTTP(t *testing.T) {
	store, cfg, filename := openCategoryTestStore(t)
	categories := app.NewCategoryService(store.Categories())
	first, err := categories.Create(t.Context(), "legacy-first", "Primeira")
	if err != nil {
		t.Fatal(err)
	}
	second, err := categories.Create(t.Context(), "legacy-second", "Segunda")
	if err != nil {
		t.Fatal(err)
	}
	investments := app.NewInvestmentService(store.Investments())
	handler, err := NewHandler(cfg, nil, categories, investments)
	if err != nil {
		t.Fatal(err)
	}
	cookie, token := investmentSession(t, handler)
	formCreate := basicInvestmentForm("legacy-http", "OUTROS", first.ID)
	perform(t, handler, investmentFormRequest(http.MethodPost, "/investimentos", formCreate, cookie, token, false), http.StatusSeeOther)
	items, err := investments.List(t.Context())
	if err != nil || len(items) != 1 {
		t.Fatalf("items: %v %v", items, err)
	}
	item := items[0]
	// Construct the state produced by migration 010 for a pre-existing investment.
	db, err := sql.Open("sqlite", filename)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec(`DROP TRIGGER investment_creation_category_no_update; UPDATE investment_creation_categories SET category_id=NULL WHERE investment_id=?; CREATE TRIGGER investment_creation_category_no_update BEFORE UPDATE ON investment_creation_categories BEGIN SELECT RAISE(ABORT,'creation category is immutable'); END`, item.ID); err != nil {
		t.Fatal(err)
	}
	path := fmt.Sprintf("/investimentos/%d", item.ID)
	mutation := path + "/categoria-original"
	for _, hx := range []bool{false, true} {
		page := perform(t, handler, investmentFormRequest(http.MethodGet, path, nil, cookie, token, hx), http.StatusOK)
		if !strings.Contains(page.Body.String(), "categoria original não foi preservada") {
			t.Fatal("missing legacy warning")
		}
	}
	form := url.Values{"version": {"0"}, "category_id": {fmt.Sprint(first.ID)}, "evidence": {"Documento <original>"}}
	bad := investmentFormRequest(http.MethodPost, mutation, form, cookie, "", false)
	perform(t, handler, bad, http.StatusForbidden)
	bad = investmentFormRequest(http.MethodPost, mutation, form, cookie, token, false)
	bad.Header.Set("Origin", "http://evil.example")
	perform(t, handler, bad, http.StatusForbidden)
	bad = investmentFormRequest(http.MethodPost, mutation, form, cookie, token, false)
	bad.Host = "evil.example"
	perform(t, handler, bad, http.StatusForbidden)
	handler.ServeHTTP(&lostResponse{header: make(http.Header)}, investmentFormRequest(http.MethodPost, mutation, form, cookie, token, false))
	perform(t, handler, investmentFormRequest(http.MethodPost, mutation, form, cookie, token, true), http.StatusSeeOther)
	revision := url.Values{"version": {"1"}, "category_id": {fmt.Sprint(second.ID)}, "evidence": {"Retificação documentada"}}
	perform(t, handler, investmentFormRequest(http.MethodPost, mutation, revision, cookie, token, false), http.StatusSeeOther)
	perform(t, handler, investmentFormRequest(http.MethodPost, mutation, revision, cookie, token, true), http.StatusSeeOther)
	revision.Set("evidence", "divergente <documento>")
	for _, hx := range []bool{false, true} {
		response := perform(t, handler, investmentFormRequest(http.MethodPost, mutation, revision, cookie, token, hx), http.StatusConflict)
		for _, want := range []string{`name="version" value="1"`, fmt.Sprintf(`value="%d" selected`, second.ID), "divergente &lt;documento&gt;", "Retificação documentada", "Próxima versão no histórico: 2"} {
			if !strings.Contains(response.Body.String(), want) {
				t.Fatalf("missing conflict value %q", want)
			}
		}
	}
	invalid := url.Values{"version": {"2"}, "category_id": {"<inválida>"}, "evidence": {"evidência <origem>"}}
	response := perform(t, handler, investmentFormRequest(http.MethodPost, mutation, invalid, cookie, token, false), http.StatusUnprocessableEntity)
	for _, want := range []string{`name="version" value="2"`, `value="&lt;inválida&gt;" selected`, "evidência &lt;origem&gt;"} {
		if !strings.Contains(response.Body.String(), want) {
			t.Fatalf("missing invalid value %q", want)
		}
	}
	for _, hx := range []bool{false, true} {
		reassign := url.Values{"category_id": {fmt.Sprint(second.ID)}}
		status := http.StatusSeeOther
		if hx {
			status = http.StatusOK
		}
		result := perform(t, handler, investmentFormRequest(http.MethodPost, path+"/categoria", reassign, cookie, token, hx), status)
		if hx && !strings.Contains(result.Body.String(), "Retificação documentada") {
			t.Fatal("reconciliation missing after HTMX reclassification")
		}
		reassign.Set("category_id", "invalid")
		result = perform(t, handler, investmentFormRequest(http.MethodPost, path+"/categoria", reassign, cookie, token, hx), http.StatusUnprocessableEntity)
		if !strings.Contains(result.Body.String(), "Retificação documentada") {
			t.Fatal("reconciliation missing after reclassification error")
		}
		page := perform(t, handler, investmentFormRequest(http.MethodGet, path, nil, cookie, token, hx), http.StatusOK)
		body := page.Body.String()
		for _, want := range []string{"Documento &lt;original&gt;", "Retificação documentada", `name="version" value="2"`} {
			if !strings.Contains(body, want) {
				t.Fatalf("missing %q", want)
			}
		}
	}
}
