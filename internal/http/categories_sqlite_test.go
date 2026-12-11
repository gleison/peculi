package localhttp

import (
	"fmt"
	"net/http"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/gleison/peculi/internal/app"
	"github.com/gleison/peculi/internal/config"
	"github.com/gleison/peculi/internal/domain"
	"github.com/gleison/peculi/internal/storage"
)

func openCategoryTestStore(t *testing.T) (*storage.Store, config.Config, string) {
	t.Helper()
	tempDir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	filename := filepath.Join(tempDir, "categories.db")
	cfg, err := config.Load(func(key string) (string, bool) {
		values := map[string]string{"PECULI_HOST": "127.0.0.1", "PECULI_PORT": "3333", "PECULI_DB_PATH": filename}
		value, ok := values[key]
		return value, ok
	})
	if err != nil {
		t.Fatal(err)
	}
	store, err := storage.Open(t.Context(), cfg.DatabasePath())
	if err != nil {
		t.Fatalf("open test store: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	return store, cfg, filename
}

func composedCategoryHandler(t *testing.T, store *storage.Store, cfg config.Config) http.Handler {
	t.Helper()
	handler, err := NewHandler(cfg, nil, app.NewCategoryService(store.Categories()), nil)
	if err != nil {
		t.Fatal(err)
	}
	return handler
}

func securedCategoryRequest(method, body string, cookie *http.Cookie, token string, htmx bool) *http.Request {
	r := request(method, body)
	r.URL.Path = "/categorias"
	r.AddCookie(cookie)
	r.Header.Set("Origin", "http://"+testAuthority)
	if token != "" {
		r.Header.Set("X-CSRF-Token", token)
	}
	if htmx {
		r.Header.Set("HX-Request", "true")
	}
	if method == http.MethodPost {
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	return r
}

func categorySecuritySession(t *testing.T, handler http.Handler) (*http.Cookie, string) {
	t.Helper()
	response := perform(t, handler, requestCategoryGet(), http.StatusOK)
	if response.Header().Get("Content-Type") != "text/html; charset=utf-8" {
		t.Fatalf("GET content type = %q", response.Header().Get("Content-Type"))
	}
	cookies := response.Result().Cookies()
	if len(cookies) != 1 {
		t.Fatalf("GET cookie count = %d", len(cookies))
	}
	matches := regexp.MustCompile(`<meta name="csrf-token" content="([^"]+)">`).FindStringSubmatch(response.Body.String())
	if len(matches) != 2 {
		t.Fatal("GET page missing CSRF token")
	}
	return cookies[0], matches[1]
}

func requestCategoryGet() *http.Request {
	r := request(http.MethodGet, "")
	r.URL.Path = "/categorias"
	return r
}

func TestCategoryNavigationHXRequestPreservesSharedShellAndTarget(t *testing.T) {
	store, cfg, _ := openCategoryTestStore(t)
	handler := composedCategoryHandler(t, store, cfg)
	get := requestCategoryGet()
	get.Header.Set("HX-Request", "true")
	get.Header.Set("HX-Target", "#page-content")
	get.Header.Set("HX-Swap", "outerHTML")
	response := perform(t, handler, get, http.StatusOK)
	body := response.Body.String()
	if !strings.Contains(body, `<div id="page-content"`) || !strings.Contains(body, `<nav class="navigation"`) || !strings.Contains(body, `hx-target="#page-content"`) || !strings.Contains(body, `hx-get="/categorias"`) {
		t.Fatalf("category navigation response lost shared shell/navigation: %q", body)
	}
	if strings.Contains(strings.ToLower(body), "<!doctype html") || strings.Count(body, `id="page-content"`) != 1 {
		t.Fatalf("navigation response was not the shared page-content fragment: %q", body)
	}
	for _, destination := range []string{"/", "/investimentos", "/categorias", "/importar", "/dados", "/componentes"} {
		if !strings.Contains(body, `href="`+destination+`"`) {
			t.Errorf("category navigation missing destination %s", destination)
		}
	}
	if strings.Count(body, `<nav class="navigation"`) != 1 || !strings.Contains(body, `href="/categorias" hx-get="/categorias"`) || !strings.Contains(body, `aria-current="page"`) {
		t.Fatal("category page does not expose the shared six-destination navigation state")
	}
	restore := requestCategoryGet()
	restore.Header.Set("HX-Request", "true")
	restore.Header.Set("HX-Target", "#page-content")
	restore.Header.Set("HX-Swap", "outerHTML")
	restore.Header.Set("HX-History-Restore-Request", "true")
	restored := perform(t, handler, restore, http.StatusOK)
	if !strings.Contains(restored.Body.String(), `<div id="page-content"`) || !strings.Contains(restored.Body.String(), `<nav class="navigation"`) || !strings.Contains(restored.Body.String(), `hx-target="#page-content"`) || !strings.Contains(strings.ToLower(restored.Body.String()), "<!doctype html") {
		t.Fatalf("history restore GET did not return full navigation document: %q", restored.Body.String())
	}

	cookie, token := categorySecuritySession(t, handler)
	post := url.Values{"action": {"create"}, "code": {"travel"}, "name": {"Travel"}, "csrf_token": {token}}
	refresh := securedCategoryRequest(http.MethodPost, post.Encode(), cookie, token, true)
	refresh.Header.Set("HX-Target", "#categorias-conteudo")
	response = perform(t, handler, refresh, http.StatusOK)
	if !strings.Contains(response.Body.String(), `<section id="categorias-conteudo"`) || strings.Contains(response.Body.String(), `<div id="page-content"`) {
		t.Fatalf("category form POST did not return its in-page target fragment: %q", response.Body.String())
	}
}

func TestSecuredSQLiteCategoryFlowsPersistAfterReopen(t *testing.T) {
	store, cfg, _ := openCategoryTestStore(t)
	handler := composedCategoryHandler(t, store, cfg)
	cookie, token := categorySecuritySession(t, handler)

	create := url.Values{"action": {"create"}, "code": {"retirement"}, "name": {"Retirement"}, "csrf_token": {token}}
	response := perform(t, handler, securedCategoryRequest(http.MethodPost, create.Encode(), cookie, token, false), http.StatusSeeOther)
	if response.Header().Get("Location") != "/categorias?notice=saved" || response.Header().Get("Content-Type") != "" || response.Body.Len() != 0 {
		t.Fatalf("native create response: location=%q content-type=%q body=%q", response.Header().Get("Location"), response.Header().Get("Content-Type"), response.Body.String())
	}
	created, err := store.Categories().List(t.Context())
	if err != nil || len(created) != 1 || created[0].Code != "retirement" || created[0].Name != "Retirement" {
		t.Fatalf("created rows = %#v, %v", created, err)
	}
	id := created[0].ID

	goal := url.Values{"action": {"goal"}, "id": {fmt.Sprint(id)}, "goal_total": {"100000000000000.01"}, "goal_currency": {"USD"}, "goal_target_date": {"2032-02-29"}, "csrf_token": {token}}
	response = perform(t, handler, securedCategoryRequest(http.MethodPost, goal.Encode(), cookie, token, true), http.StatusOK)
	if response.Header().Get("Content-Type") != "text/html; charset=utf-8" || !strings.Contains(response.Body.String(), `id="categorias-conteudo"`) || !strings.Contains(response.Body.String(), "Alterações salvas.") {
		t.Fatal("HTMX goal set response did not refresh category fragment")
	}
	reopenedForGoal, err := storage.Open(t.Context(), cfg.DatabasePath())
	if err != nil {
		t.Fatalf("reopen after goal set: %v", err)
	}
	persistedGoal, err := reopenedForGoal.Categories().Get(t.Context(), id)
	if err != nil || persistedGoal.Goal == nil || persistedGoal.Goal.Total != domain.Money("100000000000000.01") || persistedGoal.Goal.Currency != domain.USD || persistedGoal.Goal.TargetDate == nil || string(*persistedGoal.Goal.TargetDate) != "2032-02-29" {
		t.Fatalf("goal after reopen = %#v, %v", persistedGoal, err)
	}
	if err := reopenedForGoal.Close(); err != nil {
		t.Fatal(err)
	}

	rename := url.Values{"action": {"rename"}, "id": {fmt.Sprint(id)}, "name": {"Long-term"}, "csrf_token": {token}}
	response = perform(t, handler, securedCategoryRequest(http.MethodPost, rename.Encode(), cookie, token, true), http.StatusOK)
	if response.Header().Get("Content-Type") != "text/html; charset=utf-8" || !strings.Contains(response.Body.String(), "Long-term") {
		t.Fatal("HTMX rename response missing updated category")
	}

	archived := url.Values{"action": {"archive"}, "id": {fmt.Sprint(id)}, "csrf_token": {token}}
	response = perform(t, handler, securedCategoryRequest(http.MethodPost, archived.Encode(), cookie, token, true), http.StatusOK)
	if response.Header().Get("Content-Type") != "text/html; charset=utf-8" || !strings.Contains(response.Body.String(), "Long-term") {
		t.Fatal("archive response omitted retained category")
	}
	removed := url.Values{"action": {"goal"}, "id": {fmt.Sprint(id)}, "goal_total": {""}, "goal_currency": {""}, "goal_target_date": {""}, "csrf_token": {token}}
	perform(t, handler, securedCategoryRequest(http.MethodPost, removed.Encode(), cookie, token, true), http.StatusOK)
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := storage.Open(t.Context(), cfg.DatabasePath())
	if err != nil {
		t.Fatalf("reopen test store: %v", err)
	}
	defer reopened.Close()
	final, err := reopened.Categories().Get(t.Context(), id)
	if err != nil || !final.Archived || final.Name != "Long-term" || final.Goal != nil {
		t.Fatalf("reopened category = %#v, %v", final, err)
	}
}

func TestSecuredSQLiteCategoryFormsRejectMalformedInputsWithoutEffects(t *testing.T) {
	store, cfg, _ := openCategoryTestStore(t)
	handler := composedCategoryHandler(t, store, cfg)
	cookie, token := categorySecuritySession(t, handler)
	created, err := store.Categories().Create(t.Context(), domain.Category{Code: "stay", Name: "Stay"})
	if err != nil {
		t.Fatal(err)
	}
	before, err := store.Categories().List(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	invalidForms := []struct {
		body                  string
		status                int
		contentType, bodyText string
	}{
		{"action=create&code=x&code=y&name=z&csrf_token=" + url.QueryEscape(token), http.StatusBadRequest, "text/plain; charset=utf-8", "invalid form"},
		{"action=create&code=x&name=y&unexpected=z&csrf_token=" + url.QueryEscape(token), http.StatusBadRequest, "text/plain; charset=utf-8", "invalid form"},
		{"action=goal&id=" + fmt.Sprint(created.ID) + "&goal_total=10&csrf_token=" + url.QueryEscape(token), http.StatusUnprocessableEntity, "text/html; charset=utf-8", "Escolha BRL ou USD."},
		{"action=archive&id=" + fmt.Sprint(created.ID) + "&name=unexpected&csrf_token=" + url.QueryEscape(token), http.StatusBadRequest, "text/plain; charset=utf-8", "invalid form"},
		{"action=archive&id=" + fmt.Sprint(created.ID) + "&id=" + fmt.Sprint(created.ID) + "&csrf_token=" + url.QueryEscape(token), http.StatusBadRequest, "text/plain; charset=utf-8", "invalid form"},
		{"action=rename&id=01&name=Bad&csrf_token=" + url.QueryEscape(token), http.StatusBadRequest, "text/plain; charset=utf-8", "invalid form"},
		{"action=unknown&id=1&csrf_token=" + url.QueryEscape(token), http.StatusBadRequest, "text/plain; charset=utf-8", "invalid form"},
	}
	for _, tc := range invalidForms {
		response := perform(t, handler, securedCategoryRequest(http.MethodPost, tc.body, cookie, token, false), tc.status)
		if response.Header().Get("Content-Type") != tc.contentType || !strings.Contains(response.Body.String(), tc.bodyText) {
			t.Fatalf("malformed form response: status=%d content-type=%q body=%q", response.Code, response.Header().Get("Content-Type"), response.Body.String())
		}
	}
	after, err := store.Categories().List(t.Context())
	if err != nil || len(after) != len(before) || after[0] != before[0] {
		t.Fatalf("malformed inputs changed rows: before=%#v after=%#v err=%v", before, after, err)
	}
}

func TestSecuredSQLiteCategoryFailureSemanticsAndSecurityNoEffects(t *testing.T) {
	store, cfg, _ := openCategoryTestStore(t)
	handler := composedCategoryHandler(t, store, cfg)
	cookie, token := categorySecuritySession(t, handler)
	created, err := store.Categories().Create(t.Context(), domain.Category{Code: "safe", Name: "Safe"})
	if err != nil {
		t.Fatal(err)
	}

	for _, htmx := range []bool{false, true} {
		body := url.Values{"action": {"rename"}, "id": {"99999"}, "name": {"missing"}, "csrf_token": {token}}.Encode()
		response := perform(t, handler, securedCategoryRequest(http.MethodPost, body, cookie, token, htmx), http.StatusNotFound)
		if response.Header().Get("Content-Type") != "text/html; charset=utf-8" || !strings.Contains(response.Body.String(), "Não foi possível concluir a solicitação.") {
			t.Fatalf("404 response: content type=%q body=%q", response.Header().Get("Content-Type"), response.Body.String())
		}
		if htmx && (!strings.Contains(response.Body.String(), `<section id="categorias-conteudo"`) || strings.Contains(strings.ToLower(response.Body.String()), "<!doctype html")) {
			t.Fatalf("HTMX 404 is not category fragment: %q", response.Body.String())
		}
		if !htmx && !strings.Contains(strings.ToLower(response.Body.String()), "<!doctype html") {
			t.Fatalf("native 404 is not full document: %q", response.Body.String())
		}
	}

	before, err := store.Categories().List(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	requests := []*http.Request{}
	hostile := securedCategoryRequest(http.MethodPost, "action=archive&id="+fmt.Sprint(created.ID), cookie, token, false)
	hostile.Host = "attacker.invalid"
	requests = append(requests, hostile)
	missing := securedCategoryRequest(http.MethodPost, "action=archive&id="+fmt.Sprint(created.ID), cookie, "", false)
	requests = append(requests, missing)
	invalid := securedCategoryRequest(http.MethodPost, "action=archive&id="+fmt.Sprint(created.ID), cookie, "invalid-token", false)
	requests = append(requests, invalid)
	oversized := securedCategoryRequest(http.MethodPost, strings.Repeat("x", int(BodyLimit)+1), cookie, token, false)
	requests = append(requests, oversized)
	for i, r := range requests {
		want := http.StatusForbidden
		if i == 3 {
			want = http.StatusRequestEntityTooLarge
		}
		response := perform(t, handler, r, want)
		if response.Header().Get("Content-Type") != "text/plain; charset=utf-8" {
			t.Fatalf("security rejection content type = %q", response.Header().Get("Content-Type"))
		}
		wantBody := "forbidden"
		if i == 3 {
			wantBody = "request body too large"
		}
		if !strings.Contains(response.Body.String(), wantBody) {
			t.Fatalf("security rejection body = %q, want %q", response.Body.String(), wantBody)
		}
	}
	after, err := store.Categories().List(t.Context())
	if err != nil || len(after) != len(before) || after[0] != before[0] {
		t.Fatalf("rejected requests changed data: before=%#v after=%#v err=%v", before, after, err)
	}

	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	for _, htmx := range []bool{false, true} {
		get := requestCategoryGet()
		if htmx {
			get.Header.Set("HX-Request", "true")
			get.Header.Set("HX-Target", "#page-content")
			get.Header.Set("HX-Swap", "outerHTML")
		}
		response := perform(t, handler, get, http.StatusInternalServerError)
		if response.Header().Get("Content-Type") != "text/html; charset=utf-8" || !strings.Contains(response.Body.String(), "Não foi possível concluir a solicitação.") {
			t.Fatalf("500 response: content type=%q body=%q", response.Header().Get("Content-Type"), response.Body.String())
		}
		if !strings.Contains(response.Body.String(), `<div id="page-content"`) || !strings.Contains(response.Body.String(), `<nav class="navigation"`) || !strings.Contains(response.Body.String(), `hx-target="#page-content"`) || !strings.Contains(strings.ToLower(response.Body.String()), "<!doctype html") {
			t.Fatalf("GET 500 did not preserve full navigation document (HX=%v): %q", htmx, response.Body.String())
		}
	}
}
