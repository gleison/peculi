package localhttp

import (
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/gleison/peculi/internal/app"
	"github.com/gleison/peculi/internal/domain"
	"github.com/gleison/peculi/internal/storage"
)

var regexpCSRF = regexp.MustCompile(`<meta name="csrf-token" content="([^"]+)">`)

func strconvFormat(id int64) string { return strconv.FormatInt(id, 10) }

func composedInvestmentHandler(t *testing.T) (http.Handler, *app.CategoryService) {
	t.Helper()
	store, cfg, _ := openCategoryTestStore(t)
	categories := app.NewCategoryService(store.Categories())
	service := app.NewInvestmentService(store.Investments())
	h, err := NewHandler(cfg, nil, categories, service)
	if err != nil {
		t.Fatal(err)
	}
	return h, &categories
}

func investmentSession(t *testing.T, h http.Handler) (*http.Cookie, string) {
	t.Helper()
	r := request(http.MethodGet, "")
	r.URL.Path = "/investimentos"
	w := perform(t, h, r, http.StatusOK)
	cookie := w.Result().Cookies()[0]
	match := regexpCSRF.FindStringSubmatch(w.Body.String())
	if len(match) != 2 {
		t.Fatal("investment page lacks CSRF token")
	}
	return cookie, match[1]
}

func investmentFormRequest(method, path string, values url.Values, cookie *http.Cookie, token string, htmx bool) *http.Request {
	r := request(method, values.Encode())
	r.URL.Path = path
	r.AddCookie(cookie)
	r.Header.Set("Origin", "http://"+testAuthority)
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.Header.Set("X-CSRF-Token", token)
	if htmx {
		r.Header.Set("HX-Request", "true")
	}
	return r
}

func basicInvestmentForm(code, class string, category int64) url.Values {
	v := url.Values{"code": {code}, "class": {class}, "name": {"Manual " + class}, "currency": {"USD"}, "location_country": {"US"}, "issuer_country": {"CA"}, "method": {"MANUAL"}, "category_id": {strconvFormat(category)}, "identifier_scheme": {"CUSIP"}, "identifier_value": {" x-123 "}}
	return v
}

func TestEmptySelectorsRemainRejectedOnFullAndHTMXResponses(t *testing.T) {
	store, cfg, _ := openCategoryTestStore(t)
	defer store.Close()
	categories := app.NewCategoryService(store.Categories())
	category, err := categories.Create(t.Context(), "selectors", "Selectors")
	if err != nil {
		t.Fatal(err)
	}
	investments := app.NewInvestmentService(store.Investments())
	item, err := investments.Create(t.Context(), domain.Investment{Code: "selectors", CategoryID: category.ID, Method: domain.ValuationMANUAL, Asset: domain.Asset{Class: domain.AssetETF, Name: "ETF", Currency: domain.BRL}})
	if err != nil {
		t.Fatal(err)
	}
	movements := app.NewMovementService(store.Movements(), store.Investments())
	h, err := NewHandler(cfg, nil, categories, investments, movements)
	if err != nil {
		t.Fatal(err)
	}
	cookie, token := investmentSession(t, h)
	for _, fragment := range []bool{false, true} {
		investment := basicInvestmentForm("empty-currency", "ETF", category.ID)
		investment.Set("currency", "")
		response := perform(t, h, investmentFormRequest(http.MethodPost, "/investimentos", investment, cookie, token, fragment), http.StatusUnprocessableEntity)
		if !strings.Contains(response.Body.String(), `<select name="currency" required><option value="" selected>Valor vazio enviado (rejeitado)</option>`) {
			t.Errorf("fragment=%v: empty currency not preserved", fragment)
		}
		for _, tc := range []struct{ value, expected string }{
			{"", `<option value="" selected>Valor vazio enviado (rejeitado)</option>`},
			{"BAD<&", `<option value="BAD&lt;&amp;" selected>Valor enviado: BAD&lt;&amp; (rejeitado ou indisponível neste formulário)</option>`},
		} {
			form := basicInvestmentForm("bad-method", "ETF", category.ID)
			form.Set("method", tc.value)
			result := perform(t, h, investmentFormRequest(http.MethodPost, "/investimentos", form, cookie, token, fragment), http.StatusUnprocessableEntity)
			if !strings.Contains(result.Body.String(), tc.expected) {
				t.Errorf("fragment=%v method=%q: missing %s", fragment, tc.value, tc.expected)
			}
		}
		trade := url.Values{"external_id": {"00000000000000000000000000000001"}, "type": {""}, "date": {"2025-01-02"}, "order": {"1"}, "quantity": {"2"}, "gross": {"200"}, "currency": {"BRL"}}
		path := "/investimentos/" + strconvFormat(item.ID) + "/movimentacoes"
		response = perform(t, h, investmentFormRequest(http.MethodPost, path, trade, cookie, token, fragment), http.StatusUnprocessableEntity)
		if !strings.Contains(response.Body.String(), `<select name="type" required><option value="" selected>Valor vazio enviado (rejeitado)</option>`) {
			t.Errorf("fragment=%v: empty movement type not preserved", fragment)
		}
	}
}

func TestInvestmentModalityFormsAndGeneratedCode(t *testing.T) {
	h, categories := composedInvestmentHandler(t)
	category, err := (*categories).Create(t.Context(), "test", "Categoria")
	if err != nil {
		t.Fatal(err)
	}
	cookie, token := investmentSession(t, h)
	codePattern := regexp.MustCompile(`name="code" value="(investment-[0-9a-f]{32})"`)
	for _, class := range []string{"ACAO", "FII", "ETF", "STOCK", "REIT", "TESOURO", "CDB", "OUTROS"} {
		t.Run(class, func(t *testing.T) {
			r := request(http.MethodGet, "")
			r.URL.Path = "/investimentos"
			r.URL.RawQuery = "class=" + class
			body := perform(t, h, r, http.StatusOK).Body.String()
			match := codePattern.FindStringSubmatch(body)
			if len(match) != 2 || !strings.Contains(body, `name="class" value="`+class+`"`) {
				t.Fatal("missing generated code or class")
			}
			if strings.Contains(body, `name="treasury_type"`) != (class == "TESOURO") || strings.Contains(body, `name="issuer"`) != (class == "CDB") {
				t.Fatal("fields do not match modality")
			}
			values := basicInvestmentForm(match[1], class, category.ID)
			values.Del("identifier_scheme")
			values.Del("identifier_value")
			if class == "TESOURO" {
				values.Set("treasury_type", "Tesouro IPCA+")
				values.Set("treasury_maturity", "2035-05-15")
			}
			if class == "CDB" {
				values.Set("issuer", "Banco")
				values.Set("contracted_on", "2026-01-01")
				values.Set("maturity", "2030-01-01")
				values.Set("indexer", "CDI_PERCENT")
				values.Set("rate", "100")
				values.Set("rate_unit", "PERCENT_OF_CDI")
				values.Set("convention", "CDI")
			}
			perform(t, h, investmentFormRequest(http.MethodPost, "/investimentos", values, cookie, token, false), http.StatusSeeOther)
			perform(t, h, investmentFormRequest(http.MethodPost, "/investimentos", values, cookie, token, false), http.StatusSeeOther)
		})
	}
}

func TestInvestmentSQLiteFullPageHTMXCreateDetailAndCategoryHistory(t *testing.T) {
	store, cfg, _ := openCategoryTestStore(t)
	closed := false
	t.Cleanup(func() {
		if !closed {
			_ = store.Close()
		}
	})
	categoryService := app.NewCategoryService(store.Categories())
	investmentService := app.NewInvestmentService(store.Investments())
	h, err := NewHandler(cfg, nil, categoryService, investmentService)
	if err != nil {
		t.Fatal(err)
	}
	active, err := categoryService.Create(t.Context(), "current", "Current")
	if err != nil {
		t.Fatal(err)
	}
	other, err := categoryService.Create(t.Context(), "other", "Other")
	if err != nil {
		t.Fatal(err)
	}
	archived, err := categoryService.Create(t.Context(), "old", "Archived")
	if err != nil {
		t.Fatal(err)
	}
	date := domain.CivilDate("2032-02-29")
	goal := &domain.Goal{Total: "100000000000000.01", Currency: domain.USD, TargetDate: &date}
	archived, err = categoryService.SetGoal(t.Context(), archived.ID, goal)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := categoryService.Archive(t.Context(), archived.ID); err != nil {
		t.Fatal(err)
	}
	cookie, token := investmentSession(t, h)

	values := basicInvestmentForm("stable-stock", "STOCK", active.ID)
	values.Set("exchange", "NYSE")
	values.Set("symbol", "XYZ")
	values.Set("cnpj", "")
	created := perform(t, h, investmentFormRequest(http.MethodPost, "/investimentos", values, cookie, token, true), http.StatusOK)
	body := created.Body.String()
	assertInvestmentMutationFragment(t, body)
	if !strings.Contains(body, "Investimento salvo.") || !strings.Contains(body, "stable-stock") || !strings.Contains(body, "NYSE") || !strings.Contains(body, "US") || !strings.Contains(body, "CA") || !strings.Contains(body, "Other") {
		t.Fatalf("HTMX create/list did not preserve identity, categories and shell: %s", body)
	}
	if strings.Contains(body, `<nav class="navigation"`) || strings.Contains(body, `id="page-content"`) {
		t.Fatal("HTMX mutation response included the full navigation wrapper")
	}

	list := request(http.MethodGet, "")
	list.URL.Path = "/investimentos"
	listResponse := perform(t, h, list, http.StatusOK)
	if !strings.Contains(listResponse.Body.String(), "stable-stock") {
		t.Fatal("full-page list omitted created investment")
	}

	// Resolve the created identifier through the service, then verify independent detail fields.
	// The route's generated investment ID starts at one in this isolated database.
	detail := request(http.MethodGet, "")
	detail.URL.Path = "/investimentos/1"
	detailResponse := perform(t, h, detail, http.StatusOK)
	hxDetail := request(http.MethodGet, "")
	hxDetail.URL.Path = "/investimentos/1"
	hxDetail.Header.Set("HX-Request", "true")
	hxDetailResponse := perform(t, h, hxDetail, http.StatusOK).Body.String()
	if !strings.Contains(hxDetailResponse, `<div id="page-content"`) || !strings.Contains(hxDetailResponse, `id="investimentos-conteudo"`) {
		t.Fatalf("HTMX detail did not retain the full #page-content navigation fragment: %q", hxDetailResponse)
	}
	for _, field := range []string{"stable-stock", "NYSE", "XYZ", "US", "CA", "CUSIP", "x-123", "Current"} {
		if !strings.Contains(detailResponse.Body.String(), field) {
			t.Errorf("detail omitted %q", field)
		}
	}

	change := url.Values{"category_id": {strconvFormat(other.ID)}}
	changed := perform(t, h, investmentFormRequest(http.MethodPost, "/investimentos/1/categoria", change, cookie, token, true), http.StatusOK)
	assertInvestmentMutationFragment(t, changed.Body.String())
	if !strings.Contains(changed.Body.String(), "Categoria atualizada.") || !strings.Contains(changed.Body.String(), "Other") {
		t.Fatal("HTMX reassignment did not show current category")
	}
	invalid := url.Values{"category_id": {strconvFormat(archived.ID)}}
	rejected := perform(t, h, investmentFormRequest(http.MethodPost, "/investimentos/1/categoria", invalid, cookie, token, true), http.StatusUnprocessableEntity)
	assertInvestmentMutationFragment(t, rejected.Body.String())
	if !strings.Contains(rejected.Body.String(), "categoria não está ativa") {
		t.Fatal("archived category rejection was not explained")
	}
	missing := url.Values{"category_id": {"9999"}}
	missingResponse := perform(t, h, investmentFormRequest(http.MethodPost, "/investimentos/1/categoria", missing, cookie, token, true), http.StatusUnprocessableEntity)
	assertInvestmentMutationFragment(t, missingResponse.Body.String())
	if !strings.Contains(missingResponse.Body.String(), "categoria informada não existe") {
		t.Fatal("missing category was not mapped to a retained validation response")
	}
	// GET must not mutate the assignment.
	check := request(http.MethodGet, "")
	check.URL.Path = "/investimentos/1"
	final := perform(t, h, check, http.StatusOK)
	if !strings.Contains(final.Body.String(), "Other") {
		t.Fatal("safe detail GET changed current category")
	}

	before, err := investmentService.Get(t.Context(), 1)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	closed = true
	reopened, err := storage.Open(t.Context(), cfg.DatabasePath())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = reopened.Close() })
	reopenedCategories := app.NewCategoryService(reopened.Categories())
	reopenedInvestments := app.NewInvestmentService(reopened.Investments())
	if _, err := NewHandler(cfg, nil, reopenedCategories, reopenedInvestments); err != nil {
		t.Fatal(err)
	}
	after, err := reopenedInvestments.Get(t.Context(), before.ID)
	if err != nil {
		t.Fatal(err)
	}
	if after.ID != before.ID || after.Code != before.Code || after.CategoryID != other.ID || after.Asset.Symbol != before.Asset.Symbol || after.Asset.Symbol != "XYZ" || len(after.Asset.Identifiers) != len(before.Asset.Identifiers) || len(after.Asset.Identifiers) != 1 || after.Asset.Identifiers[0] != before.Asset.Identifiers[0] {
		t.Fatalf("investment identity or reassignment changed after reopen: before=%#v after=%#v", before, after)
	}
	persistedCategories, err := reopenedCategories.List(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	var persisted domain.Category
	for _, category := range persistedCategories {
		if category.ID == archived.ID {
			persisted = category
			break
		}
	}
	if persisted.ID != archived.ID || persisted.Code != archived.Code || persisted.Name != archived.Name || !persisted.Archived || persisted.Goal == nil || persisted.Goal.Total != goal.Total || persisted.Goal.Currency != goal.Currency || persisted.Goal.TargetDate == nil || *persisted.Goal.TargetDate != *goal.TargetDate {
		t.Fatalf("archived category/goal changed after reopen: %#v", persisted)
	}
}

func TestMovementHTTPRoundTripSecurityIdempotencyAndPosition(t *testing.T) {
	store, cfg, _ := openCategoryTestStore(t)
	defer store.Close()
	categories := app.NewCategoryService(store.Categories())
	category, err := categories.Create(t.Context(), "trades", "Trades")
	if err != nil {
		t.Fatal(err)
	}
	investments := app.NewInvestmentService(store.Investments())
	investment, err := investments.Create(t.Context(), domain.Investment{Code: "movement-http", CategoryID: category.ID, State: domain.InvestmentOpen, Method: domain.ValuationMANUAL, Asset: domain.Asset{Class: domain.AssetETF, Name: "Movement ETF", Currency: domain.BRL}})
	if err != nil {
		t.Fatal(err)
	}
	movements := app.NewMovementService(store.Movements(), store.Investments())
	h, err := NewHandler(cfg, nil, categories, investments, movements)
	if err != nil {
		t.Fatal(err)
	}
	cookie, token := investmentSession(t, h)
	get := request(http.MethodGet, "")
	get.URL.Path = "/investimentos/" + strconvFormat(investment.ID)
	get.AddCookie(cookie)
	page := perform(t, h, get, http.StatusOK).Body.String()
	match := regexp.MustCompile(`name="external_id" value="([0-9a-f]{32})"`).FindStringSubmatch(page)
	if len(match) != 2 {
		t.Fatal("missing server-generated submission ID")
	}
	values := url.Values{"external_id": {match[1]}, "type": {"COMPRA"}, "date": {"2025-01-02"}, "order": {"1"}, "quantity": {"2"}, "unit_price": {"100"}, "gross": {"200"}, "currency": {"BRL"}, "fees": {"2.50"}, "tax_withheld": {"1.25"}, "negotiation_date": {"2025-01-02"}, "settlement_date": {"2025-01-03"}, "notes": {"manuala"}}
	path := "/investimentos/" + strconvFormat(investment.ID) + "/movimentacoes"
	malicious := url.Values{}
	for k, v := range values {
		malicious[k] = append([]string(nil), v...)
	}
	malicious.Set("source", "Bearer synthetic-secret")
	rejected := perform(t, h, investmentFormRequest(http.MethodPost, path, malicious, cookie, token, false), http.StatusBadRequest)
	if strings.Contains(rejected.Body.String(), "synthetic-secret") {
		t.Fatal("credential echoed")
	}
	malicious.Del("source")
	malicious.Set("external_id", "https://provider.test/?key=synthetic-secret")
	rejected = perform(t, h, investmentFormRequest(http.MethodPost, path, malicious, cookie, token, false), http.StatusBadRequest)
	if strings.Contains(rejected.Body.String(), "synthetic-secret") {
		t.Fatal("credential echoed")
	}
	created := perform(t, h, investmentFormRequest(http.MethodPost, path, values, cookie, token, true), http.StatusOK)
	if !strings.Contains(created.Body.String(), "Quantidade: 2") || !strings.Contains(created.Body.String(), "imposto retido 1.25") {
		t.Fatalf("movement detail omitted position or tax: %s", created.Body.String())
	}
	retry := perform(t, h, investmentFormRequest(http.MethodPost, path, values, cookie, token, false), http.StatusSeeOther)
	if retry.Header().Get("Location") != "/investimentos/"+strconvFormat(investment.ID)+"?notice=saved" {
		t.Fatalf("retry location=%q", retry.Header().Get("Location"))
	}
	items, err := movements.List(t.Context(), investment.ID)
	if err != nil || len(items) != 1 || items[0].TaxWithheld == nil || *items[0].TaxWithheld != domain.Money("1.25") {
		t.Fatalf("persisted movement=%#v err=%v", items, err)
	}
	invalid := url.Values{}
	for key, submitted := range values {
		invalid[key] = append([]string(nil), submitted...)
	}
	invalid.Set("external_id", "00000000000000000000000000000002")
	invalid.Set("quantity", "-1")
	errorResponse := perform(t, h, investmentFormRequest(http.MethodPost, path, invalid, cookie, token, true), http.StatusUnprocessableEntity)
	assertInvestmentMutationFragment(t, errorResponse.Body.String())
	if !strings.Contains(errorResponse.Body.String(), `value="-1"`) || !strings.Contains(errorResponse.Body.String(), `role="alert"`) {
		t.Fatalf("validation response did not preserve form: %s", errorResponse.Body.String())
	}
	badOrigin := investmentFormRequest(http.MethodPost, path, values, cookie, token, false)
	badOrigin.Header.Set("Origin", "http://evil.test")
	perform(t, h, badOrigin, http.StatusForbidden)
	missingCSRF := investmentFormRequest(http.MethodPost, path, values, cookie, "invalid", false)
	perform(t, h, missingCSRF, http.StatusForbidden)
	large := request(http.MethodPost, strings.Repeat("x", int(BodyLimit+1)))
	large.URL.Path = path
	large.AddCookie(cookie)
	large.Header.Set("Origin", "http://"+testAuthority)
	large.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	large.Header.Set("X-CSRF-Token", token)
	perform(t, h, large, http.StatusRequestEntityTooLarge)
	wrongMethod := request(http.MethodGet, "")
	wrongMethod.URL.Path = path
	perform(t, h, wrongMethod, http.StatusMethodNotAllowed)
}

func TestReassignmentRetainsMovementContextAndSubmission(t *testing.T) {
	for _, tc := range []struct {
		name        string
		htmx, valid bool
	}{
		{"htmx-success", true, true}, {"htmx-error", true, false},
		{"native-success", false, true}, {"native-error", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store, cfg, _ := openCategoryTestStore(t)
			defer store.Close()
			categories := app.NewCategoryService(store.Categories())
			first, err := categories.Create(t.Context(), "first", "First")
			if err != nil {
				t.Fatal(err)
			}
			second, err := categories.Create(t.Context(), "second", "Second")
			if err != nil {
				t.Fatal(err)
			}
			investments := app.NewInvestmentService(store.Investments())
			item, err := investments.Create(t.Context(), domain.Investment{Code: "test", CategoryID: first.ID, State: domain.InvestmentOpen, Method: domain.ValuationMANUAL, Asset: domain.Asset{Class: domain.AssetETF, Name: "Fund", Currency: domain.BRL}})
			if err != nil {
				t.Fatal(err)
			}
			movements := app.NewMovementService(store.Movements(), store.Investments())
			h, err := NewHandler(cfg, nil, categories, investments, movements)
			if err != nil {
				t.Fatal(err)
			}
			cookie, token := investmentSession(t, h)
			path := "/investimentos/" + strconvFormat(item.ID)
			movementPath := path + "/movimentacoes"
			trade := url.Values{"external_id": {"00000000000000000000000000000001"}, "type": {"COMPRA"}, "date": {"2025-01-02"}, "order": {"1"}, "quantity": {"2"}, "gross": {"200"}, "currency": {"BRL"}}
			perform(t, h, investmentFormRequest(http.MethodPost, movementPath, trade, cookie, token, true), http.StatusOK)
			categoryID := strconvFormat(second.ID)
			status := http.StatusOK
			if !tc.valid {
				categoryID = "9999"
				status = http.StatusUnprocessableEntity
			} else if !tc.htmx {
				status = http.StatusSeeOther
			}
			response := perform(t, h, investmentFormRequest(http.MethodPost, path+"/categoria", url.Values{"category_id": {categoryID}}, cookie, token, tc.htmx), status)
			if tc.valid && !tc.htmx {
				get := request(http.MethodGet, "")
				get.URL.Path = path
				get.AddCookie(cookie)
				response = perform(t, h, get, http.StatusOK)
			}
			body := response.Body.String()
			for _, expected := range []string{"Quantidade: 2", "Custo remanescente: 200", "2025-01-02", "Histórico e revisão"} {
				if !strings.Contains(body, expected) {
					t.Fatalf("missing %q in response: %s", expected, body)
				}
			}
			if !tc.valid && !strings.Contains(body, "categoria informada não existe") {
				t.Fatal("missing validation error")
			}
			match := regexp.MustCompile(`name="external_id" value="([0-9a-f]{32})"`).FindStringSubmatch(body)
			if len(match) != 2 {
				t.Fatal("missing movement submission token")
			}
			trade.Set("external_id", match[1])
			trade.Set("order", "2")
			perform(t, h, investmentFormRequest(http.MethodPost, movementPath, trade, cookie, token, true), http.StatusOK)
			items, err := movements.List(t.Context(), item.ID)
			if err != nil || len(items) != 2 {
				t.Fatalf("subsequent movement: %d, %v", len(items), err)
			}
		})
	}
}

func assertInvestmentMutationFragment(t *testing.T, body string) {
	t.Helper()
	body = strings.TrimSpace(body)
	if !strings.HasPrefix(body, `<section id="investimentos-conteudo"`) || strings.Count(body, `id="investimentos-conteudo"`) != 1 {
		t.Fatalf("mutation response root does not match #investimentos-conteudo: %q", body)
	}
	for _, forbidden := range []string{`id="page-content"`, `<nav `, `<!doctype html>`, `<html`, `<body`} {
		if strings.Contains(body, forbidden) {
			t.Fatalf("mutation response includes full-page wrapper %q: %q", forbidden, body)
		}
	}
	if !strings.HasSuffix(strings.TrimSpace(body), `</section>`) {
		t.Fatalf("mutation response does not contain the exact target section: %q", body)
	}
}

func TestInvestmentSQLiteCDBTermsRoundTripConflictRetentionAndNativeRedirect(t *testing.T) {
	h, categoryService := composedInvestmentHandler(t)
	category, err := (*categoryService).Create(t.Context(), "income", "Income")
	if err != nil {
		t.Fatal(err)
	}
	cookie, token := investmentSession(t, h)
	values := basicInvestmentForm("cdb-2026-a", "CDB", category.ID)
	values.Set("name", "Banco & <Seguro>")
	values.Set("currency", "BRL")
	values.Set("location_country", "BR")
	values.Set("issuer_country", "BR")
	values.Set("identifier_scheme", "")
	values.Set("identifier_value", "")
	values.Set("issuer", "Banco exemplo")
	values.Set("contracted_on", "2026-01-15")
	values.Set("maturity", "2030-01-15")
	values.Set("indexer", "CDI_PERCENT")
	values.Set("rate", "110.00")
	values.Set("rate_unit", "PERCENT_OF_CDI")
	values.Set("convention", "110% CDI diário; sem cálculo")
	values.Set("method", "ESTIMATIVA")
	response := perform(t, h, investmentFormRequest(http.MethodPost, "/investimentos", values, cookie, token, false), http.StatusSeeOther)
	if response.Header().Get("Location") != "/investimentos?notice=saved" {
		t.Fatalf("native create redirect = %q", response.Header().Get("Location"))
	}
	get := request(http.MethodGet, "")
	get.URL.Path = "/investimentos/1"
	detail := perform(t, h, get, http.StatusOK).Body.String()
	for _, field := range []string{"Banco &amp; &lt;Seguro&gt;", "110.00", "PERCENT_OF_CDI", "110% CDI diário; sem cálculo", "CDI_PERCENT", "2030-01-15"} {
		if !strings.Contains(detail, field) {
			t.Errorf("escaped detail lost %q: %s", field, detail)
		}
	}
	if strings.Contains(detail, "Posição acompanhada") || strings.Contains(detail, "Registrar compra ou venda") {
		t.Fatalf("quantity movement controls rendered for CDB: %s", detail)
	}

	invalid := basicInvestmentForm("bad-method", "CDB", category.ID)
	invalid.Set("issuer", "Emissor")
	invalid.Set("contracted_on", "2026-01-01")
	invalid.Set("maturity", "2030-01-01")
	invalid.Set("indexer", "PREFIXADO_ANUAL")
	invalid.Set("rate", "12")
	invalid.Set("rate_unit", "ANNUAL_PERCENT")
	invalid.Set("convention", "12% a.a.")
	invalid.Set("method", "ESTIMATIVA")
	invalid.Set("name", "Retained <invalid>")
	failed := perform(t, h, investmentFormRequest(http.MethodPost, "/investimentos", invalid, cookie, token, true), http.StatusUnprocessableEntity)
	assertInvestmentMutationFragment(t, failed.Body.String())
	if !strings.Contains(failed.Body.String(), "Retained &lt;invalid&gt;") || !strings.Contains(failed.Body.String(), "Confira os dados do instrumento") {
		t.Fatal("422 did not retain escaped submitted fields and validation feedback")
	}

	// Distinct CDB contracts with otherwise equal terms remain independent.
	second := values
	second = url.Values{}
	for k, v := range values {
		second[k] = append([]string(nil), v...)
	}
	second.Set("code", "cdb-2026-b")
	second.Set("method", "MANUAL")
	secondResponse := perform(t, h, investmentFormRequest(http.MethodPost, "/investimentos", second, cookie, token, true), http.StatusOK)
	if !strings.Contains(secondResponse.Body.String(), "cdb-2026-b") {
		t.Fatal("distinct CDB code with same terms was not accepted")
	}
	changedRetry := url.Values{}
	for key, submitted := range values {
		changedRetry[key] = append([]string(nil), submitted...)
	}
	changedRetry.Set("rate", "111")
	conflict := perform(t, h, investmentFormRequest(http.MethodPost, "/investimentos", changedRetry, cookie, token, true), http.StatusUnprocessableEntity)
	if !strings.Contains(conflict.Body.String(), "cdb-2026-a") || !strings.Contains(conflict.Body.String(), "111") || !strings.Contains(conflict.Body.String(), "já existe") {
		t.Fatal("same-code changed terms were not rejected with submitted form retained")
	}
	custom := url.Values{}
	for key, values := range values {
		custom[key] = append([]string(nil), values...)
	}
	custom.Set("code", "cdb-custom")
	custom.Set("indexer", "OUTRO_MANUAL")
	custom.Set("rate", "1.2345")
	custom.Set("rate_unit", "ANNUAL_SPREAD_PERCENT")
	custom.Set("custom_indexer", "Índice proprietário")
	custom.Set("convention", "Condição customizada exata")
	custom.Set("method", "MANUAL")
	customResponse := perform(t, h, investmentFormRequest(http.MethodPost, "/investimentos", custom, cookie, token, true), http.StatusOK)
	if !strings.Contains(customResponse.Body.String(), "cdb-custom") {
		t.Fatal("custom CDB terms were rejected")
	}
	customDetail := request(http.MethodGet, "")
	customDetail.URL.Path = "/investimentos/3"
	customBody := perform(t, h, customDetail, http.StatusOK).Body.String()
	for _, field := range []string{"ANNUAL_SPREAD_PERCENT", "Índice proprietário", "Condição customizada exata", "1.2345"} {
		if !strings.Contains(customBody, field) {
			t.Errorf("custom CDB field not preserved: %q", field)
		}
	}
}

func TestInvestmentValidationRendersIdentifierAndPreservesValuesWithoutJSAndHTMX(t *testing.T) {
	h, categories := composedInvestmentHandler(t)
	category, err := (*categories).Create(t.Context(), "validation", "Validation")
	if err != nil {
		t.Fatal(err)
	}
	cookie, token := investmentSession(t, h)
	for _, htmx := range []bool{false, true} {
		values := basicInvestmentForm("partial-identifier", "ETF", category.ID)
		values.Set("identifier_value", "")
		values.Set("name", "Preservado <ETF>")
		response := perform(t, h, investmentFormRequest(http.MethodPost, "/investimentos", values, cookie, token, htmx), http.StatusUnprocessableEntity)
		body := response.Body.String()
		if !strings.Contains(body, "Informe esquema e valor do identificador") || !strings.Contains(body, "Preservado &lt;ETF&gt;") {
			t.Fatalf("validation or submitted value missing: %s", body)
		}
		if strings.Contains(body, "<!doctype html>") == htmx {
			t.Fatalf("wrong response shape for HTMX=%v", htmx)
		}
	}
}

func TestInvestmentSQLiteTreasuryTypeAndCivilMaturityRoundTrip(t *testing.T) {
	h, categories := composedInvestmentHandler(t)
	category, err := (*categories).Create(t.Context(), "treasury", "Treasury")
	if err != nil {
		t.Fatal(err)
	}
	cookie, token := investmentSession(t, h)
	values := basicInvestmentForm("tesouro-ipca-2035", "TESOURO", category.ID)
	values.Set("name", "Tesouro IPCA+ 2035")
	values.Set("currency", "BRL")
	values.Set("location_country", "BR")
	values.Set("issuer_country", "BR")
	values.Set("identifier_scheme", "")
	values.Set("identifier_value", "")
	values.Set("treasury_type", "Tesouro IPCA+")
	values.Set("treasury_maturity", "2035-05-15")
	response := perform(t, h, investmentFormRequest(http.MethodPost, "/investimentos", values, cookie, token, true), http.StatusOK)
	if !strings.Contains(response.Body.String(), "tesouro-ipca-2035") {
		t.Fatal("Treasury create did not return updated list")
	}
	detail := request(http.MethodGet, "")
	detail.URL.Path = "/investimentos/1"
	body := perform(t, h, detail, http.StatusOK).Body.String()
	if !strings.Contains(body, "Tesouro IPCA&#43;") || !strings.Contains(body, "2035-05-15") {
		t.Fatalf("Treasury identity was not retained: %s", body)
	}
}

func TestInvestmentFormClassMethodCompatibilityAndSecurity(t *testing.T) {
	h, categories := composedInvestmentHandler(t)
	category, err := (*categories).Create(t.Context(), "secure", "Secure")
	if err != nil {
		t.Fatal(err)
	}
	cookie, token := investmentSession(t, h)
	form := basicInvestmentForm("foreign-etf", "ETF", category.ID)
	form.Set("name", "Foreign ETF")
	ok := perform(t, h, investmentFormRequest(http.MethodPost, "/investimentos", form, cookie, token, false), http.StatusSeeOther)
	if ok.Code != http.StatusSeeOther {
		t.Fatal("manual foreign ETF was not accepted")
	}
	bad := basicInvestmentForm("bad-quote", "REIT", category.ID)
	bad.Set("method", "COTACAO")
	bad.Set("exchange", "")
	bad.Set("symbol", "")
	rejected := perform(t, h, investmentFormRequest(http.MethodPost, "/investimentos", bad, cookie, token, true), http.StatusUnprocessableEntity)
	if !strings.Contains(rejected.Body.String(), "Confira os dados do instrumento") {
		t.Fatal("incompatible quote method was accepted")
	}
	noToken := investmentFormRequest(http.MethodPost, "/investimentos", form, cookie, "wrong", false)
	perform(t, h, noToken, http.StatusForbidden)
	badHost := investmentFormRequest(http.MethodPost, "/investimentos", form, cookie, token, false)
	badHost.Host = "localhost:3333"
	perform(t, h, badHost, http.StatusForbidden)
	badOrigin := investmentFormRequest(http.MethodPost, "/investimentos", form, cookie, token, false)
	badOrigin.Header.Set("Origin", "http://evil.test")
	perform(t, h, badOrigin, http.StatusForbidden)
	large := request(http.MethodPost, strings.Repeat("x", int(BodyLimit+1)))
	large.URL.Path = "/investimentos"
	large.AddCookie(cookie)
	large.Header.Set("Origin", "http://"+testAuthority)
	large.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	large.Header.Set("X-CSRF-Token", token)
	perform(t, h, large, http.StatusRequestEntityTooLarge)
	wrongMethod := request(http.MethodGet, "")
	wrongMethod.URL.Path = "/investimentos/1/categoria"
	perform(t, h, wrongMethod, http.StatusMethodNotAllowed)
}

func TestRejectedInvestmentSelectorsRemainVisible(t *testing.T) {
	h, _ := composedInvestmentHandler(t)
	cookie, token := investmentSession(t, h)
	for _, fragment := range []bool{false, true} {
		values := basicInvestmentForm("selector-retry", "CDB", 999999)
		values.Set("currency", "XYZ")
		values.Set("indexer", "UNKNOWN")
		response := perform(t, h, investmentFormRequest(http.MethodPost, "/investimentos", values, cookie, token, fragment), http.StatusUnprocessableEntity)
		for _, expected := range []string{`value="XYZ" selected>Valor enviado: XYZ (rejeitado)`, `value="999999" selected>Valor enviado: 999999 (rejeitado)`, `value="UNKNOWN" selected>Valor enviado: UNKNOWN (rejeitado)`} {
			if !strings.Contains(response.Body.String(), expected) {
				t.Errorf("fragment=%v missing %s", fragment, expected)
			}
		}
	}
}
