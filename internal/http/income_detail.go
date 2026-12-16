package localhttp

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"html/template"
	"net/http"
	"net/url"
	"strconv"

	"github.com/gleison/peculi/internal/app"
	"github.com/gleison/peculi/internal/domain"
)

type incomeDetailPage struct {
	InvestmentID        int64
	Audit               domain.IncomeAudit
	Links               []domain.ReinvestmentAudit
	CSRF                string
	OperationID         string
	Values              url.Values
	Error               string
	RevisionValues      url.Values
	RevisionError       string
	RevisionOperationID string
	PreviousRevisionID  int64
	Canceled            bool
	Rows                []int
}

var incomeDetailTemplate = template.Must(template.New("detail").Funcs(incomeTemplateFuncs()).Parse(`{{define "page"}}<!doctype html><html lang="pt-BR"><head><meta charset="utf-8"><meta name="csrf-token" content="{{.CSRF}}"><meta name="htmx-config" content='{"allowEval":false,"allowScriptTags":false,"selfRequestsOnly":true,"includeIndicatorStyles":false,"historyRestoreAsHxRequest":false}'><title>Histórico do provento</title><link rel="stylesheet" href="/assets/app.css"><script src="/assets/htmx-2.0.11.min.js" defer></script><script src="/assets/app.js" defer></script></head><body><button id="theme-toggle" type="button" hidden>Tema claro</button>{{template "content" .}}</body></html>{{end}}
{{define "snapshot"}}<p>{{.ReceiptDate}} #{{.Order}} · {{incomeNature .Nature}} · {{.Gross}} {{.Currency}}{{if .ClassificationPending}} · Classificação pendente{{end}}{{if .Fees}} · Taxas {{.Fees.Amount}} {{.Fees.Currency}}{{else}} · Taxas desconhecidas{{end}}</p><ul>{{range .Taxes}}<li>{{.Country}} · {{.Currency}} · {{if .Amount}}{{.Amount}}{{else}}valor desconhecido{{end}} · {{if .PaymentDate}}{{.PaymentDate}}{{else}}data desconhecida{{end}} · {{.Nature}} · {{.DocumentReference}}{{if .Adjustment}} · Ajuste {{.Adjustment.Amount}} em {{.Adjustment.Date}} · {{.Adjustment.Description}} · {{.Adjustment.DocumentReference}}{{end}}</li>{{end}}</ul>{{end}}
{{define "content"}}<main id="provento-detalhe"><a href="/investimentos/{{.InvestmentID}}/proventos">Voltar aos proventos</a><h1>Histórico do provento #{{.Audit.Original.ID}}</h1><h2>Registro original</h2><p>{{.Audit.CreatedAt}} · {{auditLabel .Audit.Origin}}</p>{{template "snapshot" .Audit.Original}}<h2>Revisões</h2>{{range .Audit.Revisions}}<section><h3>{{auditLabel .Action}} · {{auditLabel .Reason}}</h3><p>{{.CreatedAt}} · {{auditLabel .Origin}} · revisão #{{.ID}}</p>{{template "snapshot" .Income}}</section>{{else}}<p>Sem revisões.</p>{{end}}
{{if .Canceled}}<p>Provento cancelado.</p>{{else}}<h2>Corrigir ou cancelar provento</h2><p>A correção substitui todos os dados abaixo; o histórico é preservado.</p>{{if .RevisionError}}<p role="alert">{{.RevisionError}}</p>{{end}}
<form method="post" action="/investimentos/{{.InvestmentID}}/proventos/{{.Audit.Original.ID}}/revisao" hx-post="/investimentos/{{.InvestmentID}}/proventos/{{.Audit.Original.ID}}/revisao" hx-target="#provento-detalhe" hx-swap="outerHTML"><input type="hidden" name="csrf_token" value="{{.CSRF}}"><input type="hidden" name="operation_id" value="{{.RevisionOperationID}}"><input type="hidden" name="previous_revision_id" value="{{.RevisionValues.Get "previous_revision_id"}}">
<label>Ação <select name="action"><option value="CORRECTION" {{if eq (.RevisionValues.Get "action") "CORRECTION"}}selected{{end}}>Corrigir</option><option value="CANCELLATION" {{if eq (.RevisionValues.Get "action") "CANCELLATION"}}selected{{end}}>Cancelar</option></select></label><label>Motivo <select name="reason"><option value="ENTRY_ERROR" {{if eq (.RevisionValues.Get "reason") "ENTRY_ERROR"}}selected{{end}}>Erro de lançamento</option><option value="DUPLICATE" {{if eq (.RevisionValues.Get "reason") "DUPLICATE"}}selected{{end}}>Duplicidade</option></select></label>
<label>Natureza <select name="nature"><option value="{{.RevisionValues.Get "nature"}}">{{incomeNature (.RevisionValues.Get "nature")}}</option><option value="DIVIDENDO">Dividendo</option><option value="JUROS">Juros / cupom</option><option value="JCP">JCP</option><option value="DISTRIBUICAO_NAO_CLASSIFICADA">Distribuição não classificada</option></select></label>
<label>Moeda <input name="currency" value="{{.RevisionValues.Get "currency"}}"></label><label>Bruto <input name="gross" value="{{.RevisionValues.Get "gross"}}"></label><label>Data do recebimento <input name="receipt_date" value="{{.RevisionValues.Get "receipt_date"}}"></label><label>Ordem no dia <input name="order" value="{{.RevisionValues.Get "order"}}"></label><label>Taxas (vazio = desconhecido) <input name="fee_amount" value="{{.RevisionValues.Get "fee_amount"}}"></label><label>Moeda das taxas <input name="fee_currency" value="{{.RevisionValues.Get "fee_currency"}}"></label><p>Valor de imposto vazio é desconhecido; zero é explícito.</p>{{$v := .RevisionValues}}{{range .Rows}}<details><summary>Imposto {{.}}</summary><fieldset><legend>Imposto {{.}}</legend>{{range taxFields .}}<label>{{.Label}} <input name="{{.Name}}" value="{{$v.Get .Name}}"></label>{{end}}</fieldset></details>{{end}}<button>Confirmar revisão</button></form>{{end}}
<h2>Histórico de reinvestimentos</h2>{{range .Links}}<section><h3>Compra #{{.Link.PurchaseID}}</h3><p>Vínculo criado {{if .CreatedAt}}em {{.CreatedAt}}{{else}}em data não registrada{{end}} · {{auditLabel .Origin}}</p>{{range .Revisions}}<p>{{auditLabel .Action}} · {{auditLabel .Reason}} · {{.CreatedAt}} · {{auditLabel .Origin}}</p>{{end}}</section>{{else}}<p>Sem vínculos.</p>{{end}}
<h2>Associar ou desvincular compra</h2><p>A compra deve ter sido registrada separadamente. Nenhum saldo é criado.</p>{{if .Error}}<p role="alert">{{.Error}}</p>{{end}}<form method="post" action="/investimentos/{{.InvestmentID}}/proventos/{{.Audit.Original.ID}}" hx-post="/investimentos/{{.InvestmentID}}/proventos/{{.Audit.Original.ID}}" hx-target="#provento-detalhe" hx-swap="outerHTML"><input type="hidden" name="csrf_token" value="{{.CSRF}}"><input type="hidden" name="operation_id" value="{{.OperationID}}"><label>Identificação da compra <input name="purchase_id" value="{{.Values.Get "purchase_id"}}" required></label><label>Ação <select name="action"><option value="link" {{if eq (.Values.Get "action") "link"}}selected{{end}}>Associar</option><option value="unlink" {{if eq (.Values.Get "action") "unlink"}}selected{{end}}>Desvincular</option></select></label><label>Motivo da desvinculação <select name="reason"><option value="ENTRY_ERROR" {{if eq (.Values.Get "reason") "ENTRY_ERROR"}}selected{{end}}>Erro de lançamento</option><option value="DUPLICATE" {{if eq (.Values.Get "reason") "DUPLICATE"}}selected{{end}}>Duplicidade</option></select></label><button>Confirmar</button></form></main>{{end}}`))

func serveIncomeDetail(w http.ResponseWriter, r *http.Request, investments app.InvestmentService, incomes app.IncomeService, rawInvestment, rawIncome string, revisionRequest bool) {
	if r.Method == http.MethodHead {
		w = headResponseWriter{w}
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodPost {
		methodNotAllowed(w, "GET, HEAD, POST")
		return
	}
	investmentID, ok := pathID(rawInvestment)
	if !ok {
		http.NotFound(w, r)
		return
	}
	incomeID, ok := pathID(rawIncome)
	if !ok {
		http.NotFound(w, r)
		return
	}
	if _, err := investments.Get(r.Context(), investmentID); err != nil {
		if errors.Is(err, app.ErrNotFound) {
			http.NotFound(w, r)
		} else {
			http.Error(w, "Erro interno", 500)
		}
		return
	}
	audits, err := incomes.Audit(r.Context(), investmentID)
	if err != nil {
		http.Error(w, "Erro interno", 500)
		return
	}
	data := incomeDetailPage{InvestmentID: investmentID, CSRF: CSRFToken(r), Values: url.Values{}}
	found := false
	for _, item := range audits {
		if item.Original.ID == incomeID {
			data.Audit = item
			found = true
			break
		}
	}
	if !found {
		http.NotFound(w, r)
		return
	}
	current, canceled, err := domain.ReplayIncomeHistory(data.Audit.Original, data.Audit.Revisions)
	if err != nil {
		http.Error(w, "Erro interno", 500)
		return
	}
	data.Canceled = canceled
	for i := 0; i < domain.MaxIncomeTaxes; i++ {
		data.Rows = append(data.Rows, i)
	}
	if len(data.Audit.Revisions) > 0 {
		data.PreviousRevisionID = data.Audit.Revisions[len(data.Audit.Revisions)-1].ID
	}
	data.RevisionValues = incomeFormValues(current)
	data.RevisionValues.Set("previous_revision_id", strconv.FormatInt(data.PreviousRevisionID, 10))
	var revisionToken [16]byte
	if _, err = rand.Read(revisionToken[:]); err != nil {
		http.Error(w, "Erro interno", 500)
		return
	}
	data.RevisionOperationID = hex.EncodeToString(revisionToken[:])
	var linkToken [16]byte
	if _, err = rand.Read(linkToken[:]); err != nil {
		http.Error(w, "Erro interno", 500)
		return
	}
	data.OperationID = hex.EncodeToString(linkToken[:])
	status := http.StatusOK
	if revisionRequest && r.Method != http.MethodPost {
		methodNotAllowed(w, "POST")
		return
	}
	if revisionRequest {
		values, e := readStrictForm(w, r, incomeFormFields())
		if e != nil {
			return
		}
		data.RevisionValues = values
		data.RevisionOperationID = values.Get("operation_id")
		previous, e := strconv.ParseInt(values.Get("previous_revision_id"), 10, 64)
		if e != nil || previous < 0 || strconv.FormatInt(previous, 10) != values.Get("previous_revision_id") {
			err = app.ErrInvalidIncome
		} else {
			revision := domain.IncomeRevision{IncomeID: incomeID, PreviousRevisionID: previous, Action: values.Get("action"), Reason: values.Get("reason"), Origin: "MANUAL"}
			if revision.Action == "CORRECTION" {
				revision.Income, err = incomeFromForm(normalizedIncomeForm(values), investmentID)
				revision.Income.ID = incomeID
			}
			if err == nil {
				err = incomes.Revise(r.Context(), revision, data.RevisionOperationID)
			}
		}
		if err == nil {
			path := "/investimentos/" + rawInvestment + "/proventos/" + rawIncome
			if r.Header.Get("HX-Request") == "true" {
				w.Header().Set("HX-Redirect", path)
				w.WriteHeader(http.StatusOK)
			} else {
				http.Redirect(w, r, path, http.StatusSeeOther)
			}
			return
		}
		if errors.Is(err, app.ErrInvalidIncome) || errors.Is(err, domain.ErrInvalidIncome) || errors.Is(err, app.ErrConflict) || errors.Is(err, app.ErrNotFound) {
			status = http.StatusUnprocessableEntity
			data.RevisionError = "Confira os dados, a revisão e os vínculos. Nenhum dado foi alterado."
			// Keep failed submissions visible even if another request canceled the fact.
			data.Canceled = false
		} else {
			http.Error(w, "Não foi possível registrar a revisão.", 500)
			return
		}
	} else if r.Method == http.MethodPost {
		values, e := readStrictForm(w, r, map[string]bool{"csrf_token": true, "operation_id": true, "purchase_id": true, "action": true, "reason": true})
		if e != nil {
			return
		}
		data.Values = values
		data.OperationID = values.Get("operation_id")
		purchaseID, e := strconv.ParseInt(values.Get("purchase_id"), 10, 64)
		if e != nil || purchaseID <= 0 || strconv.FormatInt(purchaseID, 10) != values.Get("purchase_id") {
			err = app.ErrInvalidIncome
		} else {
			link := domain.Reinvestment{IncomeID: incomeID, PurchaseID: purchaseID}
			switch values.Get("action") {
			case "link":
				err = incomes.LinkReinvestment(r.Context(), link, data.OperationID)
			case "unlink":
				err = incomes.CancelReinvestment(r.Context(), link, values.Get("reason"), data.OperationID)
			default:
				err = app.ErrInvalidIncome
			}
		}
		if err == nil {
			if r.Header.Get("HX-Request") == "true" {
				w.Header().Set("HX-Redirect", r.URL.Path)
				w.WriteHeader(http.StatusOK)
			} else {
				http.Redirect(w, r, r.URL.Path, http.StatusSeeOther)
			}
			return
		}
		if errors.Is(err, app.ErrInvalidIncome) || errors.Is(err, app.ErrConflict) || errors.Is(err, app.ErrNotFound) {
			status = http.StatusUnprocessableEntity
			data.Error = "Confira a compra, a ação e a identificação da operação. Nenhum dado foi alterado."
		} else {
			http.Error(w, "Não foi possível registrar o vínculo.", 500)
			return
		}
	}
	data.Links, err = incomes.ReinvestmentAudit(r.Context(), incomeID)
	if err != nil {
		http.Error(w, "Erro interno", 500)
		return
	}
	var body bytes.Buffer
	view := "page"
	if r.Header.Get("HX-Request") == "true" && r.Header.Get("HX-History-Restore-Request") != "true" {
		view = "content"
	}
	if err = incomeDetailTemplate.ExecuteTemplate(&body, view, data); err != nil {
		http.Error(w, "Erro interno", 500)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Add("Vary", "HX-Request, HX-History-Restore-Request")
	w.WriteHeader(status)
	_, _ = body.WriteTo(w)
}
