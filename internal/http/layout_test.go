package localhttp

import (
	"fmt"
	"html"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

var layoutSections = []struct{ path, title string }{
	{"/", "Painel"}, {"/investimentos", "Investimentos"}, {"/categorias", "Categorias"},
	{"/importar", "Importar"}, {"/dados", "Dados"}, {"/componentes", "Componentes"},
}

func layoutHandler(t *testing.T) (http.Handler, *http.Cookie, string) {
	t.Helper()
	h, err := NewHandler(testConfig(t, "127.0.0.1"), nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	r := request(http.MethodGet, "")
	r.URL.Path = "/componentes"
	w := perform(t, h, r, http.StatusOK)
	match := regexp.MustCompile(`<meta name="csrf-token" content="([^"]+)">`).FindStringSubmatch(w.Body.String())
	if len(match) != 2 || len(w.Result().Cookies()) != 1 {
		t.Fatal("missing browser CSRF bootstrap")
	}
	return h, w.Result().Cookies()[0], match[1]
}

func assertHTMLVariant(t *testing.T, w *httptest.ResponseRecorder, fragment bool) {
	t.Helper()
	if w.Header().Get("Content-Type") != "text/html; charset=utf-8" {
		t.Fatal("wrong HTML media type")
	}
	vary := strings.Join(w.Header().Values("Vary"), ",")
	for _, name := range []string{"HX-Request", "HX-History-Restore-Request"} {
		if !strings.Contains(vary, name) {
			t.Fatalf("missing Vary %s: %q", name, vary)
		}
	}
	body := w.Body.String()
	if strings.Contains(body, "<!doctype html>") == fragment {
		t.Fatal("wrong complete/fragment response")
	}
	if !strings.Contains(body, `id="page-content"`) || !strings.Contains(body, `id="main-content" tabindex="-1"`) {
		t.Fatal("missing navigation/main region")
	}
	if fragment && regexp.MustCompile(`(?i)<(?:html|head|body|script)\b`).MatchString(body) {
		t.Fatal("fragment included document shell or scripts")
	}
}

func assertName(t *testing.T, body, name string) {
	t.Helper()
	match := regexp.MustCompile(`<input id="nome"[^>]* value="([^"]*)"`).FindStringSubmatch(body)
	if len(match) != 2 || html.UnescapeString(match[1]) != name {
		t.Fatalf("name not preserved exactly: got %q, want %q", match, name)
	}
}

func TestLayoutCompleteFragmentsAndHistory(t *testing.T) {
	t.Setenv("BRAPI_TOKEN", "SYNTHETIC_PROVIDER_SENTINEL")
	t.Setenv("ALPHAVANTAGE_API_KEY", "SYNTHETIC_PROVIDER_SENTINEL")
	h, cookie, _ := layoutHandler(t)
	for _, section := range layoutSections {
		for _, variant := range []struct {
			name, hx, restore string
			fragment          bool
		}{
			{"normal", "", "", false}, {"htmx", "true", "", true},
			{"history with HX", "true", "true", false}, {"history without HX", "", "true", false},
			{"not true", "false", "", false},
		} {
			t.Run(section.title+"/"+variant.name, func(t *testing.T) {
				r := request(http.MethodGet, "")
				r.URL.Path = section.path
				r.AddCookie(cookie)
				r.Header.Set("HX-Request", variant.hx)
				r.Header.Set("HX-History-Restore-Request", variant.restore)
				w := perform(t, h, r, http.StatusOK)
				assertHTMLVariant(t, w, variant.fragment)
				body := w.Body.String()
				if !strings.Contains(body, "<title>"+section.title+" · Peculi</title>") || strings.Count(body, `aria-current="page"`) != 1 || !strings.Contains(body, `aria-current="page">`+section.title+`</a>`) {
					t.Fatal("wrong section title/current navigation")
				}
				for _, item := range layoutSections {
					if !strings.Contains(body, `href="`+item.path+`" hx-get="`+item.path+`"`) {
						t.Fatalf("missing native/enhanced navigation to %s", item.path)
					}
				}
				if section.path != "/" && section.path != "/componentes" && !strings.Contains(body, "Ainda não disponível") {
					t.Fatal("deferred screen not explicitly unavailable")
				}
				if len(w.Result().Cookies()) != 0 {
					t.Fatal("safe navigation replaced existing browser cookie")
				}
			})
		}
	}
}

func TestLayoutHeadMethodsAndUnknownPaths(t *testing.T) {
	h, cookie, token := layoutHandler(t)
	for _, section := range layoutSections {
		for _, hx := range []string{"", "true"} {
			r := request(http.MethodHead, "")
			r.URL.Path = section.path
			r.Header.Set("HX-Request", hx)
			w := perform(t, h, r, http.StatusOK)
			if w.Body.Len() != 0 || w.Header().Get("Content-Type") != "text/html; charset=utf-8" {
				t.Fatal("HEAD must return HTML headers without a body")
			}
		}
		for _, method := range []string{"OPTIONS", "PUT", "PATCH", "DELETE", "POST"} {
			if section.path == "/componentes" && method == "POST" {
				continue
			}
			r := authenticated(method, "", cookie, token)
			r.URL.Path = section.path
			w := perform(t, h, r, http.StatusMethodNotAllowed)
			allow := "GET, HEAD"
			if section.path == "/componentes" {
				allow += ", POST"
			}
			if w.Header().Get("Allow") != allow {
				t.Fatal("wrong Allow for", section.path)
			}
		}
	}
	for _, path := range []string{"/unknown", "/componentes/", "/dados/extra", "/assets", "/static/app.js"} {
		for _, method := range []string{"GET", "HEAD", "POST"} {
			r := authenticated(method, "", cookie, token)
			r.URL.Path = path
			w := perform(t, h, r, http.StatusNotFound)
			if method == "HEAD" && w.Body.Len() != 0 {
				t.Fatal("unknown HEAD returned a body")
			}
		}
	}
}

func componentRequest(cookie *http.Cookie, token, body string, enhanced, headerToken bool) *http.Request {
	r := authenticated(http.MethodPost, body, cookie, token)
	r.URL.Path = "/componentes"
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded; charset=UTF-8")
	if enhanced {
		r.Header.Set("HX-Request", "true")
	}
	if !headerToken {
		r.Header.Del("X-CSRF-Token")
	}
	return r
}

func TestComponentValidationEscapingAndNativeRedirect(t *testing.T) {
	h, cookie, token := layoutHandler(t)
	for _, headerToken := range []bool{false, true} {
		for _, enhanced := range []bool{false, true} {
			for _, tc := range []struct {
				name  string
				valid bool
			}{
				{"", false}, {" \u00a0\u1680\u2000\u2003\u200a\u202f\u205f\u3000", false}, {"😀" + strings.Repeat("a", 79), true},
				{strings.Repeat("😀", 80), true}, {strings.Repeat("😀", 81), false},
				{"  Nome de exemplo  ", true}, {"\"/><script>window.injected=true</script>&'😀", true},
				{strings.Repeat("e\u0301", 40), true}, {strings.Repeat("e\u0301", 41), false},
				{" \"/><script>window.injected=true</script>&'😀" + strings.Repeat(" ", 81), false},
			} {
				t.Run(fmt.Sprintf("header=%t/enhanced=%t/%q", headerToken, enhanced, tc.name), func(t *testing.T) {
					body := url.Values{"nome": {tc.name}, "csrf_token": {token}}.Encode()
					r := componentRequest(cookie, token, body, enhanced, headerToken)
					status := http.StatusUnprocessableEntity
					if tc.valid {
						status = http.StatusOK
						if !enhanced {
							status = http.StatusSeeOther
						}
					}
					w := perform(t, h, r, status)
					if len(w.Result().Cookies()) != 0 {
						t.Fatal("POST unexpectedly replaced CSRF cookie")
					}
					if status == http.StatusSeeOther {
						if w.Header().Get("Location") != "/componentes?sucesso=1" {
							t.Fatal("native POST must redirect without submitted data")
						}
						return
					}
					assertHTMLVariant(t, w, enhanced)
					content := w.Body.String()
					assertName(t, content, tc.name)
					if strings.Contains(content, "<script>window.injected") || !strings.Contains(content, `name="csrf_token" value="`+token+`"`) {
						t.Fatal("unsafe reflection or lost CSRF")
					}
					if tc.valid {
						if !strings.Contains(content, `id="preview-status"`) || strings.Contains(content, `id="error-summary"`) {
							t.Fatal("missing preview confirmation or stale error")
						}
					} else {
						for _, expected := range []string{`id="error-summary"`, `role="alert" tabindex="-1"`, `href="#nome"`, `label for="nome"`, `aria-invalid="true"`, `aria-describedby="nome-help nome-error"`, `id="nome-error"`} {
							if !strings.Contains(content, expected) {
								t.Fatal("missing accessible validation marker", expected)
							}
						}
					}
				})
			}
		}
	}
	for _, query := range []string{"", "sucesso=1", "sucesso=0", "nome=should-not-appear&sucesso=1"} {
		r := request(http.MethodGet, "")
		r.URL.Path = "/componentes"
		r.URL.RawQuery = query
		w := perform(t, h, r, http.StatusOK)
		assertName(t, w.Body.String(), "")
		if strings.Contains(w.Body.String(), `id="preview-status"`) != strings.Contains(query, "sucesso=1") || strings.Contains(w.Body.String(), "should-not-appear") {
			t.Fatal("GET may only show fixed transient success, not submitted data")
		}
	}
}

func TestComponentControlsReturnSanitizedBadRequest(t *testing.T) {
	h, cookie, token := layoutHandler(t)
	controlCount := 0
	for control := rune(0); control <= '\u009f'; control++ {
		if control > '\u001f' && control < '\u007f' {
			continue
		}
		controlCount++
		for _, headerToken := range []bool{false, true} {
			for _, enhanced := range []bool{false, true} {
				for _, sample := range []struct{ label, name string }{
					{"only control", string(control)},
					{"embedded", "CONTROL_INPUT_SENTINEL" + string(control) + "end"},
					{"overlength", "CONTROL_INPUT_SENTINEL" + strings.Repeat("a", 81) + string(control)},
				} {
					t.Run(fmt.Sprintf("U+%04X/header=%t/enhanced=%t/%s", control, headerToken, enhanced, sample.label), func(t *testing.T) {
						body := url.Values{"nome": {sample.name}, "csrf_token": {token}}.Encode()
						r := componentRequest(cookie, token, body, enhanced, headerToken)
						w := perform(t, h, r, http.StatusBadRequest)
						if w.Body.String() != "invalid form\n" || strings.Contains(w.Body.String(), "CONTROL_INPUT_SENTINEL") {
							t.Fatal("unsupported control reflected input or reached semantic validation")
						}
						if len(w.Result().Cookies()) != 0 {
							t.Fatal("malformed POST unexpectedly replaced CSRF cookie")
						}
					})
				}
			}
		}
	}
	if controlCount != 65 {
		t.Fatalf("tested %d C0/C1 code points, want 65", controlCount)
	}
	t.Logf("all %d C0/C1 points rejected: full/fragment x form/header CSRF x control-only/embedded/overlength", controlCount)
}

func TestComponentMalformedUTF8FullAndFragment(t *testing.T) {
	h, cookie, token := layoutHandler(t)
	for _, name := range []string{"MALFORMED_INPUT_SENTINEL\xff", "MALFORMED_INPUT_SENTINEL\xc0\xaf", "MALFORMED_INPUT_SENTINEL\xed\xa0\x80"} {
		for _, headerToken := range []bool{false, true} {
			for _, enhanced := range []bool{false, true} {
				t.Run(fmt.Sprintf("%q/header=%t/enhanced=%t", name, headerToken, enhanced), func(t *testing.T) {
					body := url.Values{"nome": {name}, "csrf_token": {token}}.Encode()
					w := perform(t, h, componentRequest(cookie, token, body, enhanced, headerToken), http.StatusBadRequest)
					if w.Body.String() != "invalid form\n" {
						t.Fatal("malformed UTF-8 reflected input")
					}
				})
			}
		}
	}
}

func TestComponentAndAssetsStrictHostAndOrigin(t *testing.T) {
	h, cookie, token := layoutHandler(t)
	for _, path := range []string{"/componentes", "/assets/app.css", "/assets/app.js", "/assets/theme.js", "/assets/htmx-2.0.11.min.js", "/assets/nunito-latin.woff2", "/assets/missing.js"} {
		for _, headerToken := range []bool{false, true} {
			for _, enhanced := range []bool{false, true} {
				for _, change := range []struct {
					label string
					apply func(*http.Request)
				}{
					{"hostile Host", func(r *http.Request) { r.Host = "evil.test:3333" }},
					{"alias Host", func(r *http.Request) { r.Host = "localhost:3333" }},
					{"hostile Origin", func(r *http.Request) { r.Header.Set("Origin", "http://evil.test") }},
					{"null Origin", func(r *http.Request) { r.Header.Set("Origin", "null") }},
					{"empty Origin", func(r *http.Request) { r.Header.Set("Origin", "") }},
					{"Origin trailing slash", func(r *http.Request) { r.Header.Set("Origin", "http://"+testAuthority+"/") }},
					{"Origin wrong scheme", func(r *http.Request) { r.Header.Set("Origin", "https://"+testAuthority) }},
					{"duplicate Origin", func(r *http.Request) { r.Header.Add("Origin", "http://"+testAuthority) }},
				} {
					t.Run(fmt.Sprintf("%s/header=%t/enhanced=%t/%s", path, headerToken, enhanced, change.label), func(t *testing.T) {
						body := url.Values{"nome": {"SECURITY_INPUT_SENTINEL"}, "csrf_token": {token}}.Encode()
						r := componentRequest(cookie, token, body, enhanced, headerToken)
						r.URL.Path = path
						change.apply(r)
						w := perform(t, h, r, http.StatusForbidden)
						if w.Body.String() != "forbidden\n" || len(w.Result().Cookies()) != 0 {
							t.Fatal("security rejection reflected input or issued cookie")
						}
					})
				}
			}
		}
	}
}

func TestComponentBodyOnlyParsingAndSanitizedErrors(t *testing.T) {
	h, cookie, token := layoutHandler(t)
	for _, headerToken := range []bool{false, true} {
		for _, tc := range []struct {
			name, body, query string
			status            int
		}{
			{"missing", "", "nome=query-only", 422},
			{"body precedence", "nome=body", "nome=query", 200},
			{"blank body", "nome=+++", "nome=query", 422},
			{"duplicate", "nome=first&nome=second", "", 400},
			{"encoded duplicate", "nome=first&n%6fme=second", "", 400},
			{"malformed escape", "nome=%zzSYNTHETIC_PROVIDER_SENTINEL", "", 400},
			{"semicolon", "nome=first;second", "", 400},
			{"invalid UTF8", "nome=%ff", "", 400},
			{"malformed query", "nome=body", "x=%zz", 400},
		} {
			t.Run(fmt.Sprintf("header=%t/%s", headerToken, tc.name), func(t *testing.T) {
				r := componentRequest(cookie, token, "csrf_token="+token+"&"+tc.body, true, headerToken)
				r.URL.RawQuery = tc.query
				w := perform(t, h, r, tc.status)
				if tc.status == 200 {
					assertName(t, w.Body.String(), "body")
				}
				if tc.status == 400 && w.Body.String() != "invalid form\n" {
					t.Fatal("form parser leaked details")
				}
			})
		}
		for _, contentType := range []string{"", "application/json", "text/plain", "multipart/form-data; boundary=example", "application/x-www-form-urlencoded; broken"} {
			r := componentRequest(cookie, token, "nome=example&csrf_token="+token, true, headerToken)
			r.Header.Set("Content-Type", contentType)
			status := http.StatusForbidden
			if headerToken {
				status = http.StatusUnsupportedMediaType
			}
			perform(t, h, r, status)
		}
		r := componentRequest(cookie, token, "", true, headerToken)
		r.Body = io.NopCloser(io.MultiReader(strings.NewReader("csrf_token="+token+"&nome=example"), failReader{}))
		r.ContentLength = -1
		perform(t, h, r, http.StatusBadRequest)
	}
}

func TestComponentBodyLimitWithHeaderOrFormCSRF(t *testing.T) {
	h, cookie, token := layoutHandler(t)
	for _, headerToken := range []bool{false, true} {
		for _, knownLength := range []bool{false, true} {
			for _, size := range []int64{BodyLimit, BodyLimit + 1} {
				t.Run(fmt.Sprintf("header=%t/known=%t/size=%d", headerToken, knownLength, size), func(t *testing.T) {
					prefix := "csrf_token=" + token + "&nome=example&padding="
					body := prefix + strings.Repeat("a", int(size)-len(prefix))
					r := componentRequest(cookie, token, body, true, headerToken)
					if !knownLength {
						r.ContentLength = -1
					}
					status := http.StatusOK
					if size > BodyLimit {
						status = http.StatusRequestEntityTooLarge
					}
					w := perform(t, h, r, status)
					if status == http.StatusOK {
						assertName(t, w.Body.String(), "example")
					} else if w.Body.String() != "request body too large\n" {
						t.Fatal("unsanitized body-limit error")
					}
				})
			}
		}
	}
}

func TestLayoutAssetsInsideSecurityStack(t *testing.T) {
	h, cookie, token := layoutHandler(t)
	for path, contentType := range map[string]string{
		"app.css": "text/css; charset=utf-8", "theme.js": "text/javascript; charset=utf-8",
		"app.js": "text/javascript; charset=utf-8", "htmx-2.0.11.min.js": "text/javascript; charset=utf-8",
		"nunito-latin.woff2": "font/woff2", "ASSETS.md": "text/plain; charset=utf-8",
		"licenses/htmx-LICENSE.txt": "text/plain; charset=utf-8", "licenses/Nunito-OFL.txt": "text/plain; charset=utf-8",
		"licenses/identidade-visual-LICENSE.txt": "text/plain; charset=utf-8",
	} {
		for _, method := range []string{"GET", "HEAD", "POST", "OPTIONS"} {
			r := authenticated(method, "", cookie, token)
			r.URL.Path = "/assets/" + path
			status := http.StatusOK
			if method == "POST" || method == "OPTIONS" {
				status = http.StatusMethodNotAllowed
			}
			w := perform(t, h, r, status)
			if status == http.StatusOK && w.Header().Get("Content-Type") != contentType {
				t.Fatal("wrong static media type", path)
			}
			if method == "GET" && w.Body.Len() == 0 || method == "HEAD" && w.Body.Len() != 0 {
				t.Fatal("wrong static body for", method, path)
			}
			if status == http.StatusMethodNotAllowed && w.Header().Get("Allow") != "GET, HEAD" {
				t.Fatal("wrong asset Allow")
			}
		}
	}
	for _, path := range []string{"/assets/", "/assets/index.html", "/assets/components.html", "/assets/licenses/", "/assets/../static/index.html", "/assets/missing.js"} {
		r := request("GET", "")
		r.URL.Path = path
		perform(t, h, r, http.StatusNotFound)
	}
	for _, path := range []string{"/componentes", "/dados", "/assets/app.js", "/assets/nunito-latin.woff2", "/assets/missing.js"} {
		t.Run(path, func(t *testing.T) {
			for _, method := range []string{"GET", "HEAD", "POST"} {
				r := authenticated(method, "nome=example", cookie, token)
				r.URL.Path = path
				r.Host = "evil.test:3333"
				perform(t, h, r, http.StatusForbidden)
			}
			for _, change := range []func(*http.Request){
				func(r *http.Request) { r.Header.Set("Origin", "http://evil.test") },
				func(r *http.Request) { r.Header.Set("Origin", "null") },
				func(r *http.Request) { r.Header.Add("Origin", "http://"+testAuthority) },
				func(r *http.Request) { r.Header.Del("Cookie") },
				func(r *http.Request) { r.Header.Del("X-CSRF-Token") },
				func(r *http.Request) { r.Header.Set("X-CSRF-Token", "bad") },
				func(r *http.Request) { r.Header.Add("X-CSRF-Token", token) },
			} {
				r := authenticated("POST", "nome=example", cookie, token)
				r.URL.Path = path
				r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
				change(r)
				perform(t, h, r, http.StatusForbidden)
			}
		})
	}
}

func TestComponentChunkedPOSTOverNetwork(t *testing.T) {
	h, cookie, token := layoutHandler(t)
	server := httptest.NewServer(h)
	defer server.Close()
	for _, headerToken := range []bool{false, true} {
		for _, size := range []int64{BodyLimit, BodyLimit + 1} {
			prefix := "csrf_token=" + token + "&nome=example&padding="
			// Hide the reader's size so net/http actually sends chunked framing.
			body := struct{ io.Reader }{strings.NewReader(prefix + strings.Repeat("a", int(size)-len(prefix)))}
			r, err := http.NewRequest("POST", server.URL+"/componentes", body)
			if err != nil {
				t.Fatal(err)
			}
			r.Host = testAuthority
			r.AddCookie(cookie)
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			r.Header.Set("Origin", "http://"+testAuthority)
			r.Header.Set("HX-Request", "true")
			if headerToken {
				r.Header.Set("X-CSRF-Token", token)
			}
			response, err := server.Client().Do(r)
			if err != nil {
				t.Fatal(err)
			}
			content, err := io.ReadAll(response.Body)
			response.Body.Close()
			if err != nil {
				t.Fatal(err)
			}
			status := http.StatusOK
			if size > BodyLimit {
				status = http.StatusRequestEntityTooLarge
			}
			if response.StatusCode != status || response.Header.Get("Content-Security-Policy") != ContentSecurityPolicy || r.ContentLength != 0 {
				t.Fatalf("chunked header=%t size=%s got %d, content length %d", headerToken, strconv.FormatInt(size, 10), response.StatusCode, r.ContentLength)
			}
			if status == http.StatusOK {
				assertName(t, string(content), "example")
			}
			t.Logf("chunked POST header-CSRF=%t size=%d status=%d", headerToken, size, response.StatusCode)
		}
	}
}
