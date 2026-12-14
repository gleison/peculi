package localhttp

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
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
			renderInvestmentPage(w, page, data, fragment, http.StatusOK)
		case http.MethodPost:
			form, err := readInvestmentForm(w, r)
			if err != nil {
				return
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
			if errors.Is(err, app.ErrConflict) {
				form.Errors = map[string]string{"code": "Este código ou identidade já existe com outros dados."}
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
		values.Set("source", "manual")
		candidate, validation := movementFromForm(values, id)
		if validation != "" {
			renderMovementFailure(w, r, page, categories, service, movementService, id, values, validation, http.StatusUnprocessableEntity)
			return
		}
		if _, err = movementService.Create(r.Context(), candidate); err != nil {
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
		view := investmentView(item, data.Categories)
		if movementService != nil && supportsQuantityMovements(item.Asset.Class) {
			if err := populateMovementView(r, movementService, id, &view); err != nil {
				investmentFailure(w, r, page, fragment, http.StatusInternalServerError)
				return
			}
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
			showReassignFailure(w, r, page, categories, service, fragment, id, "Escolha uma categoria ativa.", http.StatusUnprocessableEntity)
			return
		}
		_, err = service.ChangeCategory(r.Context(), id, categoryID)
		if errors.Is(err, app.ErrNotFound) {
			if _, investmentErr := service.Get(r.Context(), id); errors.Is(investmentErr, app.ErrNotFound) {
				http.NotFound(w, r)
				return
			}
			showReassignFailure(w, r, page, categories, service, fragment, id, "A categoria informada não existe. Nenhum dado foi alterado.", http.StatusUnprocessableEntity)
			return
		}
		if errors.Is(err, app.ErrArchivedCategory) || errors.Is(err, app.ErrInvalidInvestment) || errors.Is(err, app.ErrConflict) {
			showReassignFailure(w, r, page, categories, service, fragment, id, "A categoria não está ativa ou a alteração conflitou. Nenhum dado foi alterado.", http.StatusUnprocessableEntity)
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
		view := investmentView(item, data.Categories)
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

var movementFields = map[string]bool{"external_id": true, "type": true, "date": true, "order": true, "quantity": true, "unit_price": true, "gross": true, "currency": true, "fees": true, "tax_withheld": true, "negotiation_date": true, "settlement_date": true, "notes": true, "csrf_token": true}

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

var investmentFields = map[string]bool{"code": true, "class": true, "name": true, "currency": true, "location_country": true, "issuer_country": true, "exchange": true, "symbol": true, "cnpj": true, "identifier_scheme": true, "identifier_value": true, "treasury_type": true, "treasury_maturity": true, "category_id": true, "method": true, "issuer": true, "contracted_on": true, "maturity": true, "indexer": true, "rate": true, "rate_unit": true, "convention": true, "custom_indexer": true, "csrf_token": true}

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
	if f.Class == string(domain.AssetCDB) || f.Class == string(domain.AssetTESOURO) {
		maturity := f.Maturity
		if f.Class == string(domain.AssetTESOURO) {
			maturity = f.TreasuryMaturity
		}
		item.Contract = &domain.Contract{Kind: domain.AssetClass(f.Class), Issuer: f.Issuer, ContractedOn: domain.CivilDate(f.ContractedOn), Maturity: domain.CivilDate(maturity), Indexer: domain.CDBIndexer(f.Indexer), Rate: domain.Rate(f.Rate), RateUnit: domain.RateUnit(f.RateUnit), Convention: f.Convention, CustomIndexer: f.CustomIndexer, TreasuryType: f.TreasuryType}
	}
	if item.Validate() != nil {
		e["class"] = "Confira classe, método compatível e campos obrigatórios do instrumento/contrato."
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
	view := investmentView(item, data.Categories)
	if supportsQuantityMovements(item.Asset.Class) {
		if err := populateMovementView(r, movements, id, &view); err != nil {
			investmentFailure(w, r, page, false, http.StatusInternalServerError)
			return
		}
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
	return web.MovementFormView{Source: v.Get("source"), ExternalID: v.Get("external_id"), Type: v.Get("type"), EffectiveDate: v.Get("date"), Order: v.Get("order"), Quantity: v.Get("quantity"), UnitPrice: v.Get("unit_price"), Gross: v.Get("gross"), Currency: v.Get("currency"), Fees: v.Get("fees"), TaxWithheld: v.Get("tax_withheld"), NegotiationDate: v.Get("negotiation_date"), SettlementDate: v.Get("settlement_date"), Notes: v.Get("notes")}
}

func supportsQuantityMovements(class domain.AssetClass) bool {
	switch class {
	case domain.AssetACAO, domain.AssetFII, domain.AssetETF, domain.AssetSTOCK, domain.AssetREIT, domain.AssetTESOURO:
		return true
	default:
		return false
	}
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
	renderInvestmentMutationPage(w, p, d, status)
}
func showReassignFailure(w http.ResponseWriter, r *http.Request, p *web.Page, c app.CategoryService, s app.InvestmentService, fragment bool, id int64, message string, status int) {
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
	v := investmentView(i, d.Categories)
	d.Current = &v
	d.Form = web.InvestmentFormView{Errors: map[string]string{"category_id": message}}
	renderInvestmentMutationPage(w, p, d, status)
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
