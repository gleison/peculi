package web

import (
	"bytes"
	"html/template"
	"strings"
	"testing"
)

func TestEmbeddedPageEscapesAndHasNoExternalAssets(t *testing.T) {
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
	for _, forbidden := range []string{"https://", "http://", "<script", "<link", "style=", "<style", "BRAPI", "ALPHAVANTAGE"} {
		if strings.Contains(html, forbidden) {
			t.Fatalf("unexpected external/active content %q", forbidden)
		}
	}
}

func TestRenderingFailureIsBufferedAndSanitized(t *testing.T) {
	page := &Page{template: template.Must(template.New("broken").Parse(`SENTINEL_PARTIAL{{.Missing}}`))}
	var output bytes.Buffer
	err := page.Render(&output, "token")
	if err == nil || err.Error() != "page rendering failed" || output.Len() != 0 {
		t.Fatal("render error leaked details or partial output")
	}
}
