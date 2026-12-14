package localhttp

import (
	"errors"
	"net/http"
	"net/url"
	"strconv"

	"github.com/gleison/peculi/internal/app"
	"github.com/gleison/peculi/web"
)

func serveCreationCategory(w http.ResponseWriter, r *http.Request, page *web.Page, categories app.CategoryService, service app.InvestmentService, movements app.MovementService, rawID string) {
	if r.Method != http.MethodPost {
		methodNotAllowed(w, "POST")
		return
	}
	id, ok := pathID(rawID)
	if !ok {
		http.NotFound(w, r)
		return
	}
	reconciliation, ok := service.(app.CreationCategoryService)
	if !ok {
		http.NotFound(w, r)
		return
	}
	values, err := readStrictForm(w, r, map[string]bool{"csrf_token": true, "category_id": true, "version": true, "evidence": true})
	if err != nil {
		return
	}
	fail := func(message string, status int) {
		renderCreationCategoryFailure(w, r, page, categories, service, movements, id, values, message, status)
	}
	categoryID, ok := positiveID(values.Get("category_id"))
	if !ok {
		fail("Categoria inválida.", http.StatusUnprocessableEntity)
		return
	}
	rawVersion := values.Get("version")
	version, err := strconv.ParseInt(rawVersion, 10, 64)
	if err != nil || version < 0 || strconv.FormatInt(version, 10) != rawVersion {
		fail("Versão inválida.", http.StatusBadRequest)
		return
	}
	err = reconciliation.DeclareCreationCategory(r.Context(), id, version, categoryID, values.Get("evidence"))
	switch {
	case errors.Is(err, app.ErrConflict):
		fail("Declaração divergente ou versão desatualizada. Consulte o histórico antes de tentar novamente.", http.StatusConflict)
		return
	case errors.Is(err, app.ErrInvalidInvestment), errors.Is(err, app.ErrNotFound):
		fail("Confira a categoria e a evidência.", http.StatusUnprocessableEntity)
		return
	case err != nil:
		http.Error(w, "Não foi possível registrar a declaração.", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/investimentos/"+rawID, http.StatusSeeOther)
}

func renderCreationCategoryFailure(w http.ResponseWriter, r *http.Request, page *web.Page, categories app.CategoryService, service app.InvestmentService, movements app.MovementService, id int64, values url.Values, message string, status int) {
	item, err := service.Get(r.Context(), id)
	if errors.Is(err, app.ErrNotFound) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		investmentFailure(w, r, page, false, http.StatusInternalServerError)
		return
	}
	data, err := investmentPage(r, categories, service)
	if err != nil {
		investmentFailure(w, r, page, false, http.StatusInternalServerError)
		return
	}
	view, err := detailedInvestmentView(r, service, movements, item, data.Categories)
	if err != nil || view.CreationCategory == nil {
		investmentFailure(w, r, page, false, http.StatusInternalServerError)
		return
	}
	category := view.CreationCategory
	category.Submitted, category.SubmittedVersion = true, values.Get("version")
	category.SubmittedCategoryID, category.SubmittedEvidence, category.Error = values.Get("category_id"), values.Get("evidence"), message
	data.Current = &view
	if r.Header.Get("HX-Request") == "true" && r.Header.Get("HX-History-Restore-Request") != "true" {
		renderInvestmentMutationPage(w, page, data, status)
	} else {
		renderInvestmentPage(w, page, data, false, status)
	}
}
