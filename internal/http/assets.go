package localhttp

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/gleison/peculi/internal/app"
	"github.com/gleison/peculi/internal/domain"
	"github.com/gleison/peculi/web"
)

var investmentClasses = []string{"ACAO", "FII", "ETF", "STOCK", "REIT", "TESOURO", "CDB", "OUTROS"}
var cdbIndexers = []string{"CDI_PERCENT", "PREFIXADO_ANUAL", "IPCA_PLUS", "OUTRO_MANUAL"}
var cdbRateUnits = []string{"PERCENT_OF_CDI", "ANNUAL_PERCENT", "ANNUAL_SPREAD_PERCENT"}

func serveInvestments(w http.ResponseWriter, r *http.Request, page *web.Page, categories app.CategoryService, service app.InvestmentService, movementService app.MovementService) {
	fragment := r.Header.Get("HX-Request") == "true" && r.Header.Get("HX-History-Restore-Request") != "true"
	if categories == nil {
		investmentFailure(w, r, page, fragment, http.StatusInternalServerError)
		return
	}
	if r.URL.Path == "/investimentos" {
		switch r.Method {
		case http.MethodGet, http.MethodHead:
			data, err := investmentPage(r, categories, service)
			if err != nil {
				investmentFailure(w, r, page, fragment, http.StatusInternalServerError)
				return
			}
			data.Notice = notice(r.URL.Query().Get("notice"))
			data.LookupCode = domain.NormalizeCode(r.URL.Query().Get("code"))
			if data.LookupCode != "" {
				matches := data.Investments[:0]
				for _, item := range data.Investments {
					if item.Code == data.LookupCode {
						matches = append(matches, item)
					}
				}
				data.Investments = matches
			}
			class := r.URL.Query().Get("class")
			for _, allowed := range investmentClasses {
				if class == allowed {
					data.Form.Class = class
					data.Form.Method = string(domain.ValuationMANUAL)
					var token [16]byte
					if _, err := rand.Read(token[:]); err != nil {
						investmentFailure(w, r, page, fragment, http.StatusInternalServerError)
						return
					}
					data.Form.Code = "investment-" + hex.EncodeToString(token[:])
					data.Form.DraftVersion = 1
					break
				}
			}
			if identity := r.URL.Query().Get("draft"); identity != "" {
				drafts, ok := service.(app.FormDrafts)
				if !ok {
					http.NotFound(w, r)
					return
				}
				draft, err := drafts.LatestFormDraft(r.Context(), "investment", identity)
				if errors.Is(err, app.ErrNotFound) || errors.Is(err, app.ErrInvalidInvestment) {
					http.NotFound(w, r)
					return
				}
				if err != nil || json.Unmarshal([]byte(draft.Payload), &data.Form) != nil || data.Form.Code != "investment-"+identity {
					investmentFailure(w, r, page, fragment, http.StatusInternalServerError)
					return
				}
				data.Form.DraftVersion = draft.Version + 1
				data.Notice = "Rascunho recuperado. Confira os dados e o resultado antes de confirmar."
			}
			renderInvestmentPage(w, page, data, fragment, http.StatusOK)
		case http.MethodPost:
			form, err := readInvestmentForm(w, r)
			if err != nil {
				return
			}
			action := r.PostForm.Get("draft_action")
			if (action != "" && action != "save" && action != "change_class") || (action != "" && r.PostForm.Get("draft_version") == "") {
				http.Error(w, "invalid form", http.StatusBadRequest)
				return
			}
			if r.PostForm.Get("draft_version") != "" {
				if r.PostForm.Get("draft_action") == "change_class" {
					valid := false
					for _, class := range investmentClasses {
						if class == r.PostForm.Get("draft_class") {
							valid = true
							form.Class = class
							break
						}
					}
					if !valid {
						http.Error(w, "invalid form", http.StatusBadRequest)
						return
					}
				}
				version, err := strconv.ParseInt(r.PostForm.Get("draft_version"), 10, 64)
				identity := strings.TrimPrefix(form.Code, "investment-")
				drafts, ok := service.(app.FormDrafts)
				if err != nil || version <= 0 || !ok || form.Code != "investment-"+identity {
					http.Error(w, "invalid form", http.StatusBadRequest)
					return
				}
				payload, err := json.Marshal(form)
				if err != nil {
					investmentFailure(w, r, page, fragment, http.StatusInternalServerError)
					return
				}
				err = drafts.SaveFormDraft(r.Context(), app.FormDraft{Kind: "investment", Identity: identity, Version: version, Payload: string(payload)})
				if errors.Is(err, app.ErrConflict) {
					form.DraftVersion = version
					form.GeneralError = "Rascunho alterado em outra janela. Recupere a última versão antes de continuar."
					if fragment {
						w.Header().Set("X-Peculi-Draft-Conflict", "true")
					}
					showInvestmentFailure(w, r, page, categories, service, fragment, form, http.StatusConflict)
					return
				}
				if err != nil {
					investmentFailure(w, r, page, fragment, http.StatusInternalServerError)
					return
				}
				r = r.WithContext(app.WithDraftConfirmation(r.Context(), app.FormDraft{Kind: "investment", Identity: identity, Version: version, Payload: string(payload)}))
				form.DraftVersion = version + 1
				if r.PostForm.Get("draft_action") == "save" || r.PostForm.Get("draft_action") == "change_class" {
					target := "/investimentos?draft=" + identity
					if fragment {
						w.Header().Set("HX-Redirect", target)
						w.WriteHeader(http.StatusOK)
					} else {
						http.Redirect(w, r, target, http.StatusSeeOther)
					}
					return
				}
			}
			candidate, validation := investmentFromForm(form)
			if len(validation) != 0 {
				form.Errors = validation
				showInvestmentFailure(w, r, page, categories, service, fragment, form, http.StatusUnprocessableEntity)
				return
			}
			_, err = service.Create(r.Context(), candidate)
			if err == nil {
				if !fragment {
					http.Redirect(w, r, "/investimentos?notice=saved", http.StatusSeeOther)
					return
				}
				data, listErr := investmentPage(r, categories, service)
				if listErr != nil {
					investmentFailure(w, r, page, true, http.StatusInternalServerError)
					return
				}
				data.Notice = "Investimento salvo."
				renderInvestmentMutationPage(w, page, data, http.StatusOK)
				return
			}
			if errors.Is(err, app.ErrConflict) && r.PostForm.Get("draft_version") != "" {
				form.GeneralError = "Rascunho alterado ou já confirmado em outra janela. Consulte o resultado e recupere a última versão."
				if fragment {
					w.Header().Set("X-Peculi-Draft-Conflict", "true")
				}
				showInvestmentFailure(w, r, page, categories, service, fragment, form, http.StatusConflict)
				return
			}
			if errors.Is(err, app.ErrUnknownCreationCategory) {
				form.Errors = map[string]string{"code": "A categoria original deste investimento antigo é desconhecida; não é possível confirmar o reenvio. Consulte o investimento existente antes de prosseguir."}
			} else if errors.Is(err, app.ErrConflict) {
				form.Errors = map[string]string{"code": "Este código ou identidade já existe com outros dados."}
			} else if errors.Is(err, app.ErrInvalidInvestment) && form.Indexer == string(domain.IndexerOutroManual) && form.RateUnit != string(domain.RateUnitAnnualPercent) && form.RateUnit != string(domain.RateUnitAnnualSpreadPercent) {
				form.Errors = map[string]string{"contract": "Para um novo indexador customizado, escolha ANNUAL_PERCENT ou ANNUAL_SPREAD_PERCENT."}
			} else if errors.Is(err, app.ErrInvalidInvestment) || errors.Is(err, app.ErrArchivedCategory) || errors.Is(err, app.ErrNotFound) {
				form.GeneralError = "Confira os dados e escolha uma categoria ativa."
			} else {
				investmentFailure(w, r, page, fragment, http.StatusInternalServerError)
				return
			}
			showInvestmentFailure(w, r, page, categories, service, fragment, form, http.StatusUnprocessableEntity)
		default:
			methodNotAllowed(w, "GET, HEAD, POST")
		}
		return
	}
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/investimentos/"), "/")
	if len(parts) == 3 && parts[1] == "movimentacoes" && movementService != nil {
		serveMovementAudit(w, r, movementService, parts[0], parts[2])
		return
	}
	if len(parts) == 2 && parts[0] != "" && parts[1] == "movimentacoes" {
		if movementService == nil || r.Method != http.MethodPost {
			methodNotAllowed(w, "POST")
			return
		}
		id, ok := pathID(parts[0])
		if !ok {
			http.NotFound(w, r)
			return
		}
		values, err := readStrictForm(w, r, movementFields)
		if err != nil {
			return
		}
		token := values.Get("external_id")
		decoded, tokenErr := hex.DecodeString(token)
		if tokenErr != nil || len(decoded) != 16 || hex.EncodeToString(decoded) != token {
			http.Error(w, "invalid form", http.StatusBadRequest)
			return
		}
		action := values.Get("draft_action")
		if (action != "" && action != "save") || (action != "" && values.Get("draft_version") == "") {
			http.Error(w, "invalid form", http.StatusBadRequest)
			return
		}
		if values.Get("draft_version") != "" {
			version, parseErr := strconv.ParseInt(values.Get("draft_version"), 10, 64)
			drafts, ok := service.(app.FormDrafts)
			if parseErr != nil || version <= 0 || !ok {
				http.Error(w, "invalid form", http.StatusBadRequest)
				return
			}
			savedValues := url.Values{}
			for key, item := range values {
				if key != "csrf_token" && key != "draft_version" && key != "draft_action" {
					savedValues[key] = item
				}
			}
			payload, err := json.Marshal(movementDraft{InvestmentID: id, Values: savedValues})
			if err != nil {
				investmentFailure(w, r, page, fragment, http.StatusInternalServerError)
				return
			}
			err = drafts.SaveFormDraft(r.Context(), app.FormDraft{Kind: "movement", Identity: token, Version: version, Payload: string(payload)})
			if errors.Is(err, app.ErrConflict) {
				if fragment {
					w.Header().Set("X-Peculi-Draft-Conflict", "true")
				}
				renderMovementFailure(w, r, page, categories, service, movementService, id, values, "Rascunho alterado em outra janela. Recupere a última versão antes de continuar.", http.StatusConflict)
				return
			}
			if err != nil {
				investmentFailure(w, r, page, fragment, http.StatusInternalServerError)
				return
			}
			r = r.WithContext(app.WithDraftConfirmation(r.Context(), app.FormDraft{Kind: "movement", Identity: token, Version: version, Payload: string(payload)}))
			values.Set("draft_version", strconv.FormatInt(version+1, 10))
			if values.Get("draft_action") == "save" {
				target := "/investimentos/" + strconv.FormatInt(id, 10) + "?movement_draft=" + token
				if fragment {
					w.Header().Set("HX-Redirect", target)
					w.WriteHeader(http.StatusOK)
				} else {
					http.Redirect(w, r, target, http.StatusSeeOther)
				}
				return
			}
		}
		values.Set("source", "manual")
		candidate, validation := movementFromForm(values, id)
		if validation != "" {
			renderMovementFailure(w, r, page, categories, service, movementService, id, values, validation, http.StatusUnprocessableEntity)
			return
		}
		if _, err = movementService.Create(r.Context(), candidate); err != nil {
			if errors.Is(err, app.ErrConflict) && values.Get("draft_version") != "" {
				if fragment {
					w.Header().Set("X-Peculi-Draft-Conflict", "true")
				}
				renderMovementFailure(w, r, page, categories, service, movementService, id, values, "Rascunho alterado ou já confirmado em outra janela. Consulte o histórico e recupere a última versão.", http.StatusConflict)
				return
			}
			if errors.Is(err, app.ErrShortPosition) || errors.Is(err, app.ErrInvalidMovement) || errors.Is(err, app.ErrConflict) {
				renderMovementFailure(w, r, page, categories, service, movementService, id, values, "movimentação inválida ou já registrada", http.StatusUnprocessableEntity)
				return
			}
			if errors.Is(err, app.ErrNotFound) {
				http.NotFound(w, r)
				return
			}
			investmentFailure(w, r, page, fragment, http.StatusInternalServerError)
			return
		}
		if fragment {
			r.URL.Path = "/investimentos/" + strconv.FormatInt(id, 10)
			r.Method = http.MethodGet
			serveInvestments(w, r, page, categories, service, movementService)
			return
		}
		http.Redirect(w, r, "/investimentos/"+strconv.FormatInt(id, 10)+"?notice=saved", http.StatusSeeOther)
		return
	}
	if len(parts) == 2 && parts[0] != "" && parts[1] == "termos-cdb" {
		serveCDBRevision(w, r, page, categories, service, movementService, parts[0])
		return
	}
	if len(parts) == 2 && parts[0] != "" && parts[1] == "categoria-original" {
		serveCreationCategory(w, r, page, categories, service, movementService, parts[0])
		return
	}
	if len(parts) == 1 && parts[0] != "" {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			methodNotAllowed(w, "GET, HEAD")
			return
		}
		id, ok := pathID(parts[0])
		if !ok {
			http.NotFound(w, r)
			return
		}
		item, err := service.Get(r.Context(), id)
		if errors.Is(err, app.ErrNotFound) {
			http.NotFound(w, r)
			return
		}
		if err != nil {
			investmentFailure(w, r, page, fragment, http.StatusInternalServerError)
			return
		}
		data, err := investmentPage(r, categories, service)
		if err != nil {
			investmentFailure(w, r, page, fragment, http.StatusInternalServerError)
			return
		}
		view, err := detailedInvestmentView(r, service, movementService, item, data.Categories)
		if err != nil {
			investmentFailure(w, r, page, fragment, http.StatusInternalServerError)
			return
		}
		data.Current = &view
		renderInvestmentPage(w, page, data, fragment, http.StatusOK)
		return
	}
	if len(parts) == 2 && parts[0] != "" && parts[1] == "categoria" {
		if r.Method != http.MethodPost {
			methodNotAllowed(w, "POST")
			return
		}
		id, ok := pathID(parts[0])
		if !ok {
			http.NotFound(w, r)
			return
		}
		values, err := readStrictForm(w, r, map[string]bool{"category_id": true, "csrf_token": true})
		if err != nil {
			return
		}
		categoryID, ok := positiveID(values.Get("category_id"))
		if !ok {
			showReassignFailure(w, r, page, categories, service, movementService, fragment, id, "Escolha uma categoria ativa.", http.StatusUnprocessableEntity)
			return
		}
		_, err = service.ChangeCategory(r.Context(), id, categoryID)
		if errors.Is(err, app.ErrNotFound) {
			if _, investmentErr := service.Get(r.Context(), id); errors.Is(investmentErr, app.ErrNotFound) {
				http.NotFound(w, r)
				return
			}
			showReassignFailure(w, r, page, categories, service, movementService, fragment, id, "A categoria informada não existe. Nenhum dado foi alterado.", http.StatusUnprocessableEntity)
			return
		}
		if errors.Is(err, app.ErrArchivedCategory) || errors.Is(err, app.ErrInvalidInvestment) || errors.Is(err, app.ErrConflict) {
			showReassignFailure(w, r, page, categories, service, movementService, fragment, id, "A categoria não está ativa ou a alteração conflitou. Nenhum dado foi alterado.", http.StatusUnprocessableEntity)
			return
		}
		if err != nil {
			investmentFailure(w, r, page, fragment, http.StatusInternalServerError)
			return
		}
		if !fragment {
			http.Redirect(w, r, "/investimentos/"+strconv.FormatInt(id, 10)+"?notice=saved", http.StatusSeeOther)
			return
		}
		data, err := investmentPage(r, categories, service)
		if err != nil {
			investmentFailure(w, r, page, true, http.StatusInternalServerError)
			return
		}
		item, err := service.Get(r.Context(), id)
		if err != nil {
			investmentFailure(w, r, page, true, http.StatusInternalServerError)
			return
		}
		view, err := detailedInvestmentView(r, service, movementService, item, data.Categories)
		if err != nil {
			investmentFailure(w, r, page, true, http.StatusInternalServerError)
			return
		}
		data.Current = &view
		data.Notice = "Categoria atualizada."
		renderInvestmentMutationPage(w, page, data, http.StatusOK)
		return
	}
	http.NotFound(w, r)
}

func pathID(text string) (int64, bool) {
	id, err := strconv.ParseInt(text, 10, 64)
	return id, err == nil && id > 0 && strconv.FormatInt(id, 10) == text
}
func positiveID(text string) (int64, bool) { return pathID(text) }
func methodNotAllowed(w http.ResponseWriter, allow string) {
	w.Header().Set("Allow", allow)
	http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
}

func readStrictForm(w http.ResponseWriter, r *http.Request, allowed map[string]bool) (url.Values, error) {
	media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || media != "application/x-www-form-urlencoded" {
		http.Error(w, "unsupported media type", http.StatusUnsupportedMediaType)
		return nil, errors.New("unsupported form")
	}
	if r.PostForm == nil {
		if err := parseBodyForm(r); err != nil {
			var large *http.MaxBytesError
			if errors.As(err, &large) {
				http.Error(w, "request body too large", http.StatusRequestEntityTooLarge)
			} else {
				http.Error(w, "invalid form", http.StatusBadRequest)
			}
			return nil, err
		}
	}
	for key, items := range r.PostForm {
		if !allowed[key] || len(items) != 1 {
			http.Error(w, "invalid form", http.StatusBadRequest)
			return nil, errors.New("invalid fields")
		}
	}
	return r.PostForm, nil
}

type movementDraft struct {
	InvestmentID int64
	Values       url.Values
}

var movementFields = map[string]bool{"draft_version": true, "draft_action": true, "external_id": true, "type": true, "date": true, "order": true, "quantity": true, "unit_price": true, "gross": true, "currency": true, "fees": true, "tax_withheld": true, "negotiation_date": true, "settlement_date": true, "notes": true, "csrf_token": true}

func movementFromForm(v url.Values, investmentID int64) (domain.Movement, string) {
	date, err := domain.ParseCivilDate(v.Get("date"))
	if err != nil {
		return domain.Movement{}, "data civil inválida"
	}
	order, err := strconv.ParseInt(v.Get("order"), 10, 64)
	if err != nil || order <= 0 {
		return domain.Movement{}, "ordem inválida"
	}
	q, err := domain.ParseQuantity(v.Get("quantity"))
	if err != nil {
		return domain.Movement{}, "quantidade inválida"
	}
	gross, err := domain.ParseMoney(v.Get("gross"))
	if err != nil {
		return domain.Movement{}, "bruto inválido"
	}
	m := domain.Movement{InvestmentID: investmentID, Source: v.Get("source"), ExternalID: v.Get("external_id"), Type: domain.MovementType(v.Get("type")), EffectiveDate: date, Order: order, Quantity: q, Gross: gross, Currency: domain.Currency(v.Get("currency")), Notes: v.Get("notes")}
	if v.Get("unit_price") != "" {
		p, e := domain.ParsePrice(v.Get("unit_price"))
		if e != nil {
			return domain.Movement{}, "preço inválido"
		}
		m.UnitPrice = &p
	}
	if v.Get("fees") != "" {
		f, e := domain.ParseMoney(v.Get("fees"))
		if e != nil {
			return domain.Movement{}, "taxas inválidas"
		}
		m.Fees = &f
	}
	if v.Get("tax_withheld") != "" {
		tax, e := domain.ParseMoney(v.Get("tax_withheld"))
		if e != nil {
			return domain.Movement{}, "imposto retido inválido"
		}
		m.TaxWithheld = &tax
	}
	if value := v.Get("negotiation_date"); value != "" {
		d, e := domain.ParseCivilDate(value)
		if e != nil {
			return domain.Movement{}, "data de negociação inválida"
		}
		m.NegotiationDate = &d
	}
	if value := v.Get("settlement_date"); value != "" {
		d, e := domain.ParseCivilDate(value)
		if e != nil {
			return domain.Movement{}, "data de liquidação inválida"
		}
		m.SettlementDate = &d
	}
	return m, ""
}

var investmentFields = map[string]bool{"draft_version": true, "draft_action": true, "draft_class": true, "code": true, "class": true, "name": true, "currency": true, "location_country": true, "issuer_country": true, "exchange": true, "symbol": true, "cnpj": true, "identifier_scheme": true, "identifier_value": true, "treasury_type": true, "treasury_maturity": true, "category_id": true, "method": true, "issuer": true, "contracted_on": true, "maturity": true, "indexer": true, "rate": true, "rate_unit": true, "convention": true, "custom_indexer": true, "csrf_token": true}

func readInvestmentForm(w http.ResponseWriter, r *http.Request) (web.InvestmentFormView, error) {
	v, err := readStrictForm(w, r, investmentFields)
	if err != nil {
		return web.InvestmentFormView{}, err
	}
	return web.InvestmentFormView{Code: v.Get("code"), Class: v.Get("class"), Name: v.Get("name"), Currency: v.Get("currency"), LocationCountry: v.Get("location_country"), IssuerCountry: v.Get("issuer_country"), Exchange: v.Get("exchange"), Symbol: v.Get("symbol"), CNPJ: v.Get("cnpj"), IdentifierScheme: v.Get("identifier_scheme"), IdentifierValue: v.Get("identifier_value"), TreasuryType: v.Get("treasury_type"), TreasuryMaturity: v.Get("treasury_maturity"), CategoryID: v.Get("category_id"), Method: v.Get("method"), Issuer: v.Get("issuer"), ContractedOn: v.Get("contracted_on"), Maturity: v.Get("maturity"), Indexer: v.Get("indexer"), Rate: v.Get("rate"), RateUnit: v.Get("rate_unit"), Convention: v.Get("convention"), CustomIndexer: v.Get("custom_indexer")}, nil
}

func investmentFromForm(f web.InvestmentFormView) (domain.Investment, map[string]string) {
	e := map[string]string{}
	categoryID, ok := positiveID(f.CategoryID)
	if !ok {
		e["category_id"] = "Escolha uma categoria ativa."
	}
	asset := domain.Asset{Class: domain.AssetClass(f.Class), Name: f.Name, Currency: domain.Currency(f.Currency), LocationCountry: f.LocationCountry, IssuerCountry: f.IssuerCountry, Exchange: f.Exchange, Symbol: f.Symbol, CNPJ: f.CNPJ, TreasuryType: f.TreasuryType, TreasuryMaturity: domain.CivilDate(f.TreasuryMaturity)}
	if f.IdentifierScheme != "" || f.IdentifierValue != "" {
		if f.IdentifierScheme == "" || f.IdentifierValue == "" {
			e["identifier_value"] = "Informe esquema e valor do identificador."
		} else {
			asset.Identifiers = []domain.ExternalIdentifier{{Scheme: f.IdentifierScheme, Value: f.IdentifierValue}}
		}
	}
	item := domain.Investment{Code: f.Code, Asset: asset, CategoryID: categoryID, Method: domain.ValuationMethod(f.Method), State: domain.InvestmentOpen}
	hasCDBConditions := f.Issuer != "" || f.ContractedOn != "" || f.Maturity != "" || f.Indexer != "" || f.Rate != "" || f.RateUnit != "" || f.Convention != "" || f.CustomIndexer != ""
	if f.Class == string(domain.AssetTESOURO) || f.Class == string(domain.AssetCDB) && hasCDBConditions {
		maturity := f.Maturity
		if f.Class == string(domain.AssetTESOURO) {
			maturity = f.TreasuryMaturity
		}
		item.Contract = &domain.Contract{Kind: domain.AssetClass(f.Class), Issuer: f.Issuer, ContractedOn: domain.CivilDate(f.ContractedOn), Maturity: domain.CivilDate(maturity), Indexer: domain.CDBIndexer(f.Indexer), Rate: domain.Rate(f.Rate), RateUnit: domain.RateUnit(f.RateUnit), Convention: f.Convention, CustomIndexer: f.CustomIndexer, TreasuryType: f.TreasuryType}
	}
	if f.Class != string(domain.AssetCDB) && (f.Issuer != "" || f.ContractedOn != "" || f.Maturity != "" || f.Indexer != "" || f.Rate != "" || f.RateUnit != "" || f.Convention != "" || f.CustomIndexer != "") {
		e["contract"] = "Os campos de contrato CDB não são compatíveis com esta classe."
	}
	if f.CNPJ != "" {
		probe := domain.Asset{Class: domain.AssetOUTROS, Name: "validação", Currency: domain.BRL, CNPJ: f.CNPJ}
		if probe.Validate() != nil {
			e["cnpj"] = "Informe um CNPJ válido com 14 dígitos."
		}
	}
	if f.Class == string(domain.AssetCDB) {
		for field, value := range map[string]string{"contracted_on": f.ContractedOn, "maturity": f.Maturity} {
			if value != "" {
				if _, err := domain.ParseCivilDate(value); err != nil {
					e[field] = "Informe uma data válida."
				}
			}
		}
		if f.ContractedOn != "" && f.Maturity != "" && e["contracted_on"] == "" && e["maturity"] == "" && f.Maturity < f.ContractedOn {
			e["maturity"] = "O vencimento não pode ser anterior à contratação."
		}
		if item.Contract != nil && item.Contract.Validate(domain.AssetCDB) != nil && (item.Method != domain.ValuationMANUAL || item.Contract.ValidatePartialCDB() != nil) {
			e["contract"] = "Confira emissor, datas, indexador, taxa, unidade e condições do contrato CDB."
		}
	}
	if item.Validate() != nil {
		e["general"] = "Confira os dados do instrumento, a moeda e o método de avaliação. Países devem usar códigos ISO de duas letras; bolsa e símbolo devem ser informados juntos."
	}
	return item, e
}

func investmentPage(r *http.Request, categories app.CategoryService, service app.InvestmentService) (web.InvestmentPageData, error) {
	items, err := service.List(r.Context())
	if err != nil {
		return web.InvestmentPageData{}, err
	}
	cats, err := categories.List(r.Context())
	if err != nil {
		return web.InvestmentPageData{}, err
	}
	d := web.InvestmentPageData{CSRFToken: CSRFToken(r), Classes: investmentClasses, Indexers: cdbIndexers, RateUnits: cdbRateUnits}
	if diagnostic, ok := service.(app.LegacyCDBRateDiagnostic); ok {
		d.LegacyCDBRatesWithNUL, err = diagnostic.LegacyCDBRatesWithNUL(r.Context())
		if err != nil {
			return web.InvestmentPageData{}, err
		}
	}
	if drafts, ok := service.(app.FormDrafts); ok {
		items, err := drafts.ListFormDrafts(r.Context(), "investment")
		if err != nil && !errors.Is(err, app.ErrDraftsUnsupported) {
			return web.InvestmentPageData{}, err
		}
		for _, draft := range items {
			var form web.InvestmentFormView
			if json.Unmarshal([]byte(draft.Payload), &form) != nil {
				return web.InvestmentPageData{}, app.ErrStorage
			}
			d.InvestmentDrafts = append(d.InvestmentDrafts, web.InvestmentDraftView{Identity: draft.Identity, Name: form.Name, Class: form.Class, RecordedAt: draft.RecordedAt})
		}
	}
	for _, c := range cats {
		d.Categories = append(d.Categories, web.CategoryView{ID: c.ID, Code: c.Code, Name: c.Name, Archived: c.Archived})
	}
	for _, i := range items {
		d.Investments = append(d.Investments, investmentView(i, d.Categories))
	}
	return d, nil
}
func populateMovementView(r *http.Request, service app.MovementService, id int64, view *web.InvestmentView) error {
	var submission [16]byte
	if _, err := rand.Read(submission[:]); err != nil {
		return err
	}
	view.MovementForm.ExternalID = hex.EncodeToString(submission[:])
	view.MovementForm.DraftVersion = 1
	position, err := service.Position(r.Context(), id)
	if err != nil {
		return err
	}
	movements, err := service.List(r.Context(), id)
	if err != nil {
		return err
	}
	audit, err := service.ListAudit(r.Context(), id)
	if err != nil {
		return err
	}
	for _, entry := range audit {
		view.AuditMovements = append(view.AuditMovements, web.MovementAuditView{ID: entry.ID, Canceled: entry.Canceled})
	}
	view.PositionQuantity = position.Quantity.String()
	view.PositionCost = position.Cost.String()
	for _, movement := range movements {
		item := web.MovementView{ID: movement.ID, Source: movement.Source, ExternalID: movement.ExternalID, Type: string(movement.Type), EffectiveDate: string(movement.EffectiveDate), Order: movement.Order, Quantity: string(movement.Quantity), Gross: string(movement.Gross), Currency: string(movement.Currency), Notes: movement.Notes}
		if movement.UnitPrice != nil {
			item.UnitPrice = string(*movement.UnitPrice)
		}
		if movement.Fees != nil {
			item.Fees = string(*movement.Fees)
		}
		if movement.TaxWithheld != nil {
			item.TaxWithheld = string(*movement.TaxWithheld)
		}
		if movement.NegotiationDate != nil {
			item.NegotiationDate = string(*movement.NegotiationDate)
		}
		if movement.SettlementDate != nil {
			item.SettlementDate = string(*movement.SettlementDate)
		}
		view.Movements = append(view.Movements, item)
	}
	return nil
}

func renderMovementFailure(w http.ResponseWriter, r *http.Request, page *web.Page, categories app.CategoryService, investments app.InvestmentService, movements app.MovementService, id int64, values url.Values, message string, status int) {
	item, err := investments.Get(r.Context(), id)
	if err != nil {
		investmentFailure(w, r, page, false, http.StatusInternalServerError)
		return
	}
	data, err := investmentPage(r, categories, investments)
	if err != nil {
		investmentFailure(w, r, page, false, http.StatusInternalServerError)
		return
	}
	view, err := detailedInvestmentView(r, investments, movements, item, data.Categories)
	if err != nil {
		investmentFailure(w, r, page, false, http.StatusInternalServerError)
		return
	}
	view.MovementError = message
	view.MovementForm = movementFormView(values)
	data.Current = &view
	fragment := r.Header.Get("HX-Request") == "true" && r.Header.Get("HX-History-Restore-Request") != "true"
	if fragment {
		renderInvestmentMutationPage(w, page, data, status)
		return
	}
	renderInvestmentPage(w, page, data, false, status)
}

func movementFormView(v url.Values) web.MovementFormView {
	version, _ := strconv.ParseInt(v.Get("draft_version"), 10, 64)
	return web.MovementFormView{DraftVersion: version, Source: v.Get("source"), ExternalID: v.Get("external_id"), Type: v.Get("type"), EffectiveDate: v.Get("date"), Order: v.Get("order"), Quantity: v.Get("quantity"), UnitPrice: v.Get("unit_price"), Gross: v.Get("gross"), Currency: v.Get("currency"), Fees: v.Get("fees"), TaxWithheld: v.Get("tax_withheld"), NegotiationDate: v.Get("negotiation_date"), SettlementDate: v.Get("settlement_date"), Notes: v.Get("notes")}
}

func supportsQuantityMovements(class domain.AssetClass) bool {
	switch class {
	case domain.AssetACAO, domain.AssetFII, domain.AssetETF, domain.AssetSTOCK, domain.AssetREIT, domain.AssetTESOURO:
		return true
	default:
		return false
	}
}

func detailedInvestmentView(r *http.Request, service app.InvestmentService, movements app.MovementService, item domain.Investment, categories []web.CategoryView) (web.InvestmentView, error) {
	view := investmentView(item, categories)
	if movements != nil && supportsQuantityMovements(item.Asset.Class) {
		if err := populateMovementView(r, movements, item.ID, &view); err != nil {
			return view, err
		}
	}
	if drafts, ok := service.(app.FormDrafts); ok && movements != nil && supportsQuantityMovements(item.Asset.Class) {
		entries, err := drafts.ListFormDrafts(r.Context(), "movement")
		if err != nil && !errors.Is(err, app.ErrDraftsUnsupported) {
			return view, err
		}
		for _, entry := range entries {
			var proposal movementDraft
			if json.Unmarshal([]byte(entry.Payload), &proposal) != nil {
				return view, app.ErrStorage
			}
			if proposal.InvestmentID == item.ID {
				view.MovementDrafts = append(view.MovementDrafts, web.MovementDraftView{Identity: entry.Identity, RecordedAt: entry.RecordedAt})
			}
		}
		if identity := r.URL.Query().Get("movement_draft"); identity != "" {
			entry, err := drafts.LatestFormDraft(r.Context(), "movement", identity)
			if err != nil {
				return view, err
			}
			var proposal movementDraft
			if json.Unmarshal([]byte(entry.Payload), &proposal) != nil || proposal.InvestmentID != item.ID || proposal.Values.Get("external_id") != identity {
				return view, app.ErrInvalidInvestment
			}
			view.MovementForm = movementFormView(proposal.Values)
			view.MovementForm.DraftVersion = entry.Version + 1
		}
	}
	if revisions, ok := service.(app.ManualCDBRevisionService); ok && item.Asset.Class == domain.AssetCDB && item.Method == domain.ValuationMANUAL && (item.Contract == nil || item.Contract.ID == 0) {
		history, err := revisions.ManualCDBRevisionHistory(r.Context(), item.ID)
		if err != nil {
			return view, err
		}
		cdb := &web.CDBRevisionView{NextVersion: 1}
		if view.Contract != nil {
			cdb.Terms = *view.Contract
			if strings.ContainsRune(cdb.Terms.Rate, 0) {
				cdb.OriginalInvalid = true
				cdb.Terms.Rate = ""
				view.Contract.Rate = "[inválida: contém NUL]"
			}
		}
		for _, entry := range history {
			terms := contractView(entry.Terms)
			cdb.Entries = append(cdb.Entries, web.CDBRevisionEntryView{Version: entry.Version, Terms: terms, Reason: entry.Reason, Origin: entry.Origin, RecordedAt: entry.RecordedAt})
			cdb.Terms, cdb.NextVersion = terms, entry.Version+1
		}
		view.CDBRevision = cdb
	}
	if reconciliation, ok := service.(app.CreationCategoryService); ok {
		history, err := reconciliation.CreationCategoryHistory(r.Context(), item.ID)
		if err != nil {
			return view, err
		}
		categoryView := &web.CreationCategoryView{Unknown: history.Unknown, OriginalCategoryID: history.OriginalCategoryID}
		for _, entry := range history.Entries {
			categoryView.Entries = append(categoryView.Entries, web.CreationCategoryEntryView{Version: entry.Version, CategoryID: entry.CategoryID, Evidence: entry.Evidence, RecordedAt: entry.RecordedAt})
			categoryView.NextVersion = entry.Version + 1
		}
		view.CreationCategory = categoryView
	}
	return view, nil
}

func contractView(c domain.Contract) web.ContractView {
	return web.ContractView{Issuer: c.Issuer, ContractedOn: string(c.ContractedOn), Maturity: string(c.Maturity), Indexer: string(c.Indexer), Rate: string(c.Rate), RateUnit: string(c.RateUnit), Convention: c.Convention, CustomIndexer: c.CustomIndexer}
}

func investmentView(i domain.Investment, cats []web.CategoryView) web.InvestmentView {
	v := web.InvestmentView{ID: i.ID, Code: i.Code, Class: string(i.Asset.Class), Name: i.Asset.Name, Currency: string(i.Asset.Currency), LocationCountry: i.Asset.LocationCountry, IssuerCountry: i.Asset.IssuerCountry, Exchange: i.Asset.Exchange, Symbol: i.Asset.Symbol, CNPJ: i.Asset.CNPJ, TreasuryType: i.Asset.TreasuryType, TreasuryMaturity: string(i.Asset.TreasuryMaturity), CategoryID: i.CategoryID, Method: string(i.Method)}
	for _, identifier := range i.Asset.Identifiers {
		v.Identifiers = strings.TrimSpace(v.Identifiers + " · " + identifier.Scheme + ": " + identifier.Value)
	}
	for _, c := range cats {
		if c.ID == i.CategoryID {
			v.Category = c.Name
			if c.Archived {
				v.Category += " (arquivada)"
			}
		}
	}
	if i.Contract != nil {
		c := i.Contract
		v.Contract = &web.ContractView{Issuer: c.Issuer, ContractedOn: string(c.ContractedOn), Maturity: string(c.Maturity), Indexer: string(c.Indexer), Rate: string(c.Rate), RateUnit: string(c.RateUnit), Convention: c.Convention, CustomIndexer: c.CustomIndexer}
	}
	return v
}
func showInvestmentFailure(w http.ResponseWriter, r *http.Request, p *web.Page, c app.CategoryService, s app.InvestmentService, fragment bool, f web.InvestmentFormView, status int) {
	d, err := investmentPage(r, c, s)
	if err != nil {
		investmentFailure(w, r, p, fragment, http.StatusInternalServerError)
		return
	}
	d.Form = f
	if fragment {
		renderInvestmentMutationPage(w, p, d, status)
	} else {
		renderInvestmentPage(w, p, d, false, status)
	}
}
func showReassignFailure(w http.ResponseWriter, r *http.Request, p *web.Page, c app.CategoryService, s app.InvestmentService, movements app.MovementService, fragment bool, id int64, message string, status int) {
	d, err := investmentPage(r, c, s)
	if err != nil {
		investmentFailure(w, r, p, fragment, http.StatusInternalServerError)
		return
	}
	i, err := s.Get(r.Context(), id)
	if errors.Is(err, app.ErrNotFound) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		investmentFailure(w, r, p, fragment, http.StatusInternalServerError)
		return
	}
	v, err := detailedInvestmentView(r, s, movements, i, d.Categories)
	if err != nil {
		investmentFailure(w, r, p, fragment, http.StatusInternalServerError)
		return
	}
	d.Current = &v
	d.Form = web.InvestmentFormView{CategoryID: r.PostForm.Get("category_id"), Errors: map[string]string{"category_id": message}}
	if fragment {
		renderInvestmentMutationPage(w, p, d, status)
	} else {
		renderInvestmentPage(w, p, d, false, status)
	}
}
func renderInvestmentMutationPage(w http.ResponseWriter, p *web.Page, d web.InvestmentPageData, status int) {
	var b bytes.Buffer
	if err := p.RenderInvestmentContent(&b, d); err != nil {
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write(b.Bytes())
}

func renderInvestmentPage(w http.ResponseWriter, p *web.Page, d web.InvestmentPageData, fragment bool, status int) {
	var b bytes.Buffer
	if err := p.RenderPage(&b, web.PageData{CSRFToken: d.CSRFToken, Section: "investimentos", Investments: &d}, fragment); err != nil {
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = b.WriteTo(w)
}
func investmentFailure(w http.ResponseWriter, r *http.Request, p *web.Page, fragment bool, status int) {
	d := web.InvestmentPageData{CSRFToken: CSRFToken(r), Form: web.InvestmentFormView{GeneralError: "Não foi possível concluir a solicitação."}, Classes: investmentClasses, Indexers: cdbIndexers, RateUnits: cdbRateUnits}
	renderInvestmentPage(w, p, d, fragment, status)
}
