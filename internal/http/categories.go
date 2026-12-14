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

	"github.com/gleison/peculi/internal/app"
	"github.com/gleison/peculi/internal/domain"
	"github.com/gleison/peculi/web"
)

func serveCategories(w http.ResponseWriter, r *http.Request, page *web.Page, service app.CategoryService) {
	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		categories, err := service.List(r.Context())
		if err != nil {
			categoryFailure(w, r, page, false, http.StatusInternalServerError)
			return
		}
		data := categoryPage(categories, CSRFToken(r))
		data.CreateForm.Code, err = newCategoryCode()
		if err != nil {
			categoryFailure(w, r, page, false, http.StatusInternalServerError)
			return
		}
		data.Notice = notice(r.URL.Query().Get("notice"))
		fragment := r.Header.Get("HX-Request") == "true" && r.Header.Get("HX-History-Restore-Request") != "true"
		if fragment {
			renderPage(w, page, web.PageData{CSRFToken: data.CSRFToken, Section: "categorias", Categories: &data}, true, http.StatusOK)
		} else {
			renderPage(w, page, web.PageData{CSRFToken: data.CSRFToken, Section: "categorias", Categories: &data}, false, http.StatusOK)
		}
		return
	}
	fragment := r.Header.Get("HX-Request") == "true" && r.Header.Get("HX-History-Restore-Request") != "true"
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "GET, HEAD, POST")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || media != "application/x-www-form-urlencoded" {
		http.Error(w, "unsupported media type", http.StatusUnsupportedMediaType)
		return
	}
	if r.PostForm == nil {
		if err := parseBodyForm(r); err != nil {
			var tooLarge *http.MaxBytesError
			if errors.As(err, &tooLarge) {
				http.Error(w, "request body too large", http.StatusRequestEntityTooLarge)
			} else {
				http.Error(w, "invalid form", http.StatusBadRequest)
			}
			return
		}
	}
	values := r.PostForm
	for key, items := range values {
		if !categoryField(key) || len(items) != 1 {
			http.Error(w, "invalid form", http.StatusBadRequest)
			return
		}
	}
	action := values.Get("action")
	var form web.CategoryFormView
	form.Action = action
	form.Code = values.Get("code")
	form.Name = values.Get("name")
	form.GoalTotal = values.Get("goal_total")
	form.GoalCurrency = values.Get("goal_currency")
	form.GoalTargetDate = values.Get("goal_target_date")
	var id int64
	if action != "create" {
		parsed, parseErr := strconv.ParseInt(values.Get("id"), 10, 64)
		if parseErr != nil || parsed <= 0 || strconv.FormatInt(parsed, 10) != values.Get("id") {
			http.Error(w, "invalid form", http.StatusBadRequest)
			return
		}
		id = parsed
		form.ID = id
	}
	if !categoryFieldsMatch(action, values) {
		http.Error(w, "invalid form", http.StatusBadRequest)
		return
	}
	switch action {
	case "create":
		_, err = service.Create(r.Context(), form.Code, form.Name)
	case "rename":
		_, err = service.Rename(r.Context(), id, form.Name)
	case "archive":
		_, err = service.Archive(r.Context(), id)
	case "remove_goal":
		_, err = service.SetGoal(r.Context(), id, nil)
	case "goal":
		var goal *domain.Goal
		{
			parsed, parseErr := domain.ParseMoney(form.GoalTotal)
			if parseErr != nil {
				form.Errors = map[string]string{"goal_total": "Informe um valor positivo válido."}
			}
			currency := domain.Currency(form.GoalCurrency)
			var date *domain.CivilDate
			if form.GoalTargetDate != "" {
				parsedDate, dateErr := domain.ParseCivilDate(form.GoalTargetDate)
				if dateErr != nil {
					if form.Errors == nil {
						form.Errors = map[string]string{}
					}
					form.Errors["goal_target_date"] = "Informe uma data válida."
				} else {
					date = &parsedDate
				}
			}
			if currency != domain.BRL && currency != domain.USD {
				if form.Errors == nil {
					form.Errors = map[string]string{}
				}
				form.Errors["goal_currency"] = "Escolha BRL ou USD."
			}
			if len(form.Errors) == 0 {
				goal = &domain.Goal{Total: parsed, Currency: currency, TargetDate: date}
			}
		}
		if len(form.Errors) == 0 {
			_, err = service.SetGoal(r.Context(), id, goal)
		} else {
			err = app.ErrInvalid
		}
	default:
		http.Error(w, "invalid form", http.StatusBadRequest)
		return
	}
	if err == nil {
		if !fragment {
			key := "saved"
			http.Redirect(w, r, "/categorias?notice="+url.QueryEscape(key), http.StatusSeeOther)
			return
		}
		categories, listErr := service.List(r.Context())
		if listErr != nil {
			categoryFailure(w, r, page, true, http.StatusInternalServerError)
			return
		}
		data := categoryPage(categories, CSRFToken(r))
		data.CreateForm.Code, listErr = newCategoryCode()
		if listErr != nil {
			categoryFailure(w, r, page, true, http.StatusInternalServerError)
			return
		}
		data.Notice = "Alterações salvas."
		renderCategories(w, page, data, true, http.StatusOK)
		return
	}
	if errors.Is(err, app.ErrNotFound) {
		categoryFailure(w, r, page, fragment, http.StatusNotFound)
		return
	}
	if !errors.Is(err, app.ErrInvalid) && !errors.Is(err, app.ErrConflict) {
		categoryFailure(w, r, page, fragment, http.StatusInternalServerError)
		return
	}
	if form.Errors == nil {
		form.Errors = map[string]string{}
	}
	if errors.Is(err, app.ErrConflict) {
		form.Errors["code"] = "Este código já está em uso."
	} else if len(form.Errors) == 0 {
		form.GeneralError = "Confira os dados informados."
	}
	categories, listErr := service.List(r.Context())
	if listErr != nil {
		categoryFailure(w, r, page, fragment, http.StatusInternalServerError)
		return
	}
	data := categoryPage(categories, CSRFToken(r))
	if action == "create" {
		data.CreateForm = form
	} else {
		data.Forms[id] = form
		data.CreateForm.Code, listErr = newCategoryCode()
		if listErr != nil {
			categoryFailure(w, r, page, fragment, http.StatusInternalServerError)
			return
		}
	}
	renderCategories(w, page, data, fragment, http.StatusUnprocessableEntity)
}

func newCategoryCode() (string, error) {
	var value [16]byte
	if _, err := rand.Read(value[:]); err != nil {
		return "", err
	}
	return "category-" + hex.EncodeToString(value[:]), nil
}

func categoryField(key string) bool {
	switch key {
	case "action", "id", "code", "name", "goal_total", "goal_currency", "goal_target_date", "csrf_token":
		return true
	}
	return false
}

func categoryFieldsMatch(action string, values url.Values) bool {
	allowed := map[string]struct{}{"action": {}, "csrf_token": {}}
	switch action {
	case "create":
		allowed["code"] = struct{}{}
		allowed["name"] = struct{}{}
	case "rename":
		allowed["id"] = struct{}{}
		allowed["name"] = struct{}{}
	case "archive", "remove_goal":
		allowed["id"] = struct{}{}
	case "goal":
		allowed["id"] = struct{}{}
		allowed["goal_total"] = struct{}{}
		allowed["goal_currency"] = struct{}{}
		allowed["goal_target_date"] = struct{}{}
	default:
		return false
	}
	for key := range values {
		if _, ok := allowed[key]; !ok {
			return false
		}
	}
	return true
}
func categoryPage(categories []domain.Category, token string) web.CategoryPageData {
	data := web.CategoryPageData{CSRFToken: token, Forms: map[int64]web.CategoryFormView{}}
	for _, c := range categories {
		data.Forms[c.ID] = web.CategoryFormView{ID: c.ID}
		view := web.CategoryView{ID: c.ID, Code: c.Code, Name: c.Name, Archived: c.Archived}
		if c.Goal != nil {
			view.Goal = &web.GoalView{Total: string(c.Goal.Total), Currency: string(c.Goal.Currency)}
			if c.Goal.TargetDate != nil {
				view.Goal.TargetDate = string(*c.Goal.TargetDate)
			}
		}
		data.Categories = append(data.Categories, view)
	}
	return data
}
func notice(key string) string {
	if key == "saved" {
		return "Alterações salvas."
	}
	return ""
}
func renderCategories(w http.ResponseWriter, page *web.Page, data web.CategoryPageData, fragment bool, status int) {
	if !fragment {
		renderPage(w, page, web.PageData{CSRFToken: data.CSRFToken, Section: "categorias", Categories: &data}, false, status)
		return
	}
	var body bytes.Buffer
	if err := page.RenderCategories(&body, data, true); err != nil {
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = body.WriteTo(w)
}
func categoryFailure(w http.ResponseWriter, r *http.Request, page *web.Page, fragment bool, status int) {
	data := categoryPage(nil, CSRFToken(r))
	data.CreateForm.GeneralError = "Não foi possível concluir a solicitação."
	renderCategories(w, page, data, fragment, status)
}
