package localhttp

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/gleison/peculi/internal/app"
)

func TestInvestmentDraftRecoveryAndLostResponse(t *testing.T) {
	store, cfg, _ := openCategoryTestStore(t)
	defer store.Close()
	categories := app.NewCategoryService(store.Categories())
	category, err := categories.Create(t.Context(), "draft", "Draft")
	if err != nil {
		t.Fatal(err)
	}
	investments := app.NewInvestmentService(store.Investments())
	handler, err := NewHandler(cfg, nil, categories, investments)
	if err != nil {
		t.Fatal(err)
	}
	cookie, token := investmentSession(t, handler)
	for _, tc := range []struct {
		identity string
		fragment bool
	}{
		{"0123456789abcdef0123456789abcdef", false},
		{"fedcba9876543210fedcba9876543210", true},
	} {
		code := "investment-" + tc.identity
		form := basicInvestmentForm(code, "CDB", category.ID)
		form.Del("identifier_scheme")
		form.Del("identifier_value")
		form.Set("issuer", "Banco")
		form.Set("rate", "0")
		form.Set("draft_version", "1")
		form.Set("draft_action", "save")
		expected := http.StatusSeeOther
		if tc.fragment {
			expected = http.StatusOK
		}
		perform(t, handler, investmentFormRequest(http.MethodPost, "/investimentos", form, cookie, token, tc.fragment), expected)
		conflicting := url.Values{}
		for key, values := range form {
			conflicting[key] = append([]string(nil), values...)
		}
		conflicting.Set("issuer", "Outra janela <b>")
		conflict := perform(t, handler, investmentFormRequest(http.MethodPost, "/investimentos", conflicting, cookie, token, tc.fragment), http.StatusConflict)
		if !strings.Contains(conflict.Body.String(), "Rascunho alterado em outra janela") || !strings.Contains(conflict.Body.String(), "Outra janela &lt;b&gt;") {
			t.Fatal("conflict must preserve escaped proposal and recovery guidance")
		}
		if (conflict.Header().Get("X-Peculi-Draft-Conflict") == "true") != tc.fragment {
			t.Fatal("unexpected conflict swap marker")
		}
		list, err := investments.List(t.Context())
		if err != nil || len(list) != 0 && !tc.fragment {
			t.Fatalf("draft created financial facts: %v %v", list, err)
		}
		get := investmentFormRequest(http.MethodGet, "/investimentos", nil, cookie, token, tc.fragment)
		get.URL.RawQuery = url.Values{"draft": {tc.identity}}.Encode()
		restored := perform(t, handler, get, http.StatusOK).Body.String()
		for _, want := range []string{code, `value="Banco"`, `name="rate" inputmode="decimal" value="0"`, `name="draft_version" value="2"`} {
			if !strings.Contains(restored, want) {
				t.Fatalf("fragment=%v missing %q", tc.fragment, want)
			}
		}
		form.Del("draft_action")
		form.Set("draft_version", "2")
		handler.ServeHTTP(&lostResponse{header: make(http.Header)}, investmentFormRequest(http.MethodPost, "/investimentos", form, cookie, token, tc.fragment))
		// Discover and recover the proposal independently of the lost response.
		index := perform(t, handler, investmentFormRequest(http.MethodGet, "/investimentos", nil, cookie, token, tc.fragment), http.StatusOK).Body.String()
		if !strings.Contains(index, "draft="+tc.identity) {
			t.Fatal("saved proposal not discoverable")
		}
		get = investmentFormRequest(http.MethodGet, "/investimentos", nil, cookie, token, tc.fragment)
		get.URL.RawQuery = url.Values{"draft": {tc.identity}}.Encode()
		restored = perform(t, handler, get, http.StatusOK).Body.String()
		if !strings.Contains(restored, `name="draft_version" value="3"`) {
			t.Fatal("submitted proposal not recovered")
		}
		form.Set("draft_version", "3")
		perform(t, handler, investmentFormRequest(http.MethodPost, "/investimentos", form, cookie, token, tc.fragment), expected)
		list, err = investments.List(t.Context())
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
			t.Fatalf("duplicate or missing investment: %d", count)
		}
	}
}
