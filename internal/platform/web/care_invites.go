package web

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"

	"estetica/internal/care"
	"estetica/internal/messaging"
	"estetica/internal/platform/fault"
)

// PublicIntakeView backs the standalone unauthenticated /intake/{token} form.
type PublicIntakeView struct {
	Token    string
	Invite   *care.PublicInvite
	Result   *care.PublicInviteResult
	ErrorMsg string
}

// CreatedInviteView carries a one-time generated pre-consultation link immediately after creation.
type CreatedInviteView struct {
	ServiceName string
	URL         string
	WhatsAppURL string
}

func (a *app) careAppURL() string {
	u := strings.TrimRight(strings.TrimSpace(os.Getenv("APP_URL")), "/")
	if u == "" {
		return "http://localhost:8080"
	}
	return u
}

func (a *app) careInviteCreate(w http.ResponseWriter, r *http.Request) {
	user, ok := a.requireClinical(w, r)
	if !ok {
		return
	}
	clientID := number(r.PathValue("id"))
	if clientID <= 0 {
		reject(w, fault.CodeResourceNotFound, "care.invite_create", http.StatusNotFound)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	if err := r.ParseForm(); err != nil {
		reject(w, fault.CodeInvalidForm, "care.invite_create", http.StatusBadRequest)
		return
	}
	serviceID := number(r.PostForm.Get("service_id"))
	appointmentID := number(r.PostForm.Get("appointment"))
	caseID := strings.TrimSpace(r.PostForm.Get("case_id"))
	termBody := strings.TrimSpace(r.PostForm.Get("term_body"))

	created, err := a.care.CreateRemoteInvite(r.Context(), user.ClinicID, user.AccountID, clientID, appointmentID, serviceID, caseID, termBody, care.DefaultInviteTTL)
	if err != nil {
		careFailure(w, err)
		return
	}
	link := a.careAppURL() + "/intake/" + created.Token
	wa := ""
	if phone := a.loadClientPhone(r, user.ClinicID, clientID); phone != "" {
		msg := fmt.Sprintf("Olá! Antes do seu atendimento de %s, preencha sua ficha de anamnese por este link seguro: %s", created.ServiceName, link)
		if u, err := messaging.BuildWhatsAppURL(phone, msg); err == nil {
			wa = u
		}
	}

	actor := care.Actor{Clinic: user.ClinicID, Account: user.AccountID, Client: clientID, Session: token(r)}
	p, err := a.care.Read(r.Context(), actor, caseID, "intake", zeroTime(), "", 0, appointmentID, false)
	if err != nil {
		careFailure(w, err)
		return
	}
	v := a.baseClinicView(user)
	v.Care = &p
	v.CareEnabled = true
	a.populateCareExtras(r, user.ClinicID, user.AccountID, clientID, &v)
	v.Care.InviteBanner = &care.InviteBanner{
		ServiceName: created.ServiceName,
		URL:         link,
		WhatsAppURL: wa,
	}
	v.Notice = "Link pré-consulta gerado. Copie ou envie pelo WhatsApp agora — ele não será exibido novamente."
	render(w, http.StatusOK, v)
}

func (a *app) careInviteCancel(w http.ResponseWriter, r *http.Request) {
	user, ok := a.requireClinical(w, r)
	if !ok {
		return
	}
	clientID := number(r.PathValue("id"))
	inviteID := strings.TrimSpace(r.PathValue("invite_id"))
	if clientID <= 0 || inviteID == "" {
		reject(w, fault.CodeResourceNotFound, "care.invite_cancel", http.StatusNotFound)
		return
	}
	if err := a.care.CancelRemoteInvite(r.Context(), user.ClinicID, user.AccountID, clientID, inviteID); err != nil {
		careFailure(w, err)
		return
	}
	http.Redirect(w, r, "/clients/"+strconv.FormatInt(clientID, 10)+"/care", http.StatusSeeOther)
}

func (a *app) careInvitePDF(w http.ResponseWriter, r *http.Request) {
	user, ok := a.requireClinical(w, r)
	if !ok {
		return
	}
	clientID := number(r.PathValue("id"))
	inviteID := strings.TrimSpace(r.PathValue("invite_id"))
	if clientID <= 0 || inviteID == "" {
		reject(w, fault.CodeResourceNotFound, "care.invite_pdf", http.StatusNotFound)
		return
	}
	pdfBytes, filename, err := a.care.ExportInvitePDF(r.Context(), user.ClinicID, user.AccountID, clientID, inviteID)
	if err != nil {
		careFailure(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(pdfBytes)
}

func (a *app) careBodyMapSave(w http.ResponseWriter, r *http.Request) {
	user, ok := a.requireClinical(w, r)
	if !ok {
		return
	}
	clientID := number(r.PathValue("id"))
	if clientID <= 0 {
		reject(w, fault.CodeResourceNotFound, "care.bodymap", http.StatusNotFound)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 32<<10)
	if err := r.ParseForm(); err != nil {
		reject(w, fault.CodeInvalidForm, "care.bodymap", http.StatusBadRequest)
		return
	}
	caseID := strings.TrimSpace(r.PostForm.Get("case_id"))
	kind := strings.TrimSpace(r.PostForm.Get("template_kind"))
	notes := strings.TrimSpace(r.PostForm.Get("notes"))
	var markers []care.BodyMarker
	if err := json.Unmarshal([]byte(r.PostForm.Get("markers_json")), &markers); err != nil {
		careFailure(w, careInvalid())
		return
	}
	actor := care.Actor{Clinic: user.ClinicID, Account: user.AccountID, Client: clientID, Session: token(r)}
	if _, err := a.care.SaveBodyMap(r.Context(), actor, caseID, kind, markers, notes); err != nil {
		careFailure(w, err)
		return
	}
	http.Redirect(w, r, "/clients/"+strconv.FormatInt(clientID, 10)+"/care?case="+url.QueryEscape(caseID)+"&section=bodymap", http.StatusSeeOther)
}

func (a *app) populateCareExtras(r *http.Request, clinicID, accountID, clientID int64, v *view) {
	if v.Care == nil {
		return
	}
	if list, err := a.care.ListClinicQuestionnaires(r.Context(), clinicID, accountID); err == nil {
		v.Care.Services = list
	}
	if invs, err := a.care.ListClientInvites(r.Context(), clinicID, accountID, clientID); err == nil {
		v.Care.RemoteInvites = invs
	}
}

func (a *app) publicIntakePage(w http.ResponseWriter, r *http.Request) {
	tok := strings.TrimSpace(r.PathValue("token"))
	if tok == "" {
		reject(w, fault.CodeResourceNotFound, "care.public_intake", http.StatusNotFound)
		return
	}
	if r.Method == http.MethodPost {
		r.Body = http.MaxBytesReader(w, r.Body, 512<<10)
		if err := r.ParseForm(); err != nil {
			careFailure(w, careInvalid())
			return
		}
		fields := make(map[string]string)
		for name, values := range r.PostForm {
			if len(values) != 1 {
				careFailure(w, careInvalid())
				return
			}
			if strings.HasPrefix(name, "answer_") || strings.HasPrefix(name, "detail_") {
				fields[name] = values[0]
			}
		}
		signerName := r.PostForm.Get("signer")
		rawInk, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(r.PostForm.Get("ink"), "data:image/png;base64,"))
		if err != nil {
			careFailure(w, careInvalid())
			return
		}
		ink, err := care.NormalizeInk(rawInk)
		if err != nil {
			careFailure(w, err)
			return
		}
		ip := r.RemoteAddr
		if fwd := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); fwd != "" {
			if part, _, found := strings.Cut(fwd, ","); found {
				ip = strings.TrimSpace(part)
			} else {
				ip = fwd
			}
		}
		res, err := a.care.SubmitPublicInvite(r.Context(), tok, fields, signerName, ink, ip, r.UserAgent())
		if err != nil {
			var fe *fault.Error
			if errors.As(err, &fe) && fe.Status == http.StatusUnprocessableEntity {
				if inv, lerr := a.care.LoadPublicInvite(r.Context(), tok); lerr == nil {
					renderFragment(w, http.StatusUnprocessableEntity, "public-intake", view{
						PublicIntake: &PublicIntakeView{
							Token:    tok,
							Invite:   &inv,
							ErrorMsg: "Confira se todas as perguntas foram respondidas, os detalhes aplicáveis preenchidos e o termo assinado.",
						},
					})
					return
				}
			}
			careFailure(w, err)
			return
		}
		renderFragment(w, http.StatusOK, "public-intake", view{
			PublicIntake: &PublicIntakeView{
				Result: &res,
			},
		})
		return
	}

	inv, err := a.care.LoadPublicInvite(r.Context(), tok)
	if err != nil {
		careFailure(w, err)
		return
	}
	renderFragment(w, http.StatusOK, "public-intake", view{
		PublicIntake: &PublicIntakeView{
			Token:  tok,
			Invite: &inv,
		},
	})
}
