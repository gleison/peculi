package web

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"html/template"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
)

func TestEmbeddedPageEscapesAndHasOnlyLocalAssets(t *testing.T) {
	page, err := NewPage()
	if err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	if err := page.Render(&output, `"><script>alert('x')</script>`); err != nil {
		t.Fatal(err)
	}
	html := output.String()
	if !strings.Contains(html, `name="csrf-token"`) || !strings.Contains(html, "&lt;script&gt;") || strings.Contains(html, "<script>") {
		t.Fatal("missing token or unsafe escaping")
	}
	for _, forbidden := range []string{"https://", "http://", "style=", "<style", "hx-on", "onclick=", "BRAPI", "ALPHAVANTAGE"} {
		if strings.Contains(html, forbidden) {
			t.Fatalf("unexpected external/inline content %q", forbidden)
		}
	}
	for _, tag := range regexp.MustCompile(`<script[^>]*>[^<]*</script>`).FindAllString(html, -1) {
		if !regexp.MustCompile(`^<script src="/assets/[a-z0-9.\-]+"( defer)?></script>$`).MatchString(tag) {
			t.Fatalf("nonlocal or inline script: %s", tag)
		}
	}
	for _, required := range []string{`"allowEval":false`, `"allowScriptTags":false`, `"selfRequestsOnly":true`, `"includeIndicatorStyles":false`, `href="#main-content"`, `<title>Painel · Peculi</title>`} {
		if !strings.Contains(html, required) {
			t.Fatalf("missing %s", required)
		}
	}
}

func TestAllSectionsCompleteAndFragment(t *testing.T) {
	page, _ := NewPage()
	for _, section := range navigation {
		for _, fragment := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/fragment=%t", section.Section, fragment), func(t *testing.T) {
				var output bytes.Buffer
				if err := page.RenderPage(&output, PageData{Section: section.Section, CSRFToken: "token"}, fragment); err != nil {
					t.Fatal(err)
				}
				html := output.String()
				if strings.Count(html, `id="page-content"`) != 1 || strings.Count(html, `aria-current="page"`) != 1 || !strings.Contains(html, "<title>"+section.Title+" · Peculi</title>") {
					t.Fatal("missing unique region/current section/title")
				}
				if fragment && (strings.Contains(html, "<html") || strings.Contains(html, "<head") || strings.Contains(html, "<body") || strings.Contains(html, "<script")) {
					t.Fatal("fragment contains shell or executable content")
				}
				if !fragment && !strings.Contains(html, "<!doctype html>") {
					t.Fatal("missing complete shell")
				}
				if section.Section != "painel" && section.Section != "componentes" && !strings.Contains(html, "Ainda não disponível") {
					t.Fatal("placeholder conceals missing business functionality")
				}
			})
		}
	}
}

func TestFormPreservesEscapedInputAndAccessibleErrors(t *testing.T) {
	page, _ := NewPage()
	for _, name := range []string{`"><script>window.injected=true</script>`, "  nome  ", strings.Repeat("😀", 80), strings.Repeat("😀", 81), " \t  "} {
		for _, fragment := range []bool{false, true} {
			var output bytes.Buffer
			data := PageData{Section: "componentes", CSRFToken: `"<token>`, Form: FormData{Name: name, Errors: map[string]string{"nome": "Informe um nome de até 80 caracteres."}}}
			if err := page.RenderPage(&output, data, fragment); err != nil {
				t.Fatal(err)
			}
			html := output.String()
			for _, required := range []string{`value="` + template.HTMLEscapeString(name) + `"`, `aria-invalid="true"`, `aria-describedby="nome-help nome-error"`, `for="nome"`, `id="nome-error"`, `id="error-summary"`, `href="#nome"`, `name="csrf_token"`, `hx-post="/componentes"`} {
				if !strings.Contains(html, required) {
					t.Fatalf("missing escaped value/accessibility contract: %s", required)
				}
			}
			if strings.Contains(html, "maxlength") || strings.Contains(html, `<script>window.injected`) {
				t.Fatal("UTF-16 length restriction or unsafe input")
			}
		}
	}
}

func TestSuccessAndComponentDefinitions(t *testing.T) {
	page, _ := NewPage()
	for _, name := range []string{"alert", "status", "card", "button", "input", "empty", "loading", "stale", "partial"} {
		if page.template.Lookup(name) == nil {
			t.Fatalf("missing reusable component %s", name)
		}
	}
	var output bytes.Buffer
	if err := page.RenderPage(&output, PageData{Section: "componentes", Form: FormData{Success: true}}, true); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(output.String(), `role="status"`) || !strings.Contains(output.String(), "não criou nem armazenou dados") {
		t.Fatal("missing truthful success status")
	}
}

func TestRenderingFailureIsBufferedAndSanitized(t *testing.T) {
	page := &Page{template: template.Must(template.New("document").Parse(`SENTINEL_PARTIAL{{.Missing}}`))}
	var output bytes.Buffer
	err := page.Render(&output, "token")
	if err == nil || err.Error() != "page rendering failed" || output.Len() != 0 {
		t.Fatal("render error leaked details or partial output")
	}
	page, _ = NewPage()
	for _, section := range []string{"", "../../document", "<script>"} {
		if err := page.RenderPage(&output, PageData{Section: section}, true); err == nil || output.Len() != 0 {
			t.Fatal("unknown section accepted")
		}
	}
}

func TestAssetAllowlistMethodsAndTypes(t *testing.T) {
	handler := Assets()
	for path, contentType := range map[string]string{
		"app.css": "text/css", "app.js": "text/javascript", "theme.js": "text/javascript", "htmx-2.0.11.min.js": "text/javascript", "nunito-latin.woff2": "font/woff2", "licenses/Nunito-OFL.txt": "text/plain", "licenses/htmx-LICENSE.txt": "text/plain", "licenses/identidade-visual-LICENSE.txt": "text/plain", "ASSETS.md": "text/plain",
	} {
		for _, method := range []string{"GET", "HEAD"} {
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, httptest.NewRequest(method, "/assets/"+path, nil))
			if w.Code != 200 || !strings.HasPrefix(w.Header().Get("Content-Type"), contentType) || (method == "HEAD" && w.Body.Len() != 0) || (method == "GET" && w.Body.Len() == 0) {
				t.Fatalf("asset %s %s: %d", method, path, w.Code)
			}
		}
	}
	for _, path := range []string{"/assets/", "/assets/index.html", "/assets/components.html", "/assets/licenses/", "/assets/../app.css", "/app.css", "/assets/unknown", "/assets//app.css"} {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != 404 {
			t.Fatalf("asset path exposed: %s", path)
		}
	}
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest("POST", "/assets/app.js", nil))
	if w.Code != http.StatusMethodNotAllowed || w.Header().Get("Allow") != "GET, HEAD" {
		t.Fatal("asset method not rejected")
	}
}

func TestVendorAssetChecksums(t *testing.T) {
	for path, want := range map[string]string{
		"htmx-2.0.11.min.js": "d6fdc75f204e6bdefa99b69bf1e6d4ac69b8a364f77929f45c13476b4000f717",
		"nunito-latin.woff2": "a5906e15ceb68f73d3b2c2076b4057c3f6ed401186d56283b45ce12944ca0735",
	} {
		body, err := files.ReadFile("static/" + path)
		if err != nil || fmt.Sprintf("%x", sha256.Sum256(body)) != want {
			t.Fatalf("vendor asset changed: %s", path)
		}
	}
}
