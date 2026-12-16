package localhttp

import (
	"bytes"
	"errors"
	"io"
	"log"
	"mime"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gleison/peculi/internal/app"
	"github.com/gleison/peculi/internal/config"
	"github.com/gleison/peculi/web"
)

// A nil entropy reader selects crypto/rand.Reader.
func NewHandler(cfg config.Config, entropy io.Reader, categories app.CategoryService, investmentService app.InvestmentService, movementServices ...app.MovementService) (http.Handler, error) {
	return newHandler(cfg, entropy, categories, investmentService, nil, movementServices...)
}

func NewHandlerWithIncome(cfg config.Config, entropy io.Reader, categories app.CategoryService, investments app.InvestmentService, income app.IncomeService, movements app.MovementService) (http.Handler, error) {
	return newHandler(cfg, entropy, categories, investments, income, movements)
}

func newHandler(cfg config.Config, entropy io.Reader, categories app.CategoryService, investmentService app.InvestmentService, income app.IncomeService, movementServices ...app.MovementService) (http.Handler, error) {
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
	base := routesWithServices(page, categories, investmentService, movementServices...)
	if income != nil && investmentService != nil {
		base = incomeRoutes(base, investmentService, income)
	}
	return security.wrap(base), nil
}

type pageRenderer interface {
	RenderPage(io.Writer, web.PageData, bool) error
}

func routes(page pageRenderer) http.Handler { return routesWithServices(page, nil, nil) }

func routesWithCategories(page pageRenderer, categories app.CategoryService) http.Handler {
	return routesWithServices(page, categories, nil)
}

func routesWithServices(page pageRenderer, categories app.CategoryService, investments app.InvestmentService, movementServices ...app.MovementService) http.Handler {
	var movements app.MovementService
	if len(movementServices) > 0 {
		movements = movementServices[0]
	}
	assets := web.Assets()
	sections := map[string]string{
		"/": "painel", "/investimentos": "investimentos", "/categorias": "categorias",
		"/importar": "importar", "/dados": "dados", "/componentes": "componentes",
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead {
			w = headResponseWriter{w}
		}
		if (r.URL.Path == "/investimentos" || strings.HasPrefix(r.URL.Path, "/investimentos/")) && investments != nil {
			investmentPage, ok := page.(*web.Page)
			if !ok {
				http.Error(w, "internal server error", http.StatusInternalServerError)
				return
			}
			serveInvestments(w, r, investmentPage, categories, investments, movements)
			return
		}
		if r.URL.Path == "/categorias" && categories != nil {
			w.Header().Add("Vary", "HX-Request, HX-History-Restore-Request")
			categoryPage, ok := page.(*web.Page)
			if !ok {
				http.Error(w, "internal server error", http.StatusInternalServerError)
				return
			}
			serveCategories(w, r, categoryPage, categories)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/assets/") {
			assets.ServeHTTP(w, r)
			return
		}
		w.Header().Add("Vary", "HX-Request, HX-History-Restore-Request")
		section, found := sections[r.URL.Path]
		if !found {
			http.NotFound(w, r)
			return
		}
		allow := "GET, HEAD"
		if section == "componentes" {
			allow += ", POST"
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead && !(r.Method == http.MethodPost && section == "componentes") {
			w.Header().Set("Allow", allow)
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		data := web.PageData{CSRFToken: CSRFToken(r), Section: section}
		status := http.StatusOK
		fragment := r.Header.Get("HX-Request") == "true" && r.Header.Get("HX-History-Restore-Request") != "true"
		if r.Method == http.MethodPost {
			form, ok := componentForm(w, r)
			if !ok {
				return
			}
			data.Form = form
			if len(form.Errors) != 0 {
				status = http.StatusUnprocessableEntity
			} else if !fragment {
				http.Redirect(w, r, "/componentes?sucesso=1", http.StatusSeeOther)
				return
			}
		} else if section == "componentes" {
			data.Form.Success = r.URL.Query().Get("sucesso") == "1"
		}
		renderPage(w, page, data, fragment, status)
	})
}

type headResponseWriter struct{ http.ResponseWriter }

func (w headResponseWriter) Write(body []byte) (int, error) { return len(body), nil }

func componentForm(w http.ResponseWriter, r *http.Request) (web.FormData, bool) {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/x-www-form-urlencoded" {
		http.Error(w, "unsupported media type", http.StatusUnsupportedMediaType)
		return web.FormData{}, false
	}
	// Header CSRF authenticates without parsing; the bounded body still needs
	// validation. Form CSRF has already parsed this same body in the stack.
	if r.PostForm == nil {
		if err := parseBodyForm(r); err != nil {
			var tooLarge *http.MaxBytesError
			if errors.As(err, &tooLarge) {
				http.Error(w, "request body too large", http.StatusRequestEntityTooLarge)
			} else {
				http.Error(w, "invalid form", http.StatusBadRequest)
			}
			return web.FormData{}, false
		}
	}
	name := r.PostForm.Get("nome")
	if len(r.PostForm["nome"]) > 1 || !utf8.ValidString(name) {
		http.Error(w, "invalid form", http.StatusBadRequest)
		return web.FormData{}, false
	}
	for _, character := range name {
		if character <= '\u001f' || character >= '\u007f' && character <= '\u009f' {
			http.Error(w, "invalid form", http.StatusBadRequest)
			return web.FormData{}, false
		}
	}
	form := web.FormData{Name: name}
	switch {
	case strings.TrimSpace(name) == "":
		form.Errors = map[string]string{"nome": "Informe um nome para o exemplo."}
	case utf8.RuneCountInString(name) > 80:
		form.Errors = map[string]string{"nome": "Use no máximo 80 caracteres."}
	default:
		form.Success = true
	}
	return form, true
}

func renderPage(w http.ResponseWriter, page pageRenderer, data web.PageData, fragment bool, status int) {
	var body bytes.Buffer
	if err := page.RenderPage(&body, data, fragment); err != nil {
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = body.WriteTo(w)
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
