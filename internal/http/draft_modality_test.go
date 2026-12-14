package localhttp

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/gleison/peculi/internal/app"
)

func TestDraftChangeModalityPreservesSubmittedFields(t *testing.T) {
	store, cfg, _ := openCategoryTestStore(t)
	defer store.Close()
	categories := app.NewCategoryService(store.Categories())
	category, err := categories.Create(t.Context(), "draft-class", "Draft")
	if err != nil {
		t.Fatal(err)
	}
	service := app.NewInvestmentService(store.Investments())
	handler, err := NewHandler(cfg, nil, categories, service)
	if err != nil {
		t.Fatal(err)
	}
	cookie, token := investmentSession(t, handler)
	for _, tc := range []struct {
		identity string
		fragment bool
	}{{"11111111111111111111111111111111", false}, {"22222222222222222222222222222222", true}} {
		form := basicInvestmentForm("investment-"+tc.identity, "CDB", category.ID)
		form.Set("issuer", "Banco")
		form.Set("rate", "0")
		form.Set("draft_version", "1")
		form.Set("draft_action", "change_class")
		form.Set("draft_class", "OUTROS")
		status := http.StatusSeeOther
		if tc.fragment {
			status = http.StatusOK
		}
		perform(t, handler, investmentFormRequest(http.MethodPost, "/investimentos", form, cookie, token, tc.fragment), status)
		get := investmentFormRequest(http.MethodGet, "/investimentos", nil, cookie, token, tc.fragment)
		get.URL.RawQuery = url.Values{"draft": {tc.identity}}.Encode()
		body := perform(t, handler, get, http.StatusOK).Body.String()
		for _, value := range []string{`name="class" value="OUTROS"`, `name="issuer" value="Banco"`, `name="rate" inputmode="decimal" value="0"`} {
			if !strings.Contains(body, value) {
				t.Fatalf("fragment=%v missing %q", tc.fragment, value)
			}
		}
	}
}
