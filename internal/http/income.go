package localhttp

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/gleison/peculi/internal/app"
	"github.com/gleison/peculi/internal/domain"
)

type incomePage struct {
	InvestmentID int64
	CSRF         string
	Values       url.Values
	Incomes      []domain.Income
	Audit        []domain.IncomeAudit
	Error        string
	Rows         []int
}

var incomeTemplate = template.Must(template.New("income").Funcs(incomeTemplateFuncs()).Parse(`{{define "page"}}<!doctype html><html lang="pt-BR"><head><meta charset="utf-8"><meta name="csrf-token" content="{{.CSRF}}"><meta name="htmx-config" content='{"allowEval":false,"allowScriptTags":false,"selfRequestsOnly":true,"includeIndicatorStyles":false,"historyRestoreAsHxRequest":false}'><title>Proventos</title><link rel="stylesheet" href="/assets/app.css"><script src="/assets/htmx-2.0.11.min.js" defer></script><script src="/assets/app.js" defer></script></head><body><button id="theme-toggle" type="button" hidden>Tema claro</button>{{template "content" .}}</body></html>{{end}}{{define "content"}}<main id="proventos-conteudo">
<a href="/investimentos/{{.InvestmentID}}">Voltar ao investimento</a><h1>Proventos e cupons</h1>
<p>Os recebimentos não alteram a posição e não criam saldo em dinheiro. Não há cálculo de crédito fiscal.</p>
<h2>Recebimentos efetivos</h2>{{if .Incomes}}<ul>{{$investment := .InvestmentID}}{{range .Incomes}}<li><a href="/investimentos/{{$investment}}/proventos/{{.ID}}">#{{.ID}} · histórico e vínculos</a> · {{.ReceiptDate}} #{{.Order}} · {{incomeNature .Nature}} · {{.Gross}} {{.Currency}}{{if .ClassificationPending}} · Classificação pendente{{end}}{{if .Fees}} · Taxas {{.Fees.Amount}} {{.Fees.Currency}}{{end}}<ul>{{range .Taxes}}<li>Imposto: {{.Country}} · {{.Currency}} · {{if .Amount}}{{.Amount}}{{else}}valor desconhecido{{end}} · {{if .PaymentDate}}{{.PaymentDate}}{{else}}data desconhecida{{end}} · {{.Nature}} · {{.DocumentReference}}{{if .Adjustment}} · Ajuste {{.Adjustment.Amount}} em {{.Adjustment.Date}} · {{.Adjustment.Description}} · {{.Adjustment.DocumentReference}}{{end}}</li>{{end}}</ul></li>{{end}}</ul>{{else}}<p>Nenhum recebimento registrado.</p>{{end}}
<h2>Histórico completo</h2><ul>{{$investment := .InvestmentID}}{{range .Audit}}<li><a href="/investimentos/{{$investment}}/proventos/{{.Original.ID}}">Provento #{{.Original.ID}} · histórico e vínculos</a></li>{{else}}<li>Sem registros.</li>{{end}}</ul>
<h2>Registrar recebimento</h2>{{if .Error}}<p role="alert">{{.Error}}</p>{{end}}
<form method="post" hx-post="/investimentos/{{.InvestmentID}}/proventos" hx-target="#proventos-conteudo" hx-swap="outerHTML"><input type="hidden" name="csrf_token" value="{{.CSRF}}"><input type="hidden" name="operation_id" value="{{.Values.Get "operation_id"}}">
<label>Natureza <select name="nature"><option value="{{.Values.Get "nature"}}">{{incomeNature (.Values.Get "nature")}}</option><option value="DIVIDENDO">Dividendo</option><option value="JUROS">Juros / cupom</option><option value="JCP">JCP</option><option value="DISTRIBUICAO_NAO_CLASSIFICADA">Distribuição não classificada</option></select></label>
<label>Moeda <input name="currency" value="{{.Values.Get "currency"}}" required></label><label>Bruto <input name="gross" value="{{.Values.Get "gross"}}" required></label><label>Data do recebimento <input name="receipt_date" value="{{.Values.Get "receipt_date"}}" required></label><label>Ordem no dia <input name="order" value="{{.Values.Get "order"}}" required></label><label>Taxas (vazio = desconhecido) <input name="fee_amount" value="{{.Values.Get "fee_amount"}}"></label><label>Moeda das taxas <input name="fee_currency" value="{{.Values.Get "fee_currency"}}"></label>
<p>Preencha apenas as retenções conhecidas. Valor vazio significa desconhecido; zero é explícito. Até 32 retenções podem ser informadas.</p>{{$v := .Values}}{{range .Rows}}<details><summary>Imposto {{.}}</summary><fieldset><legend>Imposto {{.}}</legend>{{range taxFields .}}<label>{{.Label}} <input name="{{.Name}}" value="{{$v.Get .Name}}"></label>{{end}}</fieldset></details>{{end}}<button type="submit">Registrar</button></form></main>{{end}}`))

func incomeTemplateFuncs() template.FuncMap {
	return template.FuncMap{"taxFields": incomeTaxFields, "incomeNature": incomeNatureLabel, "auditLabel": incomeAuditLabel}
}

func incomeNatureLabel(value any) string {
	switch fmt.Sprint(value) {
	case "DIVIDENDO":
		return "Dividendo"
	case "JUROS":
		return "Juros / cupom"
	case "JCP":
		return "JCP"
	case "DISTRIBUICAO_NAO_CLASSIFICADA":
		return "Distribuição não classificada"
	default:
		return "Selecione a natureza"
	}
}

func incomeAuditLabel(value string) string {
	switch value {
	case "CORRECTION":
		return "Correção"
	case "CANCELLATION":
		return "Cancelamento"
	case "REACTIVATION":
		return "Reativação"
	case "ENTRY_ERROR":
		return "Erro de lançamento"
	case "DUPLICATE":
		return "Duplicidade"
	case "MANUAL":
		return "Manual"
	default:
		return "Não informado"
	}
}

type incomeField struct{ Name, Label string }

func incomeTaxFields(index int) []incomeField {
	prefix := fmt.Sprintf("tax_%d_", index)
	return []incomeField{{prefix + "country", "País (código)"}, {prefix + "currency", "Moeda"}, {prefix + "amount", "Valor"}, {prefix + "date", "Data do pagamento ou retenção"}, {prefix + "nature", "Natureza"}, {prefix + "document", "Documento"}, {prefix + "adjustment_amount", "Valor da restituição ou ajuste"}, {prefix + "adjustment_date", "Data do ajuste"}, {prefix + "adjustment_description", "Descrição do ajuste"}, {prefix + "adjustment_document", "Documento do ajuste"}}
}

func incomeRoutes(next http.Handler, investments app.InvestmentService, incomes app.IncomeService) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/investimentos/"), "/")
		if strings.HasPrefix(r.URL.Path, "/investimentos/") && len(parts) == 2 && parts[1] == "proventos" {
			serveIncome(w, r, investments, incomes, parts[0])
			return
		}
		if strings.HasPrefix(r.URL.Path, "/investimentos/") && len(parts) == 3 && parts[1] == "proventos" {
			serveIncomeDetail(w, r, investments, incomes, parts[0], parts[2], false)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/investimentos/") && len(parts) == 4 && parts[1] == "proventos" && parts[3] == "revisao" {
			serveIncomeDetail(w, r, investments, incomes, parts[0], parts[2], true)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func serveIncome(w http.ResponseWriter, r *http.Request, investments app.InvestmentService, incomes app.IncomeService, rawID string) {
	if r.Method == http.MethodHead {
		w = headResponseWriter{w}
	}
	id, ok := pathID(rawID)
	if !ok {
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodPost {
		methodNotAllowed(w, "GET, HEAD, POST")
		return
	}
	_, err := investments.Get(r.Context(), id)
	if errors.Is(err, app.ErrNotFound) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		http.Error(w, "Erro interno", 500)
		return
	}
	data := incomePage{InvestmentID: id, CSRF: CSRFToken(r), Values: url.Values{}}
	for i := 0; i < domain.MaxIncomeTaxes; i++ {
		data.Rows = append(data.Rows, i)
	}
	status := http.StatusOK
	if r.Method == http.MethodPost {
		fields := map[string]bool{"csrf_token": true, "operation_id": true, "nature": true, "currency": true, "gross": true, "receipt_date": true, "order": true, "fee_amount": true, "fee_currency": true}
		for _, i := range data.Rows {
			for _, field := range incomeTaxFields(i) {
				fields[field.Name] = true
			}
		}
		values, err := readStrictForm(w, r, fields)
		if err != nil {
			return
		}
		data.Values = values
		normalized := url.Values{}
		for k, v := range values {
			normalized[k] = v
		}
		count := 0
		for _, i := range data.Rows {
			nonempty := false
			for _, field := range incomeTaxFields(i) {
				if values.Get(field.Name) != "" {
					nonempty = true
				}
			}
			if !nonempty {
				continue
			}
			for j, field := range incomeTaxFields(i) {
				normalized.Set(incomeTaxFields(count)[j].Name, values.Get(field.Name))
			}
			count++
		}
		normalized.Set("tax_count", strconv.Itoa(count))
		candidate, err := incomeFromForm(normalized, id)
		if err == nil {
			_, err = incomes.Create(r.Context(), candidate, values.Get("operation_id"))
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
		if errors.Is(err, app.ErrInvalidIncome) || errors.Is(err, domain.ErrInvalidIncome) || errors.Is(err, app.ErrConflict) {
			data.Error = "Confira os dados, a ordem e a identificação da operação. Nenhum dado foi alterado."
			status = http.StatusUnprocessableEntity
		} else if errors.Is(err, app.ErrNotFound) {
			http.NotFound(w, r)
			return
		} else {
			http.Error(w, "Não foi possível registrar o provento.", 500)
			return
		}
	} else {
		var token [16]byte
		if _, err := rand.Read(token[:]); err != nil {
			http.Error(w, "Erro interno", 500)
			return
		}
		data.Values.Set("operation_id", hex.EncodeToString(token[:]))
	}
	data.Audit, err = incomes.Audit(r.Context(), id)
	if err != nil {
		http.Error(w, "Erro interno", 500)
		return
	}
	data.Incomes, err = incomes.List(r.Context(), id)
	if err != nil {
		http.Error(w, "Erro interno", 500)
		return
	}
	var body bytes.Buffer
	view := "page"
	if r.Header.Get("HX-Request") == "true" && r.Header.Get("HX-History-Restore-Request") != "true" {
		view = "content"
	}
	if err := incomeTemplate.ExecuteTemplate(&body, view, data); err != nil {
		http.Error(w, "Erro interno", 500)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Add("Vary", "HX-Request, HX-History-Restore-Request")
	w.WriteHeader(status)
	_, _ = body.WriteTo(w)
}
