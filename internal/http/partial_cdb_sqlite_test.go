package localhttp

import (
	"net/http"
	"testing"

	"github.com/gleison/peculi/internal/app"
)

func TestPartialCDBLostResponseRetry(t *testing.T) {
	store, cfg, _ := openCategoryTestStore(t)
	defer store.Close()
	categories := app.NewCategoryService(store.Categories())
	category, err := categories.Create(t.Context(), "partial", "Partial")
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
		code := "partial-full"
		if fragment {
			code = "partial-htmx"
		}
		form := basicInvestmentForm(code, "CDB", category.ID)
		form.Del("identifier_scheme")
		form.Del("identifier_value")
		form.Set("issuer", "Banco")
		form.Set("rate", "0")
		handler.ServeHTTP(&lostResponse{header: make(http.Header)}, investmentFormRequest(http.MethodPost, "/investimentos", form, cookie, token, fragment))
		status := http.StatusSeeOther
		if fragment {
			status = http.StatusOK
		}
		perform(t, handler, investmentFormRequest(http.MethodPost, "/investimentos", form, cookie, token, fragment), status)
		items, err := investments.List(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		count := 0
		for _, item := range items {
			if item.Code == code {
				count++
				if item.Contract == nil || item.Contract.Issuer != "Banco" || item.Contract.Rate != "0" || item.Contract.Maturity != "" {
					t.Fatalf("terms: %+v", item.Contract)
				}
			}
		}
		if count != 1 {
			t.Fatalf("fragment=%v count=%d", fragment, count)
		}
	}
}
