package localhttp

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/gleison/peculi/internal/config"
	"github.com/gleison/peculi/web"
)

func testConfig(t *testing.T, host string) config.Config {
	t.Helper()
	cfg, err := config.Load(func(key string) (string, bool) { return host, key == "PECULI_HOST" })
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

func TestNavigationRoutesHeadersAndNoBusinessMutationEndpoint(t *testing.T) {
	t.Setenv("BRAPI_TOKEN", "SYNTHETIC_PROVIDER_SENTINEL")
	t.Setenv("ALPHAVANTAGE_API_KEY", "SYNTHETIC_PROVIDER_SENTINEL")
	h, err := NewHandler(testConfig(t, "127.0.0.1"), nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	w := perform(t, h, request("GET", ""), 200)
	if w.Header().Get("Content-Type") != "text/html; charset=utf-8" {
		t.Fatal("wrong content type")
	}
	token := regexp.MustCompile(`<meta name="csrf-token" content="([^"]+)">`).FindStringSubmatch(w.Body.String())
	if len(token) != 2 {
		t.Fatal("token not delivered to template")
	}
	cookie := w.Result().Cookies()[0]
	head := perform(t, h, request("HEAD", ""), 200)
	if head.Body.Len() != 0 {
		t.Fatal("HEAD returned body")
	}
	for _, path := range []string{"/unknown", "/movimentacoes", "/static/index.html"} {
		r := request("GET", "")
		r.URL.Path = path
		perform(t, h, r, 404)
	}
	for _, method := range []string{"OPTIONS", "POST", "PUT", "PATCH", "DELETE"} {
		r := authenticated(method, "", cookie, token[1])
		w := perform(t, h, r, 405)
		if w.Header().Get("Allow") != "GET, HEAD" {
			t.Fatal("wrong route Allow")
		}
	}
	for _, host := range []string{"", "localhost:3333", "127.0.0.2:3333", "127.0.0.1", "127.0.0.1:03333", "127.0.0.1:3333."} {
		r := request("GET", "")
		r.Host = host
		r.URL.Path = "/unknown"
		perform(t, h, r, 403)
	}
	w = perform(t, h, request("TRACE", ""), 405)
	if w.Header().Get("Allow") != "GET, HEAD, OPTIONS, POST, PUT, PATCH, DELETE" {
		t.Fatal("wrong middleware Allow")
	}
	r := request("GET", "")
	r.Header.Set("X-Forwarded-Host", "evil.test")
	r.Header.Set("X-Forwarded-Proto", "https")
	perform(t, h, r, 200)
}

func TestIPv6AuthorityAndInitialization(t *testing.T) {
	cfg := testConfig(t, "::1")
	h, err := NewHandler(cfg, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("GET", "http://[::1]:3333/", nil)
	perform(t, h, r, 200)
	r.Host = "::1:3333"
	perform(t, h, r, 403)
	if _, err := NewHandler(config.Config{}, nil, nil, nil); err == nil {
		t.Fatal("zero config accepted")
	}
	if _, err := NewHandler(cfg, failReader{}, nil, nil); err == nil {
		t.Fatal("entropy failure accepted")
	}
}

type pageRenderFunc func(io.Writer, web.PageData, bool) error

func (render pageRenderFunc) RenderPage(w io.Writer, data web.PageData, fragment bool) error {
	return render(w, data, fragment)
}

func TestRenderingErrorHeadersAndSanitization(t *testing.T) {
	s, err := newSecurity(testAuthority, nil)
	if err != nil {
		t.Fatal(err)
	}
	h := s.wrap(routes(pageRenderFunc(func(w io.Writer, data web.PageData, fragment bool) error {
		_, _ = io.WriteString(w, "SYNTHETIC_PROVIDER_SENTINEL")
		return errors.New("SYNTHETIC_PROVIDER_SENTINEL")
	})))
	for _, method := range []string{http.MethodGet, http.MethodHead} {
		for _, fragment := range []bool{false, true} {
			r := request(method, "")
			if fragment {
				r.Header.Set("HX-Request", "true")
			}
			w := perform(t, h, r, 500)
			if strings.Contains(w.Body.String(), "SENTINEL") {
				t.Fatal("partial/error detail leaked")
			}
			if method == http.MethodHead && w.Body.Len() != 0 {
				t.Fatal("HEAD render failure returned body")
			}
		}
	}
}

func TestExactServerLimits(t *testing.T) {
	cfg := testConfig(t, "127.0.0.1")
	h := http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})
	s := NewServer(cfg, h)
	if s.Addr != testAuthority || s.Handler == nil || s.ReadHeaderTimeout != 5*time.Second || s.ReadTimeout != 15*time.Second || s.WriteTimeout != 30*time.Second || s.IdleTimeout != 60*time.Second || s.MaxHeaderBytes != 1024*1024 || !s.DisableGeneralOptionsHandler || BodyLimit != 5*1024*1024 || s.ErrorLog == nil {
		t.Fatal("server limits/configuration mismatch")
	}
}

func TestOptionsAsteriskThroughServer(t *testing.T) {
	testOptionsAsterisk(t, false)
}

// This test-only alternate setting reproduces net/http's old default bypass;
// production configuration is never changed to obtain the negative control.
func TestOptionsAsteriskDefaultBypassNegativeControl(t *testing.T) {
	testOptionsAsterisk(t, true)
}

func testOptionsAsterisk(t *testing.T, oldDefault bool) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	_, port, err := net.SplitHostPort(listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(func(key string) (string, bool) { return port, key == "PECULI_PORT" })
	if err != nil {
		t.Fatal(err)
	}
	handler, err := NewHandler(cfg, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	server := NewServer(cfg, handler)
	if !server.DisableGeneralOptionsHandler {
		t.Fatal("NewServer must disable the general OPTIONS responder")
	}
	if oldDefault {
		server.DisableGeneralOptionsHandler = false
	}
	result := make(chan error, 1)
	go func() { result <- server.Serve(listener) }()
	defer func() {
		if err := server.Close(); err != nil {
			t.Error(err)
		}
		select {
		case err := <-result:
			if !errors.Is(err, http.ErrServerClosed) {
				t.Errorf("Serve: %v", err)
			}
		case <-time.After(3 * time.Second):
			t.Error("server did not terminate")
		}
	}()
	headers := map[string]string{
		"Content-Security-Policy": "default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self'; font-src 'self'; connect-src 'self'; object-src 'none'; base-uri 'none'; frame-ancestors 'none'; form-action 'self'",
		"X-Content-Type-Options":  "nosniff", "Referrer-Policy": "same-origin", "X-Frame-Options": "DENY", "Cache-Control": "no-store",
	}
	for _, tc := range []struct {
		name, host string
		status     int
	}{
		{"canonical", cfg.Authority(), http.StatusNotFound},
		{"foreign", "foreign.invalid:" + port, http.StatusForbidden},
	} {
		t.Run(tc.name, func(t *testing.T) {
			connection, err := net.DialTimeout("tcp", listener.Addr().String(), 2*time.Second)
			if err != nil {
				t.Fatal(err)
			}
			defer connection.Close()
			if err := connection.SetDeadline(time.Now().Add(3 * time.Second)); err != nil {
				t.Fatal(err)
			}
			if _, err := fmt.Fprintf(connection, "OPTIONS * HTTP/1.1\r\nHost: %s\r\nConnection: close\r\n\r\n", tc.host); err != nil {
				t.Fatal(err)
			}
			response, err := http.ReadResponse(bufio.NewReader(connection), &http.Request{Method: http.MethodOptions})
			if err != nil {
				t.Fatal(err)
			}
			defer response.Body.Close()
			if _, err := io.Copy(io.Discard, response.Body); err != nil {
				t.Fatal(err)
			}
			wantStatus := tc.status
			if oldDefault {
				wantStatus = http.StatusOK
			}
			if response.Proto != "HTTP/1.1" || response.StatusCode != wantStatus {
				t.Fatalf("protocol/status = %s %d, want HTTP/1.1 %d", response.Proto, response.StatusCode, wantStatus)
			}
			for name, expected := range headers {
				values := response.Header.Values(name)
				if oldDefault {
					if len(values) != 0 {
						t.Errorf("negative control unexpectedly supplied %s: %q", name, values)
					}
				} else if len(values) != 1 || values[0] != expected {
					t.Errorf("%s = %q, want exactly [%q]", name, values, expected)
				}
			}
			if oldDefault {
				t.Logf("NEGATIVE CONTROL: old default OPTIONS * Host=%s returned 200 instead of protected %d and omitted all five security/cache headers", tc.host, tc.status)
			} else {
				t.Logf("protected OPTIONS * Host=%s returned %d with all five exact security/cache headers", tc.host, tc.status)
			}
		})
	}
}
