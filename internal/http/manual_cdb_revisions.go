package localhttp

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/gleison/peculi/internal/app"
	"github.com/gleison/peculi/internal/domain"
	"github.com/gleison/peculi/web"
)

func serveCDBRevision(w http.ResponseWriter, r *http.Request, page *web.Page, categories app.CategoryService, service app.InvestmentService, movements app.MovementService, rawID string) {
	if r.Method != http.MethodPost {
		methodNotAllowed(w, "POST")
		return
	}
	id, ok := pathID(rawID)
	if !ok {
		http.NotFound(w, r)
		return
	}
	revisions, ok := service.(app.ManualCDBRevisionService)
	if !ok {
		http.NotFound(w, r)
		return
	}
	values, err := readStrictForm(w, r, map[string]bool{"csrf_token": true, "version": true, "issuer": true, "contracted_on": true, "maturity": true, "indexer": true, "rate": true, "rate_unit": true, "convention": true, "custom_indexer": true, "reason": true, "origin": true})
	if err != nil {
		return
	}
	terms := domain.Contract{Kind: domain.AssetCDB, Issuer: values.Get("issuer"), ContractedOn: domain.CivilDate(values.Get("contracted_on")), Maturity: domain.CivilDate(values.Get("maturity")), Indexer: domain.CDBIndexer(values.Get("indexer")), Rate: domain.Rate(values.Get("rate")), RateUnit: domain.RateUnit(values.Get("rate_unit")), Convention: values.Get("convention"), CustomIndexer: values.Get("custom_indexer")}
	version, parseErr := strconv.ParseInt(values.Get("version"), 10, 64)
	if parseErr != nil || version <= 0 || strconv.FormatInt(version, 10) != values.Get("version") {
		err = app.ErrInvalidInvestment
	} else {
		err = revisions.ReviseManualCDB(r.Context(), id, app.ManualCDBRevision{Version: version, Terms: terms, Reason: values.Get("reason"), Origin: values.Get("origin")})
	}
	if err == nil {
		http.Redirect(w, r, "/investimentos/"+rawID, http.StatusSeeOther)
		return
	}
	if !errors.Is(err, app.ErrConflict) && !errors.Is(err, app.ErrInvalidInvestment) && !errors.Is(err, app.ErrNotFound) {
		http.Error(w, "Não foi possível registrar a revisão.", http.StatusInternalServerError)
		return
	}
	item, getErr := service.Get(r.Context(), id)
	if errors.Is(getErr, app.ErrNotFound) {
		http.NotFound(w, r)
		return
	}
	if getErr != nil {
		investmentFailure(w, r, page, false, http.StatusInternalServerError)
		return
	}
	data, getErr := investmentPage(r, categories, service)
	if getErr != nil {
		investmentFailure(w, r, page, false, http.StatusInternalServerError)
		return
	}
	view, getErr := detailedInvestmentView(r, service, movements, item, data.Categories)
	if getErr != nil || view.CDBRevision == nil {
		http.NotFound(w, r)
		return
	}
	revision := view.CDBRevision
	revision.Terms, revision.Version, revision.Reason, revision.Origin = contractView(terms), values.Get("version"), values.Get("reason"), values.Get("origin")
	status := http.StatusUnprocessableEntity
	revision.Error = "Confira os termos, motivo, origem e versão."
	if errors.Is(err, app.ErrConflict) {
		status = http.StatusConflict
		revision.Error = "Versão divergente ou desatualizada. Compare o histórico antes de reenviar."
	}
	data.Current = &view
	if r.Header.Get("HX-Request") == "true" && r.Header.Get("HX-History-Restore-Request") != "true" {
		renderInvestmentMutationPage(w, page, data, status)
	} else {
		renderInvestmentPage(w, page, data, false, status)
	}
}
