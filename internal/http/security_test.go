package localhttp

import (
	"bytes"
	"encoding/base64"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

const testAuthority = "127.0.0.1:3333"

func assertHeaders(t *testing.T, w *httptest.ResponseRecorder) {
	t.Helper()
	for name, expected := range map[string]string{
		"Content-Security-Policy": "default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self'; font-src 'self'; connect-src 'self'; object-src 'none'; base-uri 'none'; frame-ancestors 'none'; form-action 'self'",
		"X-Content-Type-Options":  "nosniff", "Referrer-Policy": "no-referrer", "X-Frame-Options": "DENY", "Cache-Control": "no-store",
	} {
		if actual := w.Header().Get(name); actual != expected {
			t.Errorf("%s = %q, want %q", name, actual, expected)
		}
	}
}

func request(method, body string) *http.Request {
	r := httptest.NewRequest(method, "http://"+testAuthority+"/", strings.NewReader(body))
	return r
}

func perform(t *testing.T, handler http.Handler, r *http.Request, status int) *httptest.ResponseRecorder {
	t.Helper()
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, r)
	if w.Code != status {
		t.Fatalf("%s status = %d, want %d; body %q", r.Method, w.Code, status, w.Body.String())
	}
	assertHeaders(t, w)
	if strings.Contains(w.Body.String(), "SYNTHETIC_PROVIDER_SENTINEL") {
		t.Fatal("sentinel disclosed")
	}
	return w
}

func fixture(t *testing.T) (http.Handler, *int, *http.Cookie, string) {
	t.Helper()
	s, err := newSecurity(testAuthority, nil)
	if err != nil {
		t.Fatal(err)
	}
	writes := new(int)
	handler := s.wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" || r.Method == "HEAD" || r.Method == "OPTIONS" {
			_, _ = io.WriteString(w, CSRFToken(r))
			return
		}
		if _, err := io.Copy(io.Discard, r.Body); err != nil {
			var large *http.MaxBytesError
			if errors.As(err, &large) {
				http.Error(w, "too large", 413)
			} else {
				http.Error(w, "bad body", 400)
			}
			return
		}
		*writes++
		w.WriteHeader(204)
	}))
	w := perform(t, handler, request("GET", ""), 200)
	cookies := w.Result().Cookies()
	if len(cookies) != 1 {
		t.Fatal("expected one cookie")
	}
	return handler, writes, cookies[0], w.Body.String()
}

func authenticated(method, body string, cookie *http.Cookie, token string) *http.Request {
	r := request(method, body)
	r.AddCookie(cookie)
	r.Header.Set("X-CSRF-Token", token)
	r.Header.Set("Origin", "http://"+testAuthority)
	return r
}

func TestCSRFSuccessAndSafeNavigationDoesNotWrite(t *testing.T) {
	handler, writes, cookie, token := fixture(t)
	if cookie.Name != cookieName || cookie.Path != "/" || !cookie.HttpOnly || cookie.SameSite != http.SameSiteStrictMode || cookie.Secure || cookie.Domain != "" || cookie.MaxAge != 0 || !cookie.Expires.IsZero() {
		t.Fatal("wrong cookie attributes")
	}
	if _, ok := decode(cookie.Value); !ok {
		t.Fatal("invalid nonce")
	}
	if _, ok := decode(token); !ok || token == cookie.Value {
		t.Fatal("invalid derived token")
	}
	for _, method := range []string{"GET", "HEAD", "OPTIONS"} {
		r := request(method, "")
		r.AddCookie(cookie)
		w := perform(t, handler, r, 200)
		if len(w.Result().Cookies()) != 0 {
			t.Fatal("valid cookie unexpectedly replaced")
		}
	}
	if *writes != 0 {
		t.Fatal("safe request mutated")
	}
	for _, method := range []string{"POST", "PUT", "PATCH", "DELETE"} {
		perform(t, handler, authenticated(method, "", cookie, token), 204)
	}
	r := authenticated("POST", "", cookie, token)
	r.Header.Del("Origin")
	perform(t, handler, r, 204)
	r = authenticated("POST", url.Values{"csrf_token": {token}}.Encode(), cookie, token)
	r.Header.Del("X-CSRF-Token")
	r.Header.Del("Origin")
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded; charset=UTF-8")
	perform(t, handler, r, 204)
	r = authenticated("POST", `{"value":1}`, cookie, token)
	r.Header.Set("Content-Type", "application/json")
	perform(t, handler, r, 204)
	if *writes != 7 {
		t.Fatalf("writes = %d", *writes)
	}
	if CSRFToken(request("GET", "")) != "" {
		t.Fatal("unexpected context token")
	}
}

func TestRejectionsNeverReachDownstream(t *testing.T) {
	handler, writes, cookie, token := fixture(t)
	_, _, otherCookie, _ := fixture(t)
	cases := []struct {
		name   string
		change func(*http.Request)
		status int
	}{
		{"wrong host", func(r *http.Request) { r.Host = "evil.test:3333" }, 403},
		{"missing host", func(r *http.Request) { r.Host = "" }, 403},
		{"alias", func(r *http.Request) { r.Host = "localhost:3333" }, 403},
		{"no port", func(r *http.Request) { r.Host = "127.0.0.1" }, 403},
		{"foreign origin", func(r *http.Request) { r.Header.Set("Origin", "http://evil.test") }, 403},
		{"null origin", func(r *http.Request) { r.Header.Set("Origin", "null") }, 403},
		{"empty origin", func(r *http.Request) { r.Header.Set("Origin", "") }, 403},
		{"malformed origin", func(r *http.Request) { r.Header.Set("Origin", "://") }, 403},
		{"origin path", func(r *http.Request) { r.Header.Set("Origin", "http://"+testAuthority+"/") }, 403},
		{"duplicate origin", func(r *http.Request) { r.Header.Add("Origin", "http://"+testAuthority) }, 403},
		{"joined origins", func(r *http.Request) { r.Header.Set("Origin", "http://"+testAuthority+", http://"+testAuthority) }, 403},
		{"no cookie", func(r *http.Request) { r.Header.Del("Cookie") }, 403},
		{"bad cookie", func(r *http.Request) { r.Header.Set("Cookie", cookieName+"=not-a-nonce") }, 403},
		{"duplicate cookie", func(r *http.Request) { r.AddCookie(cookie) }, 403},
		{"malformed duplicate cookie", func(r *http.Request) { r.Header.Add("Cookie", cookieName+"=bad\\value") }, 403},
		{"cross-cookie", func(r *http.Request) { r.Header.Del("Cookie"); r.AddCookie(otherCookie) }, 403},
		{"no token", func(r *http.Request) { r.Header.Del("X-CSRF-Token") }, 403},
		{"no origin or token", func(r *http.Request) { r.Header.Del("Origin"); r.Header.Del("X-CSRF-Token") }, 403},
		{"empty token", func(r *http.Request) { r.Header.Set("X-CSRF-Token", "") }, 403},
		{"bad token", func(r *http.Request) { r.Header.Set("X-CSRF-Token", "bad") }, 403},
		{"wrong token", func(r *http.Request) {
			r.Header.Set("X-CSRF-Token", base64.RawURLEncoding.EncodeToString(make([]byte, 32)))
		}, 403},
		{"duplicate token", func(r *http.Request) { r.Header.Add("X-CSRF-Token", token) }, 403},
		{"padded token", func(r *http.Request) { r.Header.Set("X-CSRF-Token", token+"=") }, 403},
		{"unsupported", func(r *http.Request) { r.Method = "TRACE" }, 405},
		{"connect", func(r *http.Request) { r.Method = "CONNECT" }, 405},
		{"lowercase", func(r *http.Request) { r.Method = "post" }, 405},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := authenticated("POST", "", cookie, token)
			tc.change(r)
			w := perform(t, handler, r, tc.status)
			if len(w.Result().Cookies()) != 0 {
				t.Fatal("unsafe rejection issued cookie")
			}
			if *writes != 0 {
				t.Fatal("rejected request wrote downstream")
			}
		})
	}
	r := authenticated("POST", "", cookie, token)
	r.Host = "evil.test"
	r.Header.Set("X-Forwarded-Host", testAuthority)
	r.Header.Set("Forwarded", "host="+testAuthority)
	perform(t, handler, r, 403)
	other, otherWrites, _, _ := fixture(t)
	perform(t, other, authenticated("POST", "", cookie, token), 403)
	if *otherWrites != 0 {
		t.Fatal("restarted secret accepted old token")
	}
}

var unsafeMethods = []string{http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete}

func TestUnsafeMethodTokenPaths(t *testing.T) {
	for _, method := range unsafeMethods {
		for _, path := range []string{"header", "form"} {
			for _, origin := range []string{"expected", "absent"} {
				t.Run(method+"/"+path+"/"+origin, func(t *testing.T) {
					handler, writes, cookie, token := fixture(t)
					r := authenticated(method, "csrf_token="+token+"&value=1", cookie, token)
					r.Header.Set("Content-Type", "application/x-www-form-urlencoded; charset=UTF-8")
					if path == "form" {
						r.Header.Del("X-CSRF-Token")
					}
					if origin == "absent" {
						r.Header.Del("Origin")
					}
					w := perform(t, handler, r, 204)
					if *writes != 1 || len(w.Result().Cookies()) != 0 {
						t.Fatal("valid unsafe request must write exactly once without issuing a cookie")
					}
				})
			}
		}
	}
}

func TestFormTokenFailuresAndHeaderPrecedence(t *testing.T) {
	for _, method := range unsafeMethods {
		t.Run(method, func(t *testing.T) {
			handler, writes, cookie, token := fixture(t)
			for _, tc := range []struct {
				name, body, query string
				status            int
			}{
				{"missing", "value=1", "", 403},
				{"empty", "csrf_token=", "", 403},
				{"duplicate", "csrf_token=" + token + "&csrf_token=" + token, "", 403},
				{"encoded duplicate", "csrf_token=" + token + "&csrf%5ftoken=" + token, "", 403},
				{"bad", "csrf_token=bad", "", 403},
				{"padded", "csrf_token=" + token + "=", "", 403},
				{"noncanonical", "csrf_token=" + strings.Repeat("A", 42) + "B", "", 403},
				{"malformed", "csrf_token=" + token + "&x=%zz", "", 400},
				{"semicolon", "csrf_token=" + token + ";x=1", "", 400},
				{"query only", "value=1", "csrf_token=" + token, 403},
				{"query cannot rescue bad body token", "csrf_token=bad", "csrf_token=" + token, 403},
				{"query cannot rescue duplicate body token", "csrf_token=" + token + "&csrf_token=" + token, "csrf_token=" + token, 403},
				{"malformed query", "csrf_token=" + token, "x=%zz", 400},
			} {
				t.Run(tc.name, func(t *testing.T) {
					r := authenticated(method, tc.body, cookie, token)
					r.URL.RawQuery = tc.query
					r.Header.Del("X-CSRF-Token")
					r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
					w := perform(t, handler, r, tc.status)
					if *writes != 0 || len(w.Result().Cookies()) != 0 {
						t.Fatal("rejected form wrote downstream or issued a cookie")
					}
				})
			}
			for _, header := range []string{"", "bad", "duplicate"} {
				t.Run("invalid header/"+header, func(t *testing.T) {
					r := authenticated(method, "csrf_token="+token, cookie, header)
					r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
					if header == "duplicate" {
						r.Header.Set("X-CSRF-Token", token)
						r.Header.Add("X-CSRF-Token", token)
					}
					perform(t, handler, r, 403)
					if *writes != 0 {
						t.Fatal("form overrode invalid header")
					}
				})
			}
			// Header authentication leaves the body for the downstream consumer.
			for _, body := range []string{"csrf_token=bad&csrf_token=bad", "x=%zz"} {
				r := authenticated(method, body, cookie, token)
				r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
				before := *writes
				perform(t, handler, r, 204)
				if *writes != before+1 {
					t.Fatal("valid header did not take precedence")
				}
			}
			r := authenticated(method, `{"csrf_token":"`+token+`"}`, cookie, token)
			r.Header.Del("X-CSRF-Token")
			r.Header.Set("Content-Type", "application/json")
			before := *writes
			perform(t, handler, r, 403)
			if *writes != before {
				t.Fatal("non-form token wrote downstream")
			}
			r = authenticated(method, "", cookie, token)
			r.Header.Del("X-CSRF-Token")
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			r.Body = io.NopCloser(io.MultiReader(strings.NewReader("csrf_token="+token), failReader{}))
			r.ContentLength = -1
			perform(t, handler, r, 400)
			if *writes != before {
				t.Fatal("failed body read wrote downstream")
			}
		})
	}
}

func TestUnsafeMethodBodyBoundaries(t *testing.T) {
	for _, method := range unsafeMethods {
		for _, path := range []string{"header", "form"} {
			for _, size := range []int64{BodyLimit, BodyLimit + 1} {
				for _, length := range []string{"known", "unknown"} {
					t.Run(method+"/"+path+"/"+strconv.FormatInt(size, 10)+"/"+length, func(t *testing.T) {
						handler, writes, cookie, token := fixture(t)
						prefix := ""
						if path == "form" {
							prefix = "csrf_token=" + token + "&padding="
						}
						body := prefix + strings.Repeat("a", int(size)-len(prefix))
						r := authenticated(method, body, cookie, token)
						if path == "form" {
							r.Header.Del("X-CSRF-Token")
							r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
						}
						if length == "unknown" {
							r.ContentLength = -1
						}
						status, expectedWrites := 204, 1
						if size > BodyLimit {
							status, expectedWrites = 413, 0
						}
						perform(t, handler, r, status)
						if *writes != expectedWrites {
							t.Fatalf("writes = %d, want %d", *writes, expectedWrites)
						}
					})
				}
			}
		}
	}
}

func TestUnsafeMethodDownstreamFormSemantics(t *testing.T) {
	for _, method := range unsafeMethods {
		for _, path := range []string{"header", "form"} {
			t.Run(method+"/"+path, func(t *testing.T) {
				s, err := newSecurity(testAuthority, nil)
				if err != nil {
					t.Fatal(err)
				}
				nonce := make([]byte, 32)
				cookie := &http.Cookie{Name: cookieName, Value: base64.RawURLEncoding.EncodeToString(nonce)}
				token := base64.RawURLEncoding.EncodeToString(s.token(nonce))
				body := "csrf_token=" + token + "&value=body&value=second"
				writes := 0
				handler := s.wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					remaining, err := io.ReadAll(r.Body)
					if err != nil {
						t.Fatal(err)
					}
					if path == "header" {
						if string(remaining) != body || r.PostForm != nil || r.Form != nil {
							t.Fatal("header authentication consumed or parsed body")
						}
					} else {
						expectedBody := url.Values{"csrf_token": {token}, "value": {"body", "second"}}
						expectedMerged := url.Values{"csrf_token": {token, "query-only"}, "value": {"body", "second", "query"}, "extra": {"query"}}
						if len(remaining) != 0 || !reflect.DeepEqual(r.PostForm, expectedBody) || !reflect.DeepEqual(r.Form, expectedMerged) {
							t.Fatal("form body consumption, body-only PostForm or merged Form changed")
						}
						if err := r.ParseForm(); err != nil || r.PostForm.Get("csrf_token") != token || r.FormValue("value") != "body" {
							t.Fatal("downstream form access changed")
						}
					}
					writes++
					w.WriteHeader(204)
				}))
				r := authenticated(method, body, cookie, token)
				r.URL.RawQuery = "csrf_token=query-only&value=query&extra=query"
				r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
				if path == "form" {
					r.Header.Del("X-CSRF-Token")
				}
				perform(t, handler, r, 204)
				if writes != 1 {
					t.Fatal("expected one downstream write")
				}
			})
		}
	}
}

type failReader struct{}

func (failReader) Read([]byte) (int, error) { return 0, errors.New("SYNTHETIC_PROVIDER_SENTINEL") }

func TestEntropyFailuresAndCookieRenewal(t *testing.T) {
	if _, err := newSecurity(testAuthority, failReader{}); err == nil || err.Error() != "security initialization failed" {
		t.Fatal("entropy failure not sanitized")
	}
	// Enough entropy for startup, none left for browser nonce.
	s, err := newSecurity(testAuthority, bytes.NewReader(make([]byte, 32)))
	if err != nil {
		t.Fatal(err)
	}
	called := false
	h := s.wrap(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { called = true }))
	perform(t, h, request("GET", ""), 500)
	if called {
		t.Fatal("entropy error reached downstream")
	}
	h, writes, cookie, _ := fixture(t)
	for _, rawCookie := range []string{cookieName + "=bad", cookie.String() + "; " + cookie.Name + "=" + cookie.Value} {
		r := request("GET", "")
		r.Header.Set("Cookie", rawCookie)
		w := perform(t, h, r, 200)
		if len(w.Result().Cookies()) != 1 {
			t.Fatal("invalid browser cookie not renewed on safe request")
		}
	}
	if *writes != 0 {
		t.Fatal("cookie renewal made financial write")
	}
}

func TestCanonicalFixedLengthEncoding(t *testing.T) {
	canonical := base64.RawURLEncoding.EncodeToString(make([]byte, 32))
	for _, bad := range []string{canonical + "=", canonical + "\n", canonical[:42], canonical[:42] + "B", strings.Repeat("!", 43)} {
		if _, ok := decode(bad); ok {
			t.Fatalf("accepted noncanonical token %q", bad)
		}
	}
	if _, ok := decode(canonical); !ok {
		t.Fatal("rejected canonical token")
	}
}
