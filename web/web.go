package web

import (
	"bytes"
	"embed"
	"errors"
	"html/template"
	"io"
	"net/http"
	"strings"
)

//go:embed static
var files embed.FS

// Page is safe for concurrent rendering.
type Page struct{ template *template.Template }

type PageData struct {
	CSRFToken   string
	Section     string
	Form        FormData
	Categories  *CategoryPageData
	Investments *InvestmentPageData
}

type FormData struct {
	Name    string
	Errors  map[string]string
	Success bool
}

type CategoryPageData struct {
	Navigation []NavigationView
	Categories []CategoryView
	CreateForm CategoryFormView
	Forms      map[int64]CategoryFormView
	Notice     string
	CSRFToken  string
}
type CategoryView struct {
	ID         int64
	Code, Name string
	Archived   bool
	Goal       *GoalView
}
type GoalView struct{ Total, Currency, TargetDate string }
type CategoryFormView struct {
	Action                                              string
	ID                                                  int64
	Code, Name, GoalTotal, GoalCurrency, GoalTargetDate string
	Errors                                              map[string]string
	GeneralError                                        string
}

type InvestmentPageData struct {
	CSRFToken                    string
	Investments                  []InvestmentView
	Categories                   []CategoryView
	Form                         InvestmentFormView
	Current                      *InvestmentView
	Notice                       string
	LookupCode                   string
	LegacyCDBRatesWithNUL        []int64
	InvestmentDrafts             []InvestmentDraftView
	Classes, Indexers, RateUnits []string
}
type InvestmentView struct {
	ID                                                                                  int64
	Code, Class, Name, Currency, LocationCountry, IssuerCountry, Exchange, Symbol, CNPJ string
	TreasuryType, TreasuryMaturity, Category, Method, Identifiers                       string
	PositionQuantity, PositionCost                                                      string
	CategoryID                                                                          int64
	Contract                                                                            *ContractView
	Movements                                                                           []MovementView
	AuditMovements                                                                      []MovementAuditView
	MovementDrafts                                                                      []MovementDraftView
	MovementForm                                                                        MovementFormView
	MovementError                                                                       string
	CreationCategory                                                                    *CreationCategoryView
	CDBRevision                                                                         *CDBRevisionView
}
type CreationCategoryView struct {
	Unknown                                                         bool
	OriginalCategoryID                                              int64
	Entries                                                         []CreationCategoryEntryView
	NextVersion                                                     int64
	Submitted                                                       bool
	SubmittedVersion, SubmittedCategoryID, SubmittedEvidence, Error string
}
type CreationCategoryEntryView struct {
	Version, CategoryID  int64
	Evidence, RecordedAt string
}
type MovementAuditView struct {
	ID       int64
	Canceled bool
}
type MovementFormView struct {
	DraftVersion                                                                         int64
	Source, ExternalID, Type, EffectiveDate, Order, Quantity, UnitPrice, Gross, Currency string
	Fees, TaxWithheld, NegotiationDate, SettlementDate, Notes                            string
}

type MovementView struct {
	ID                                                                       int64
	Source, ExternalID, Type, EffectiveDate, NegotiationDate, SettlementDate string
	Order                                                                    int64
	Quantity, UnitPrice, Gross, Fees, TaxWithheld, Currency, Notes           string
}
type CDBRevisionView struct {
	Entries                        []CDBRevisionEntryView
	NextVersion                    int64
	Version, Reason, Origin, Error string
	Terms                          ContractView
	OriginalInvalid                bool
}
type CDBRevisionEntryView struct {
	Version                    int64
	Terms                      ContractView
	Reason, Origin, RecordedAt string
}
type ContractView struct {
	Issuer, ContractedOn, Maturity, Indexer, Rate, RateUnit, Convention, CustomIndexer string
}
type MovementDraftView struct{ Identity, RecordedAt string }
type InvestmentDraftView struct {
	Identity, Name, Class, RecordedAt string
}
type InvestmentFormView struct {
	Code, Class, Name, Currency, LocationCountry, IssuerCountry, Exchange, Symbol, CNPJ   string
	IdentifierScheme, IdentifierValue, TreasuryType, TreasuryMaturity, CategoryID, Method string
	Issuer, ContractedOn, Maturity, Indexer, Rate, RateUnit, Convention, CustomIndexer    string
	Errors                                                                                map[string]string
	GeneralError                                                                          string
	DraftVersion                                                                          int64
}

type NavigationView struct {
	Section string
	Title   string
	Path    string
}

var navigation = []NavigationView{
	{"painel", "Painel", "/"},
	{"investimentos", "Investimentos", "/investimentos"},
	{"categorias", "Categorias", "/categorias"},
	{"importar", "Importar", "/importar"},
	{"dados", "Dados", "/dados"},
	{"componentes", "Componentes", "/componentes"},
}

type pageView struct {
	PageData
	Title      string
	Navigation []NavigationView
}

func NewPage() (*Page, error) {
	t, err := template.ParseFS(files, "static/index.html", "static/components.html")
	if err != nil {
		return nil, errors.New("page initialization failed")
	}
	return &Page{template: t}, nil
}

// Render preserves the original complete Painel rendering contract.
func (p *Page) Render(w io.Writer, token string) error {
	return p.RenderPage(w, PageData{CSRFToken: token, Section: "painel"}, false)
}

// RenderPage buffers template output; section keys never select template names.
func (p *Page) RenderCategories(w io.Writer, data CategoryPageData, fragment bool) error {
	data.Navigation = navigation
	name := "categories-fragment"
	var buffer bytes.Buffer
	if err := p.template.ExecuteTemplate(&buffer, name, data); err != nil {
		return errors.New("page rendering failed")
	}
	_, err := buffer.WriteTo(w)
	return err
}

func (p *Page) RenderInvestmentContent(w io.Writer, data InvestmentPageData) error {
	var buffer bytes.Buffer
	if err := p.template.ExecuteTemplate(&buffer, "investments-content", data); err != nil {
		return errors.New("page rendering failed")
	}
	_, err := buffer.WriteTo(w)
	return err
}

func (p *Page) RenderPage(w io.Writer, data PageData, fragment bool) error {
	view := pageView{PageData: data, Navigation: navigation}
	for _, item := range navigation {
		if item.Section == data.Section {
			view.Title = item.Title
			break
		}
	}
	if view.Title == "" {
		return errors.New("page rendering failed")
	}
	name := "document"
	if fragment {
		name = "fragment"
	}
	var buffer bytes.Buffer
	if err := p.template.ExecuteTemplate(&buffer, name, view); err != nil {
		return errors.New("page rendering failed")
	}
	_, err := buffer.WriteTo(w)
	return err
}

// Assets serves an explicit public allowlist, never templates or directories.
// The caller must place this handler behind the local HTTP security stack.
func Assets() http.Handler {
	assets := map[string]string{
		"app.css": "text/css; charset=utf-8", "theme.js": "text/javascript; charset=utf-8",
		"app.js": "text/javascript; charset=utf-8", "htmx-2.0.11.min.js": "text/javascript; charset=utf-8",
		"nunito-latin.woff2": "font/woff2", "ASSETS.md": "text/plain; charset=utf-8",
		"licenses/htmx-LICENSE.txt":              "text/plain; charset=utf-8",
		"licenses/Nunito-OFL.txt":                "text/plain; charset=utf-8",
		"licenses/identidade-visual-LICENSE.txt": "text/plain; charset=utf-8",
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		name, prefixed := strings.CutPrefix(r.URL.Path, "/assets/")
		contentType, allowed := assets[name]
		if !prefixed || !allowed {
			http.NotFound(w, r)
			return
		}
		body, err := files.ReadFile("static/" + name)
		if err != nil {
			http.Error(w, "internal server error", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", contentType)
		if r.Method == http.MethodGet {
			_, _ = w.Write(body)
		}
	})
}
