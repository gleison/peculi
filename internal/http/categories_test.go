package localhttp

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"net/http/httptest"

	"github.com/gleison/peculi/internal/app"
	"github.com/gleison/peculi/internal/domain"
)

type categoryServiceStub struct {
	categories []domain.Category
	nextID     int64
	listErr    error
}

func (s *categoryServiceStub) List(context.Context) ([]domain.Category, error) {
	return append([]domain.Category(nil), s.categories...), s.listErr
}
func (s *categoryServiceStub) Create(_ context.Context, code, name string) (domain.Category, error) {
	category := domain.Category{ID: s.nextID, Code: code, Name: name}
	if err := category.Validate(); err != nil {
		return domain.Category{}, app.ErrInvalid
	}
	for _, existing := range s.categories {
		if existing.Code == code {
			return domain.Category{}, app.ErrConflict
		}
	}
	s.nextID++
	s.categories = append(s.categories, category)
	return category, nil
}
func (s *categoryServiceStub) Rename(_ context.Context, id int64, name string) (domain.Category, error) {
	category, index, ok := s.find(id)
	if !ok {
		return domain.Category{}, app.ErrNotFound
	}
	category.Name = name
	if err := category.Validate(); err != nil {
		return domain.Category{}, app.ErrInvalid
	}
	s.categories[index] = category
	return category, nil
}
func (s *categoryServiceStub) Archive(_ context.Context, id int64) (domain.Category, error) {
	category, index, ok := s.find(id)
	if !ok {
		return domain.Category{}, app.ErrNotFound
	}
	category.Archived = true
	s.categories[index] = category
	return category, nil
}
func (s *categoryServiceStub) SetGoal(_ context.Context, id int64, goal *domain.Goal) (domain.Category, error) {
	category, index, ok := s.find(id)
	if !ok {
		return domain.Category{}, app.ErrNotFound
	}
	category.Goal = goal
	if err := category.Validate(); err != nil {
		return domain.Category{}, app.ErrInvalid
	}
	s.categories[index] = category
	return category, nil
}
func (s *categoryServiceStub) find(id int64) (domain.Category, int, bool) {
	for index, category := range s.categories {
		if category.ID == id {
			return category, index, true
		}
	}
	return domain.Category{}, 0, false
}

func categoryTestHandler(t *testing.T, service app.CategoryService) (http.Handler, *http.Cookie, string) {
	t.Helper()
	handler, err := NewHandler(testConfig(t, "127.0.0.1"), nil, service, nil)
	if err != nil {
		t.Fatal(err)
	}
	bootstrap := request(http.MethodGet, "")
	bootstrap.URL.Path = "/categorias"
	response := perform(t, handler, bootstrap, http.StatusOK)
	cookie := response.Result().Cookies()[0]
	match := regexp.MustCompile(`<meta name="csrf-token" content="([^"]+)">`).FindStringSubmatch(response.Body.String())
	if len(match) != 2 {
		t.Fatal("category page did not include CSRF token")
	}
	token := match[1]
	return handler, cookie, token
}

func categoryPost(t *testing.T, handler http.Handler, cookie *http.Cookie, token, body string, htmx bool, status int) *httptest.ResponseRecorder {
	t.Helper()
	request := request(http.MethodPost, body)
	request.URL.Path = "/categorias"
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	request.AddCookie(cookie)
	request.Header.Set("Origin", "http://"+testAuthority)
	if htmx {
		request.Header.Set("HX-Request", "true")
		request.Header.Set("X-CSRF-Token", token)
	}
	return perform(t, handler, request, status)
}

func TestCategoriesGetHTMXUsesSharedPageRegion(t *testing.T) {
	service := &categoryServiceStub{nextID: 2, categories: []domain.Category{{ID: 1, Code: "save", Name: "Poupança"}}}
	handler, cookie, _ := categoryTestHandler(t, service)
	hxRequest := request(http.MethodGet, "")
	hxRequest.URL.Path = "/categorias"
	hxRequest.Header.Set("HX-Request", "true")
	hxRequest.AddCookie(cookie)
	response := perform(t, handler, hxRequest, http.StatusOK)
	body := response.Body.String()
	if strings.Contains(body, "<!doctype html>") || strings.Count(body, `id="page-content"`) != 1 || strings.Count(body, `id="main-content"`) != 1 {
		t.Fatal("HTMX GET did not return exactly the shared page-content region")
	}
	for _, required := range []string{`href="/investimentos"`, `href="/importar"`, `href="/dados"`, `href="/componentes"`, `id="categorias-conteudo"`} {
		if !strings.Contains(body, required) {
			t.Fatalf("shared category region missing %s", required)
		}
	}
	if strings.Count(body, `id="categorias-conteudo"`) != 1 {
		t.Fatal("category content nested or duplicated")
	}
	native := request(http.MethodGet, "")
	native.URL.Path = "/categorias"
	native.AddCookie(cookie)
	nativeResponse := perform(t, handler, native, http.StatusOK)
	for _, required := range []string{`id="theme-toggle"`, `/assets/theme.js`, `name="htmx-config"`} {
		if !strings.Contains(nativeResponse.Body.String(), required) {
			t.Fatalf("native shared shell missing %s", required)
		}
	}
}

func TestCategoryCreateFormGeneratesStableSubmissionCode(t *testing.T) {
	service := &categoryServiceStub{nextID: 1}
	handler, cookie, token := categoryTestHandler(t, service)
	page := request(http.MethodGet, "")
	page.URL.Path = "/categorias"
	page.AddCookie(cookie)
	body := perform(t, handler, page, http.StatusOK).Body.String()
	match := regexp.MustCompile(`name="code" value="(category-[0-9a-f]{32})"`).FindStringSubmatch(body)
	if len(match) != 2 || strings.Contains(body, `hx-post="/categorias"`) {
		t.Fatalf("missing generated hidden code or category forms still replace the list: %s", body)
	}
	values := url.Values{"action": {"create"}, "code": {match[1]}, "name": {"Reserva"}, "csrf_token": {token}}
	categoryPost(t, handler, cookie, token, values.Encode(), false, http.StatusSeeOther)
	if len(service.categories) != 1 || service.categories[0].Code != match[1] {
		t.Fatal("generated submission code was not persisted")
	}
}

func TestCategoriesCreateGoalRemoveAndArchiveNativeAndHTMX(t *testing.T) {
	service := &categoryServiceStub{nextID: 1}
	handler, cookie, token := categoryTestHandler(t, service)
	create := url.Values{"action": {"create"}, "code": {"long-term"}, "name": {"Long term"}, "csrf_token": {token}}
	response := categoryPost(t, handler, cookie, token, create.Encode(), true, http.StatusOK)
	if !strings.Contains(response.Body.String(), `id="categorias-conteudo"`) || !strings.Contains(response.Body.String(), "Alterações salvas.") || !strings.Contains(strings.Join(response.Header().Values("Vary"), ","), "HX-Request") {
		t.Fatal("HTMX create response missing refreshed category content and notice")
	}
	if len(service.categories) != 1 || service.categories[0].Code != "long-term" {
		t.Fatalf("create not persisted: %#v", service.categories)
	}
	goal := url.Values{"action": {"goal"}, "id": {"1"}, "goal_total": {"100000000000000.01"}, "goal_currency": {"USD"}, "goal_target_date": {"2032-02-29"}, "csrf_token": {token}}
	categoryPost(t, handler, cookie, token, goal.Encode(), true, http.StatusOK)
	if service.categories[0].Goal == nil || service.categories[0].Goal.Total != "100000000000000.01" || service.categories[0].Goal.Currency != domain.USD || string(*service.categories[0].Goal.TargetDate) != "2032-02-29" {
		t.Fatalf("goal was not preserved exactly: %#v", service.categories[0].Goal)
	}
	clearGoal := url.Values{"action": {"goal"}, "id": {"1"}, "goal_total": {""}, "goal_currency": {""}, "goal_target_date": {""}, "csrf_token": {token}}
	categoryPost(t, handler, cookie, token, clearGoal.Encode(), true, http.StatusUnprocessableEntity)
	if service.categories[0].Goal == nil {
		t.Fatal("empty goal tuple removed the current goal")
	}
	remove := url.Values{"action": {"remove_goal"}, "id": {"1"}, "csrf_token": {token}}
	categoryPost(t, handler, cookie, token, remove.Encode(), true, http.StatusOK)
	if service.categories[0].Goal != nil {
		t.Fatal("explicit removal did not remove the current goal")
	}
	rename := url.Values{"action": {"rename"}, "id": {"1"}, "name": {"Renamed"}, "csrf_token": {token}}
	response = categoryPost(t, handler, cookie, token, rename.Encode(), false, http.StatusSeeOther)
	if response.Header().Get("Location") != "/categorias?notice=saved" || service.categories[0].Name != "Renamed" {
		t.Fatal("native rename did not redirect to the fixed notice")
	}
	archive := url.Values{"action": {"archive"}, "id": {"1"}, "csrf_token": {token}}
	categoryPost(t, handler, cookie, token, archive.Encode(), true, http.StatusOK)
	if !service.categories[0].Archived || service.categories[0].Name != "Renamed" {
		t.Fatal("archive did not retain category facts")
	}
}

func TestCategoriesValidationParsingAndSecureRouting(t *testing.T) {
	service := &categoryServiceStub{nextID: 2, categories: []domain.Category{{ID: 1, Code: "stable", Name: "Category"}}}
	handler, cookie, token := categoryTestHandler(t, service)
	invalid := url.Values{"action": {"create"}, "code": {"valid"}, "name": {" "}, "csrf_token": {token}}
	response := categoryPost(t, handler, cookie, token, invalid.Encode(), true, http.StatusUnprocessableEntity)
	if !strings.Contains(response.Body.String(), `id="categorias-conteudo"`) || !strings.Contains(response.Body.String(), `value="valid"`) || !strings.Contains(response.Body.String(), "Confira os dados informados.") {
		t.Fatal("HTMX validation response lost attempted form state or feedback")
	}
	service.categories[0].Goal = &domain.Goal{Total: "25.00", Currency: domain.USD}
	for _, currency := range []string{"BRL", "USD", ""} {
		invalidGoal := url.Values{"action": {"goal"}, "id": {"1"}, "goal_total": {"not-money"}, "goal_currency": {currency}, "goal_target_date": {"2031-02-29"}, "csrf_token": {token}}
		response = categoryPost(t, handler, cookie, token, invalidGoal.Encode(), false, http.StatusUnprocessableEntity)
		selected := `value="` + currency + `" selected`
		if !strings.Contains(response.Body.String(), `value="not-money"`) || !strings.Contains(response.Body.String(), selected) || !strings.Contains(response.Body.String(), "Informe um valor positivo válido.") || !strings.Contains(response.Body.String(), "Informe uma data válida.") {
			t.Fatalf("native validation response lost submitted goal currency %q or field feedback", currency)
		}
	}
	for _, body := range []string{
		"action=create&code=x&name=y&goal_total=1&csrf_token=" + url.QueryEscape(token),
		"action=create&code=x&code=y&name=z&csrf_token=" + url.QueryEscape(token),
		"action=archive&id=01&csrf_token=" + url.QueryEscape(token),
	} {
		request := request(http.MethodPost, body)
		request.URL.Path = "/categorias"
		request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		request.AddCookie(cookie)
		request.Header.Set("Origin", "http://"+testAuthority)
		request.Header.Set("X-CSRF-Token", token)
		perform(t, handler, request, http.StatusBadRequest)
	}
	unsupported := request(http.MethodPost, "not-a-form")
	unsupported.URL.Path = "/categorias"
	unsupported.Header.Set("Content-Type", "application/json")
	unsupported.AddCookie(cookie)
	unsupported.Header.Set("Origin", "http://"+testAuthority)
	unsupported.Header.Set("X-CSRF-Token", token)
	perform(t, handler, unsupported, http.StatusUnsupportedMediaType)
	withoutCSRF := request(http.MethodPost, "not-a-form")
	withoutCSRF.URL.Path = "/categorias"
	withoutCSRF.Header.Set("Content-Type", "application/json")
	withoutCSRF.AddCookie(cookie)
	withoutCSRF.Header.Set("Origin", "http://"+testAuthority)
	perform(t, handler, withoutCSRF, http.StatusForbidden)
	badOrigin := request(http.MethodPost, "action=archive&id=1&csrf_token="+url.QueryEscape(token))
	badOrigin.URL.Path = "/categorias"
	badOrigin.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	badOrigin.Header.Set("Origin", "http://attacker.invalid")
	badOrigin.Header.Set("X-CSRF-Token", token)
	badOrigin.AddCookie(cookie)
	perform(t, handler, badOrigin, http.StatusForbidden)
	if len(service.categories) != 1 || service.categories[0].Goal == nil || service.categories[0].Goal.Currency != domain.USD || service.categories[0].Archived {
		t.Fatal("invalid or rejected request changed category data")
	}
}

func TestCategoriesBodyLimitReturns413WithHeaderOrFormCSRF(t *testing.T) {
	service := &categoryServiceStub{nextID: 1}
	handler, cookie, token := categoryTestHandler(t, service)
	for _, headerCSRF := range []bool{false, true} {
		request := request(http.MethodPost, "action=create&code=large&name=Large&csrf_token="+url.QueryEscape(token)+"&padding="+strings.Repeat("x", int(BodyLimit)))
		request.URL.Path = "/categorias"
		request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		request.Header.Set("Origin", "http://"+testAuthority)
		request.AddCookie(cookie)
		if headerCSRF {
			request.Header.Set("X-CSRF-Token", token)
		}
		response := perform(t, handler, request, http.StatusRequestEntityTooLarge)
		if response.Body.String() != "request body too large\n" {
			t.Fatalf("header CSRF=%t returned unexpected body %q", headerCSRF, response.Body.String())
		}
	}
	if len(service.categories) != 0 {
		t.Fatal("oversized category form changed category data")
	}
}

func TestCategoriesSanitizeServiceErrorsAndEscaping(t *testing.T) {
	service := &categoryServiceStub{nextID: 1, categories: []domain.Category{{ID: 1, Code: "safe", Name: `<script>alert("x")</script>`}}}
	handler, cookie, _ := categoryTestHandler(t, service)
	service.listErr = errors.New("private storage detail")
	get := request(http.MethodGet, "")
	get.URL.Path = "/categorias"
	get.AddCookie(cookie)
	response := perform(t, handler, get, http.StatusInternalServerError)
	if strings.Contains(response.Body.String(), "private storage detail") || !strings.Contains(response.Body.String(), "Não foi possível concluir a solicitação.") {
		t.Fatal("service error leaked or generic message missing")
	}
	service.listErr = nil
	get = request(http.MethodGet, "")
	get.URL.Path = "/categorias"
	get.AddCookie(cookie)
	response = perform(t, handler, get, http.StatusOK)
	if strings.Contains(response.Body.String(), `<script>alert`) || !strings.Contains(response.Body.String(), "&lt;script&gt;") {
		t.Fatal("category name was not contextually escaped")
	}
}
