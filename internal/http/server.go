package localhttp

import (
	"bytes"
	"errors"
	"io"
	"log"
	"net/http"
	"time"

	"github.com/gleison/peculi/internal/config"
	"github.com/gleison/peculi/web"
)

// A nil entropy reader selects crypto/rand.Reader.
func NewHandler(cfg config.Config, entropy io.Reader) (http.Handler, error) {
	if cfg.Authority() == "" {
		return nil, errors.New("invalid configuration")
	}
	page, err := web.NewPage()
	if err != nil {
		return nil, errors.New("HTTP initialization failed")
	}
	security, err := newSecurity(cfg.Authority(), entropy)
	if err != nil {
		return nil, err
	}
	return security.wrap(routes(page.Render)), nil
}

func routes(render func(io.Writer, string) error) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var body bytes.Buffer
		if err := render(&body, CSRFToken(r)); err != nil {
			http.Error(w, "internal server error", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if r.Method == http.MethodGet {
			_, _ = body.WriteTo(w)
		}
	})
}

func NewServer(cfg config.Config, handler http.Handler) *http.Server {
	return &http.Server{
		Addr: cfg.Authority(), Handler: handler,
		// Keep OPTIONS * inside the Host checks and security-header stack.
		DisableGeneralOptionsHandler: true,
		ReadHeaderTimeout:            5 * time.Second,
		ReadTimeout:                  15 * time.Second, WriteTimeout: 30 * time.Second,
		IdleTimeout: 60 * time.Second, MaxHeaderBytes: 1024 * 1024,
		// net/http can log handler panic values and TLS/connection details. Do not
		// emit uncontrolled runtime values; startup/lifecycle errors are sanitized.
		ErrorLog: log.New(io.Discard, "", 0),
	}
}
