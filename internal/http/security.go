package localhttp

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strings"
)

const BodyLimit int64 = 5 * 1024 * 1024
const cookieName = "peculi_csrf"
const ContentSecurityPolicy = "default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self'; font-src 'self'; connect-src 'self'; object-src 'none'; base-uri 'none'; frame-ancestors 'none'; form-action 'self'"

type csrfContextKey struct{}

func CSRFToken(r *http.Request) string {
	token, _ := r.Context().Value(csrfContextKey{}).(string)
	return token
}

type security struct {
	authority string
	secret    [32]byte
	entropy   io.Reader
}

func newSecurity(authority string, entropy io.Reader) (*security, error) {
	if entropy == nil {
		entropy = rand.Reader
	}
	s := &security{authority: authority, entropy: entropy}
	if _, err := io.ReadFull(entropy, s.secret[:]); err != nil {
		return nil, errors.New("security initialization failed")
	}
	return s, nil
}

func decode(value string) ([]byte, bool) {
	if len(value) != base64.RawURLEncoding.EncodedLen(32) {
		return nil, false
	}
	decoded, err := base64.RawURLEncoding.Strict().DecodeString(value)
	return decoded, err == nil && len(decoded) == 32 && base64.RawURLEncoding.EncodeToString(decoded) == value
}

func nonceCookie(r *http.Request) ([]byte, bool) {
	// Count raw names too: net/http's cookie parser may discard an invalid
	// value, which must not hide a duplicate next to a valid nonce.
	count := 0
	for _, line := range r.Header.Values("Cookie") {
		for _, part := range strings.Split(line, ";") {
			name, _, _ := strings.Cut(strings.TrimSpace(part), "=")
			if strings.TrimSpace(name) == cookieName {
				count++
			}
		}
	}
	if count != 1 {
		return nil, false
	}
	for _, cookie := range r.Cookies() {
		if cookie.Name == cookieName {
			return decode(cookie.Value)
		}
	}
	return nil, false
}

func (s *security) token(nonce []byte) []byte {
	mac := hmac.New(sha256.New, s.secret[:])
	mac.Write(nonce)
	return mac.Sum(nil)
}

func securityHeaders(w http.ResponseWriter) {
	w.Header().Set("Content-Security-Policy", ContentSecurityPolicy)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("Cache-Control", "no-store")
}

// Request.ParseForm ignores DELETE bodies. Parse the bounded body separately
// so CSRF validation never accepts a token from the query string.
func parseBodyForm(r *http.Request) error {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		return err
	}
	r.PostForm, err = url.ParseQuery(string(body))
	if err != nil {
		return err
	}
	return r.ParseForm()
}

func (s *security) issueNonce(w http.ResponseWriter) ([]byte, error) {
	nonce := make([]byte, 32)
	if _, err := io.ReadFull(s.entropy, nonce); err != nil {
		return nil, err
	}
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: base64.RawURLEncoding.EncodeToString(nonce), Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode})
	return nonce, nil
}

func (s *security) validateMutation(w http.ResponseWriter, r *http.Request, nonce []byte, validCookie bool) bool {
	origins := r.Header.Values("Origin")
	if len(origins) > 0 && (len(origins) != 1 || origins[0] != "http://"+s.authority) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return false
	}
	r.Body = http.MaxBytesReader(w, r.Body, BodyLimit)
	if r.ContentLength > BodyLimit {
		http.Error(w, "request body too large", http.StatusRequestEntityTooLarge)
		return false
	}
	if !validCookie {
		http.Error(w, "forbidden", http.StatusForbidden)
		return false
	}
	tokens, ok := mutationTokens(w, r)
	if !ok {
		return false
	}
	if len(tokens) != 1 {
		http.Error(w, "forbidden", http.StatusForbidden)
		return false
	}
	submitted, ok := decode(tokens[0])
	if !ok || !hmac.Equal(submitted, s.token(nonce)) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return false
	}
	return true
}

func mutationTokens(w http.ResponseWriter, r *http.Request) ([]string, bool) {
	tokens := r.Header.Values("X-CSRF-Token")
	if len(tokens) > 0 {
		return tokens, true
	}
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/x-www-form-urlencoded" {
		http.Error(w, "forbidden", http.StatusForbidden)
		return nil, false
	}
	if err := parseBodyForm(r); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			http.Error(w, "request body too large", http.StatusRequestEntityTooLarge)
		} else {
			http.Error(w, "invalid form", http.StatusBadRequest)
		}
		return nil, false
	}
	return r.PostForm["csrf_token"], true
}

func (s *security) wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		securityHeaders(w)
		if r.Host != s.authority {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		safe := false
		switch r.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
			safe = true
		case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		default:
			w.Header().Set("Allow", "GET, HEAD, OPTIONS, POST, PUT, PATCH, DELETE")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		nonce, validCookie := nonceCookie(r)
		if safe && !validCookie {
			var err error
			nonce, err = s.issueNonce(w)
			if err != nil {
				http.Error(w, "internal server error", http.StatusInternalServerError)
				return
			}
		} else if !safe && !s.validateMutation(w, r, nonce, validCookie) {
			return
		}
		token := base64.RawURLEncoding.EncodeToString(s.token(nonce))
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), csrfContextKey{}, token)))
	})
}
