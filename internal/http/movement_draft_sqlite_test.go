package localhttp

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/gleison/peculi/internal/app"
	"github.com/gleison/peculi/internal/domain"
)

func TestMovementDraftRecoveryAndLostResponse(t *testing.T) {
	store, cfg, _ := openCategoryTestStore(t)
	defer store.Close()
	categories := app.NewCategoryService(store.Categories())
	category, err := categories.Create(t.Context(), "draft-movement", "Draft")
	if err != nil {
		t.Fatal(err)
	}
	investments := app.NewInvestmentService(store.Investments())
	item, err := investments.Create(t.Context(), domain.Investment{Code: "movement-draft", CategoryID: category.ID, Method: domain.ValuationMANUAL, Asset: domain.Asset{Class: domain.AssetETF, Name: "ETF", Currency: domain.BRL}})
	if err != nil {
		t.Fatal(err)
	}
	movements := app.NewMovementService(store.Movements(), store.Investments())
	handler, err := NewHandler(cfg, nil, categories, investments, movements)
	if err != nil {
		t.Fatal(err)
	}
	cookie, token := investmentSession(t, handler)
	detail := "/investimentos/" + strconvFormat(item.ID)
	for n, tc := range []struct {
		identity string
		fragment bool
	}{{"0123456789abcdef0123456789abcdef", false}, {"fedcba9876543210fedcba9876543210", true}} {
		form := url.Values{"external_id": {tc.identity}, "type": {"COMPRA"}, "date": {"2025-01-02"}, "order": {strconvFormat(int64(n + 1))}, "quantity": {"2"}, "gross": {"200"}, "currency": {"BRL"}, "notes": {"proposta"}, "draft_version": {"1"}, "draft_action": {"save"}}
		expected := http.StatusSeeOther
		if tc.fragment {
			expected = http.StatusOK
		}
		perform(t, handler, investmentFormRequest(http.MethodPost, detail+"/movimentacoes", form, cookie, token, tc.fragment), expected)
		conflicting := url.Values{}
		for key, values := range form {
			conflicting[key] = append([]string(nil), values...)
		}
		conflicting.Set("notes", "Outra janela <b>")
		conflict := perform(t, handler, investmentFormRequest(http.MethodPost, detail+"/movimentacoes", conflicting, cookie, token, tc.fragment), http.StatusConflict)
		if !strings.Contains(conflict.Body.String(), "Rascunho alterado em outra janela") || !strings.Contains(conflict.Body.String(), "Outra janela &lt;b&gt;") {
			t.Fatal("conflict must preserve escaped proposal and recovery guidance")
		}
		if (conflict.Header().Get("X-Peculi-Draft-Conflict") == "true") != tc.fragment {
			t.Fatal("unexpected conflict swap marker")
		}
		before, err := movements.List(t.Context(), item.ID)
		if err != nil || len(before) != n {
			t.Fatalf("draft created movement: %v %v", before, err)
		}
		get := investmentFormRequest(http.MethodGet, detail, nil, cookie, token, tc.fragment)
		get.URL.RawQuery = url.Values{"movement_draft": {tc.identity}}.Encode()
		body := perform(t, handler, get, http.StatusOK).Body.String()
		for _, want := range []string{tc.identity, `name="draft_version" value="2"`, `>proposta</textarea>`} {
			if !strings.Contains(body, want) {
				t.Fatalf("missing %q", want)
			}
		}
		form.Del("draft_action")
		form.Set("draft_version", "2")
		handler.ServeHTTP(&lostResponse{header: make(http.Header)}, investmentFormRequest(http.MethodPost, detail+"/movimentacoes", form, cookie, token, tc.fragment))
		get = investmentFormRequest(http.MethodGet, detail, nil, cookie, token, tc.fragment)
		get.URL.RawQuery = url.Values{"movement_draft": {tc.identity}}.Encode()
		body = perform(t, handler, get, http.StatusOK).Body.String()
		if !strings.Contains(body, `name="draft_version" value="3"`) {
			t.Fatal("missing recovered version")
		}
		form.Set("draft_version", "3")
		perform(t, handler, investmentFormRequest(http.MethodPost, detail+"/movimentacoes", form, cookie, token, tc.fragment), expected)
		after, err := movements.List(t.Context(), item.ID)
		if err != nil || len(after) != n+1 {
			t.Fatalf("duplicate or missing movement: %v %v", after, err)
		}
	}
}
