package web

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"estetica/internal/care"
	"estetica/internal/identity"
	"estetica/internal/platform/fault"
)

func (a *app) hasClinicalAccess(account identity.AccountSummary) bool {
	return account.Roles.Clinical || a.care.Enabled(account.ClinicID, account.AccountID)
}

func (a *app) requireClinical(w http.ResponseWriter, r *http.Request) (identity.AccountSummary, bool) {
	account, ok := a.requireClinic(w, r)
	if !ok {
		return identity.AccountSummary{}, false
	}
	if !a.hasClinicalAccess(account) {
		reject(w, fault.CodeResourceNotFound, "care.scope", http.StatusNotFound)
		return identity.AccountSummary{}, false
	}
	return account, true
}

func (a *app) careQuestionnairesView(r *http.Request, account identity.AccountSummary) (view, error) {
	list, err := a.care.ListClinicQuestionnaires(r.Context(), account.ClinicID, account.AccountID)
	if err != nil {
		return view{}, err
	}
	v := a.baseClinicView(account)
	v.CareQuestionnaires = true
	v.CareEnabled = true
	v.QuestionnaireList = list
	v.QuestionnairePresets = care.Presets()
	return v, nil
}

func (a *app) careQuestionnairesPage(w http.ResponseWriter, r *http.Request) {
	account, ok := a.requireClinical(w, r)
	if !ok {
		return
	}
	v, err := a.careQuestionnairesView(r, account)
	if err != nil {
		careFailure(w, err)
		return
	}
	if r.URL.Query().Get("saved") == "1" {
		v.Notice = "Modelo de anamnese publicado como nova revisão."
	}
	render(w, http.StatusOK, v)
}

func (a *app) careQuestionnairesInstallPreset(w http.ResponseWriter, r *http.Request) {
	account, ok := a.requireClinical(w, r)
	if !ok {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 8192)
	if err := r.ParseForm(); err != nil {
		reject(w, fault.CodeInvalidForm, "care.questionnaire_preset", http.StatusBadRequest)
		return
	}
	serviceID, err := strconv.ParseInt(strings.TrimSpace(r.PostForm.Get("service_id")), 10, 64)
	if err != nil || serviceID <= 0 {
		reject(w, fault.CodeInvalidForm, "care.questionnaire_preset", http.StatusBadRequest)
		return
	}
	preset, found := care.PresetByKey(strings.TrimSpace(r.PostForm.Get("preset_key")))
	if !found {
		reject(w, fault.CodeInvalidForm, "care.questionnaire_preset", http.StatusBadRequest)
		return
	}
	if _, _, err := a.care.PublishQuestionnaire(r.Context(), account.ClinicID, account.AccountID, serviceID, preset.Questions); err != nil {
		careFailure(w, err)
		return
	}
	http.Redirect(w, r, "/care/questionnaires?saved=1", http.StatusSeeOther)
}

func (a *app) careQuestionnairesEditor(w http.ResponseWriter, r *http.Request) {
	account, ok := a.requireClinical(w, r)
	if !ok {
		return
	}
	serviceID, err := strconv.ParseInt(strings.TrimSpace(r.URL.Query().Get("service_id")), 10, 64)
	if err != nil || serviceID <= 0 {
		reject(w, fault.CodeInvalidForm, "care.questionnaire_editor", http.StatusBadRequest)
		return
	}
	sum, err := a.care.GetServiceQuestionnaire(r.Context(), account.ClinicID, account.AccountID, serviceID)
	if err != nil {
		careFailure(w, err)
		return
	}
	v := a.baseClinicView(account)
	v.CareQuestionnaireEdit = &sum
	v.CareEnabled = true
	render(w, http.StatusOK, v)
}

func (a *app) careQuestionnairesPublish(w http.ResponseWriter, r *http.Request) {
	account, ok := a.requireClinical(w, r)
	if !ok {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	if err := r.ParseForm(); err != nil {
		reject(w, fault.CodeInvalidForm, "care.questionnaire_publish", http.StatusBadRequest)
		return
	}
	serviceID, err := strconv.ParseInt(strings.TrimSpace(r.PostForm.Get("service_id")), 10, 64)
	if err != nil || serviceID <= 0 {
		reject(w, fault.CodeInvalidForm, "care.questionnaire_publish", http.StatusBadRequest)
		return
	}
	keys := r.PostForm["q_key"]
	labels := r.PostForm["q_label"]
	modes := r.PostForm["q_mode"]
	severities := r.PostForm["q_severity"]
	var questions []care.Question
	seen := map[string]bool{}
	for i := range labels {
		label := strings.TrimSpace(labels[i])
		if label == "" {
			continue
		}
		key := ""
		if i < len(keys) {
			key = strings.TrimSpace(keys[i])
		}
		if key == "" || seen[key] {
			key = "q_" + strconv.Itoa(i+1)
		}
		seen[key] = true
		mode := "yes_no"
		if i < len(modes) && strings.TrimSpace(modes[i]) == "text" {
			mode = "text"
		}
		sev := ""
		if i < len(severities) {
			rawSev := strings.TrimSpace(severities[i])
			if rawSev == care.SeverityWarning || rawSev == care.SeverityBlocker {
				sev = rawSev
			}
		}
		var q care.Question
		if mode == "text" {
			q = care.Question{
				Key:   key,
				Label: label,
				When:  "reported",
				Options: []care.Choice{
					{Value: "reported", Label: "Descrição informada"},
					{Value: "unknown", Label: "Não sabe"},
					{Value: "declined", Label: "Preferiu não responder"},
					{Value: "unreported", Label: "Não informado"},
				},
			}
		} else {
			var alerts []string
			if sev != "" {
				alerts = []string{"yes"}
			}
			q = care.Question{
				Key:         key,
				Label:       label,
				When:        "yes",
				Severity:    sev,
				AlertValues: alerts,
				Options: []care.Choice{
					{Value: "yes", Label: "Sim"},
					{Value: "no", Label: "Não"},
					{Value: "unknown", Label: "Não sabe"},
					{Value: "declined", Label: "Preferiu não responder"},
					{Value: "unreported", Label: "Não informado"},
				},
			}
		}
		questions = append(questions, q)
	}
	if _, _, err := a.care.PublishQuestionnaire(r.Context(), account.ClinicID, account.AccountID, serviceID, questions); err != nil {
		var fe *fault.Error
		if errors.As(err, &fe) {
			sum, gErr := a.care.GetServiceQuestionnaire(r.Context(), account.ClinicID, account.AccountID, serviceID)
			if gErr == nil {
				v := a.baseClinicView(account)
				v.CareQuestionnaireEdit = &sum
				v.CareEnabled = true
				v.Error = publicMessage(fe.Code, fe.Status)
				render(w, fe.Status, v)
				return
			}
		}
		careFailure(w, err)
		return
	}
	http.Redirect(w, r, "/care/questionnaires?saved=1", http.StatusSeeOther)
}

