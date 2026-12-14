package localhttp

import (
	"bytes"
	"errors"
	"html/template"
	"net/http"
	"net/url"
	"strconv"

	"github.com/gleison/peculi/internal/app"
	"github.com/gleison/peculi/internal/domain"
)

type movementAuditPage struct {
	Audit     domain.MovementAudit
	Current   domain.Movement
	Version   int64
	Canceled  bool
	CSRF      string
	Message   string
	Submitted url.Values
}

var auditTemplate = template.Must(template.New("audit").Parse(`<!doctype html><html lang="pt-BR"><head><meta charset="utf-8"><title>Histórico da movimentação</title><link rel="stylesheet" href="/assets/app.css"></head><body><main>
<a href="/investimentos/{{.Audit.Original.InvestmentID}}">Voltar ao investimento</a><h1>Histórico da movimentação #{{.Audit.Original.ID}}</h1>
{{if .Message}}<p role="alert">{{.Message}}</p>{{end}}
<p>Origem: {{.Audit.Origin}}{{if or (eq .Audit.Origin "CSV") (eq .Audit.Origin "PROVIDER")}} (declarada, não verificada){{end}} · Criado em: {{if .Audit.CreatedAt}}{{.Audit.CreatedAt}}{{else}}desconhecido{{end}}</p>
<h2>Original</h2>{{template "fact" .Audit.Original}}
<details><summary>Mostrar campos originais de texto (podem conter dados sensíveis legados)</summary><p>Fonte: {{.Audit.Original.Source}} · ID externo: {{.Audit.Original.ExternalID}} · Observações: {{.Audit.Original.Notes}}</p></details>
<h2>Revisões</h2>{{if .Audit.Revisions}}<ol>{{range .Audit.Revisions}}<li>Revisão #{{.ID}} · {{.CreatedAt}} · {{.Origin}}{{if or (eq .Origin "CSV") (eq .Origin "PROVIDER")}} (declarada, não verificada){{end}} · {{.Action}} · {{if eq .Reason "OTHER"}}outro — detalhe não registrado{{else}}{{.Reason}}{{end}} · revisão anterior {{.PreviousRevisionID}}{{template "fact" .Movement}}</li>{{end}}</ol>{{else}}<p>Sem revisões.</p>{{end}}
{{if .Canceled}}<p>Movimentação cancelada. O histórico permanece preservado.</p>{{if .Submitted}}<h2>Proposta não aplicada</h2><p>A movimentação foi cancelada; esta proposta não pode ser aplicada. Copie os dados necessários antes de sair desta página.</p><dl>
<dt>Versão observada</dt><dd>{{.Submitted.Get "version"}}</dd><dt>Motivo</dt><dd>{{.Submitted.Get "reason"}}</dd><dt>Tipo</dt><dd>{{.Submitted.Get "type"}}</dd><dt>Data</dt><dd>{{.Submitted.Get "date"}}</dd><dt>Ordem</dt><dd>{{.Submitted.Get "order"}}</dd><dt>Quantidade</dt><dd>{{.Submitted.Get "quantity"}}</dd><dt>Preço unitário</dt><dd>{{.Submitted.Get "unit_price"}}</dd><dt>Bruto</dt><dd>{{.Submitted.Get "gross"}}</dd><dt>Moeda</dt><dd>{{.Submitted.Get "currency"}}</dd><dt>Taxas</dt><dd>{{.Submitted.Get "fees"}}</dd><dt>Imposto retido</dt><dd>{{.Submitted.Get "tax_withheld"}}</dd><dt>Negociação</dt><dd>{{.Submitted.Get "negotiation_date"}}</dd><dt>Liquidação</dt><dd>{{.Submitted.Get "settlement_date"}}</dd></dl>{{end}}{{else}}
<h2>Corrigir</h2><p>A alteração será rejeitada se invalidar uma venda posterior.</p>
{{if .Submitted}}<h3>Fato atual para comparação (versão {{.Version}})</h3>{{template "fact" .Current}}<p>A proposta abaixo mantém a versão {{.Submitted.Get "version"}} observada no envio.</p>{{end}}
<form method="post"><input type="hidden" name="csrf_token" value="{{.CSRF}}"><input type="hidden" name="version" value="{{if .Submitted}}{{.Submitted.Get "version"}}{{else}}{{.Version}}{{end}}"><input type="hidden" name="action" value="CORRECTION">
<label>Motivo <select name="reason"><option value="ENTRY_ERROR" {{if and .Submitted (eq (.Submitted.Get "reason") "ENTRY_ERROR")}}selected{{end}}>Erro de lançamento</option><option value="DUPLICATE" {{if and .Submitted (eq (.Submitted.Get "reason") "DUPLICATE")}}selected{{end}}>Duplicidade</option>{{if and .Submitted (ne (.Submitted.Get "reason") "ENTRY_ERROR") (ne (.Submitted.Get "reason") "DUPLICATE")}}<option selected value="{{.Submitted.Get "reason"}}">Motivo inválido: {{.Submitted.Get "reason"}}</option>{{end}}</select></label>
<label>Tipo <select name="type"><option value="COMPRA" {{if .Submitted}}{{if eq (.Submitted.Get "type") "COMPRA"}}selected{{end}}{{else}}{{if eq .Current.Type "COMPRA"}}selected{{end}}{{end}}>Compra</option><option value="VENDA" {{if .Submitted}}{{if eq (.Submitted.Get "type") "VENDA"}}selected{{end}}{{else}}{{if eq .Current.Type "VENDA"}}selected{{end}}{{end}}>Venda</option>{{if and .Submitted (ne (.Submitted.Get "type") "COMPRA") (ne (.Submitted.Get "type") "VENDA")}}<option selected value="{{.Submitted.Get "type"}}">Tipo inválido: {{.Submitted.Get "type"}}</option>{{end}}</select></label>
<label>Data <input name="date" value="{{if .Submitted}}{{.Submitted.Get "date"}}{{else}}{{.Current.EffectiveDate}}{{end}}" required></label><label>Ordem <input name="order" value="{{if .Submitted}}{{.Submitted.Get "order"}}{{else}}{{.Current.Order}}{{end}}" required></label>
<label>Quantidade <input name="quantity" value="{{if .Submitted}}{{.Submitted.Get "quantity"}}{{else}}{{.Current.Quantity}}{{end}}" required></label><label>Preço unitário <input name="unit_price" value="{{if .Submitted}}{{.Submitted.Get "unit_price"}}{{else}}{{if .Current.UnitPrice}}{{.Current.UnitPrice}}{{end}}{{end}}"></label>
<label>Bruto <input name="gross" value="{{if .Submitted}}{{.Submitted.Get "gross"}}{{else}}{{.Current.Gross}}{{end}}" required></label><label>Moeda <input name="currency" value="{{if .Submitted}}{{.Submitted.Get "currency"}}{{else}}{{.Current.Currency}}{{end}}" required></label>
<label>Taxas <input name="fees" value="{{if .Submitted}}{{.Submitted.Get "fees"}}{{else}}{{if .Current.Fees}}{{.Current.Fees}}{{end}}{{end}}"></label><label>Imposto retido <input name="tax_withheld" value="{{if .Submitted}}{{.Submitted.Get "tax_withheld"}}{{else}}{{if .Current.TaxWithheld}}{{.Current.TaxWithheld}}{{end}}{{end}}"></label>
<label>Negociação <input name="negotiation_date" value="{{if .Submitted}}{{.Submitted.Get "negotiation_date"}}{{else}}{{if .Current.NegotiationDate}}{{.Current.NegotiationDate}}{{end}}{{end}}"></label><label>Liquidação <input name="settlement_date" value="{{if .Submitted}}{{.Submitted.Get "settlement_date"}}{{else}}{{if .Current.SettlementDate}}{{.Current.SettlementDate}}{{end}}{{end}}"></label><button type="submit">Registrar correção</button>{{if and .Submitted (ne (.Submitted.Get "version") (printf "%d" .Version))}}<button type="submit" name="reapply_version" value="{{.Version}}">Confirmar proposta sobre a versão {{.Version}}</button>{{end}}</form>
<h2>Cancelar</h2><form method="post"><input type="hidden" name="csrf_token" value="{{.CSRF}}"><input type="hidden" name="version" value="{{.Version}}"><input type="hidden" name="action" value="CANCELLATION"><label>Motivo <select name="reason"><option value="ENTRY_ERROR">Erro de lançamento</option><option value="DUPLICATE">Duplicidade</option></select></label><button type="submit">Cancelar movimentação</button></form>{{end}}
</main></body></html>{{define "fact"}}<p>{{.Type}} · {{.EffectiveDate}} #{{.Order}} · quantidade {{.Quantity}} · bruto {{.Gross}} {{.Currency}}{{if .UnitPrice}} · preço {{.UnitPrice}}{{end}}{{if .Fees}} · taxas {{.Fees}}{{end}}{{if .TaxWithheld}} · imposto {{.TaxWithheld}}{{end}}{{if .NegotiationDate}} · negociação {{.NegotiationDate}}{{end}}{{if .SettlementDate}} · liquidação {{.SettlementDate}}{{end}}</p>{{end}}`))

var auditFields = map[string]bool{"csrf_token": true, "version": true, "action": true, "reason": true, "type": true, "date": true, "order": true, "quantity": true, "unit_price": true, "gross": true, "currency": true, "fees": true, "tax_withheld": true, "negotiation_date": true, "settlement_date": true, "reapply_version": true}

func serveMovementAudit(w http.ResponseWriter, r *http.Request, service app.MovementService, investmentText, movementText string) {
	investmentID, ok := pathID(investmentText)
	movementID, valid := pathID(movementText)
	if !ok || !valid {
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodPost {
		methodNotAllowed(w, "GET, HEAD, POST")
		return
	}
	audit, err := service.Audit(r.Context(), movementID)
	if errors.Is(err, app.ErrNotFound) || err == nil && audit.Original.InvestmentID != investmentID {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	data := movementAuditPage{Audit: audit, Current: audit.Original, CSRF: CSRFToken(r)}
	if len(audit.Revisions) > 0 {
		last := audit.Revisions[len(audit.Revisions)-1]
		data.Current = last.Movement
		data.Version = last.ID
		data.Canceled = last.Action == "CANCELLATION"
	}
	status := http.StatusOK
	if r.Method == http.MethodPost {
		values, err := readStrictForm(w, r, auditFields)
		if err != nil {
			return
		}
		version, err := strconv.ParseInt(values.Get("version"), 10, 64)
		if err != nil || version < 0 || strconv.FormatInt(version, 10) != values.Get("version") {
			http.Error(w, "invalid form", http.StatusBadRequest)
			return
		}
		if values.Has("reapply_version") {
			confirmed := values.Get("reapply_version")
			confirmedVersion, parseErr := strconv.ParseInt(confirmed, 10, 64)
			if values.Get("action") != "CORRECTION" || parseErr != nil || confirmedVersion < 0 || strconv.FormatInt(confirmedVersion, 10) != confirmed {
				http.Error(w, "invalid form", http.StatusBadRequest)
				return
			}
			version = confirmedVersion
		}
		revision := domain.MovementRevision{MovementID: movementID, PreviousRevisionID: version, Action: values.Get("action"), Reason: values.Get("reason"), Origin: "MANUAL"}
		if revision.Action == "CORRECTION" {
			data.Submitted = values
			v := url.Values{}
			for k, items := range values {
				v[k] = items
			}
			v.Set("source", audit.Original.Source)
			v.Set("external_id", audit.Original.ExternalID)
			v.Set("notes", audit.Original.Notes)
			candidate, message := movementFromForm(v, investmentID)
			candidate.ID = movementID
			revision.Movement = candidate
			if message != "" {
				data.Message = "Confira os dados da correção."
				status = http.StatusUnprocessableEntity
			}
		}
		if status == http.StatusOK {
			err = service.Revise(r.Context(), revision)
			switch {
			case err == nil:
				http.Redirect(w, r, r.URL.Path, http.StatusSeeOther)
				return
			case errors.Is(err, app.ErrShortPosition):
				data.Message = "A alteração invalidaria uma venda posterior. Nenhum dado foi alterado."
				status = http.StatusUnprocessableEntity
			case errors.Is(err, app.ErrInvalidMovement), errors.Is(err, app.ErrConflict):
				data.Message = "Correção inválida ou versão desatualizada. Nenhum dado foi alterado."
				status = http.StatusUnprocessableEntity
				if errors.Is(err, app.ErrConflict) {
					latest, auditErr := service.Audit(r.Context(), movementID)
					if auditErr != nil {
						http.Error(w, "internal server error", http.StatusInternalServerError)
						return
					}
					data.Audit, data.Current, data.Version, data.Canceled = latest, latest.Original, 0, false
					if len(latest.Revisions) > 0 {
						last := latest.Revisions[len(latest.Revisions)-1]
						data.Current, data.Version, data.Canceled = last.Movement, last.ID, last.Action == "CANCELLATION"
					}
				}
			default:
				http.Error(w, "internal server error", http.StatusInternalServerError)
				return
			}
		}
	}
	var body bytes.Buffer
	if err := auditTemplate.Execute(&body, data); err != nil {
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write(body.Bytes())
}
