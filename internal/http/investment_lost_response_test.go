package localhttp

import (
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/gleison/peculi/internal/app"
)

type lostResponse struct{ header http.Header }

func (w *lostResponse) Header() http.Header     { return w.header }
func (*lostResponse) WriteHeader(int)           {}
func (*lostResponse) Write([]byte) (int, error) { return 0, errors.New("connection lost") }

func TestNewCustomIndexerRejectsAmbiguousUnit(t *testing.T) {
	handler, categories := composedInvestmentHandler(t)
	category, err := (*categories).Create(t.Context(), "custom-unit", "Custom")
	if err != nil {
		t.Fatal(err)
	}
	cookie, token := investmentSession(t, handler)
	form := basicInvestmentForm("custom-ambiguous", "CDB", category.ID)
	form.Set("issuer", "Banco")
	form.Set("contracted_on", "2026-01-01")
	form.Set("maturity", "2030-01-01")
	form.Set("indexer", "OUTRO_MANUAL")
	form.Set("rate", "1")
	form.Set("rate_unit", "ambiguo")
	form.Set("custom_indexer", "Índice")
	form.Set("convention", "convenção")
	response := perform(t, handler, investmentFormRequest(http.MethodPost, "/investimentos", form, cookie, token, false), http.StatusUnprocessableEntity)
	if !strings.Contains(response.Body.String(), "escolha ANNUAL_PERCENT") || !strings.Contains(response.Body.String(), `value="ambiguo"`) {
		t.Fatal("unit error or submitted value missing")
	}
}

func TestCDBLostResponseRetryWithSameSubmission(t *testing.T) {
	store, cfg, _ := openCategoryTestStore(t)
	defer store.Close()
	categories := app.NewCategoryService(store.Categories())
	category, err := categories.Create(t.Context(), "lost", "Lost")
	if err != nil {
		t.Fatal(err)
	}
	investments := app.NewInvestmentService(store.Investments())
	handler, err := NewHandler(cfg, nil, categories, investments)
	if err != nil {
		t.Fatal(err)
	}
	cookie, token := investmentSession(t, handler)
	for _, fragment := range []bool{false, true} {
		code := "lost-full"
		if fragment {
			code = "lost-fragment"
		}
		form := basicInvestmentForm(code, "CDB", category.ID)
		form.Del("identifier_scheme")
		form.Del("identifier_value")
		form.Set("issuer", "Banco")
		form.Set("contracted_on", "2026-01-01")
		form.Set("maturity", "2030-01-01")
		form.Set("indexer", "CDI_PERCENT")
		form.Set("rate", "100")
		form.Set("rate_unit", "PERCENT_OF_CDI")
		form.Set("convention", "CDI")
		handler.ServeHTTP(&lostResponse{header: make(http.Header)}, investmentFormRequest(http.MethodPost, "/investimentos", form, cookie, token, fragment))
		lookupRequest := investmentFormRequest(http.MethodGet, "/investimentos", nil, cookie, token, fragment)
		lookupRequest.URL.RawQuery = url.Values{"code": {code}}.Encode()
		lookup := perform(t, handler, lookupRequest, http.StatusOK)
		if !strings.Contains(lookup.Body.String(), "Manual CDB</a>") || strings.Contains(lookup.Body.String(), "Nenhum investimento encontrado com esta chave") {
			t.Fatalf("fragment=%v: persisted investment missing from lookup", fragment)
		}
		missingRequest := investmentFormRequest(http.MethodGet, "/investimentos", nil, cookie, token, fragment)
		missingRequest.URL.RawQuery = url.Values{"code": {code + "-missing"}}.Encode()
		missing := perform(t, handler, missingRequest, http.StatusOK)
		if !strings.Contains(missing.Body.String(), "Nenhum investimento encontrado com esta chave") || strings.Contains(missing.Body.String(), "Manual CDB</a>") {
			t.Fatalf("fragment=%v: lookup did not filter by exact key", fragment)
		}
		status := http.StatusSeeOther
		if fragment {
			status = http.StatusOK
		}
		perform(t, handler, investmentFormRequest(http.MethodPost, "/investimentos", form, cookie, token, fragment), status)
		list, err := investments.List(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		count := 0
		for _, item := range list {
			if item.Code == code {
				count++
			}
		}
		if count != 1 {
			t.Fatalf("fragment=%v count=%d", fragment, count)
		}
	}
}
