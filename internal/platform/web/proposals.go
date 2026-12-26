package web

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"estetica/internal/billing"
	"estetica/internal/catalog"
	"estetica/internal/dashboard"
	"estetica/internal/identity"
	"estetica/internal/messaging"
	"estetica/internal/payments"
	"estetica/internal/platform/fault"
)

// ProposalView adapts a clinic proposal with shareable public and WhatsApp links.
type ProposalView struct {
	billing.Proposal
	PublicURL   string
	WhatsAppURL string
}

// ProposalDetailView backs /proposals/{id}.
type ProposalDetailView struct {
	billing.ProposalDetail
	PublicURL      string
	WhatsAppURL    string
	ConvertKey     string
	FirstDueOn     string
	OnlinePayReady bool
}

func (a *app) buildProposalView(p billing.Proposal) ProposalView {
	pubURL := a.publicBookingBaseURL() + "/proposals/p/" + p.PublicToken
	wa := ""
	if strings.TrimSpace(p.ClientPhone) != "" {
		msg := "Olá " + p.ClientName + "! Preparamos seu orçamento (" + p.Title + ") no valor de " + catalog.FormatMoneyBRL(p.NetCents) + ". Confira e aprove aqui: " + pubURL
		if u, err := messaging.BuildWhatsAppURL(p.ClientPhone, msg); err == nil {
			wa = u
		}
	}
	return ProposalView{
		Proposal:    p,
		PublicURL:   pubURL,
		WhatsAppURL: wa,
	}
}

func (a *app) proposalsPage(w http.ResponseWriter, r *http.Request) {
	account, ok := a.requireClinicRole(w, r, "proposals.list", identity.Roles.CanAccessFinance)
	if !ok {
		return
	}
	status := strings.TrimSpace(r.URL.Query().Get("status"))
	list, err := a.billing.ListProposals(r.Context(), account.ClinicID, account.Timezone, status, 25)
	if err != nil {
		unavailable(w, fault.CodeDatabaseQueryFailed, "proposals.list", err)
		return
	}
	rows := make([]ProposalView, 0, len(list))
	for _, p := range list {
		rows = append(rows, a.buildProposalView(p))
	}
	v := a.baseClinicView(account)
	v.Proposals = true
	v.ProposalStatus = status
	v.ProposalList = rows
	render(w, http.StatusOK, v)
}

func (a *app) proposalNewPage(w http.ResponseWriter, r *http.Request) {
	account, ok := a.requireClinicRole(w, r, "proposals.new", identity.Roles.CanAccessFinance)
	if !ok {
		return
	}
	if r.Method == http.MethodPost {
		r.Body = http.MaxBytesReader(w, r.Body, 8192)
		if err := r.ParseForm(); err != nil {
			reject(w, fault.CodeInvalidForm, "proposals.picker", http.StatusBadRequest)
			return
		}
	}
	profs, items, cliPage, err := a.loadBillingRefs(r, account)
	if err != nil {
		unavailable(w, fault.CodeDatabaseQueryFailed, "proposals.new", err)
		return
	}
	loc := dashboard.LoadLocation(account.Timezone)
	v := a.baseClinicView(account)
	v.ProposalNew = true
	v.Professionals = profs
	v.CatalogItems = items
	v.AgendaClients = cliPage.Items
	v.ClientPicker = cliPage
	v.ProposalValidDefault = time.Now().In(loc).AddDate(0, 0, 15).Format("2006-01-02")
	render(w, http.StatusOK, v)
}

func (a *app) proposalCreate(w http.ResponseWriter, r *http.Request) {
	account, ok := a.requireClinicRole(w, r, "proposals.create", identity.Roles.CanAccessFinance)
	if !ok {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 16384)
	if err := r.ParseForm(); err != nil {
		reject(w, fault.CodeInvalidForm, "proposals.create", http.StatusBadRequest)
		return
	}
	if len(r.PostForm["client_id"]) != 1 {
		reject(w, fault.CodeInvalidForm, "clients.selection", http.StatusBadRequest)
		return
	}
	clientID, err1 := strconv.ParseInt(strings.TrimSpace(r.PostForm.Get("client_id")), 10, 64)
	profID, err2 := strconv.ParseInt(strings.TrimSpace(r.PostForm.Get("professional_id")), 10, 64)
	if err1 != nil || err2 != nil || clientID <= 0 || profID <= 0 {
		reject(w, fault.CodeInactiveReference, "proposals.create", http.StatusBadRequest)
		return
	}
	var items []billing.SaleItemInput
	itemIDs := r.PostForm["catalog_item_id"]
	qtys := r.PostForm["quantity"]
	for i, rawID := range itemIDs {
		rawID = strings.TrimSpace(rawID)
		if rawID == "" {
			continue
		}
		iid, err := strconv.ParseInt(rawID, 10, 64)
		if err != nil || iid <= 0 {
			reject(w, fault.CodeInvalidCatalogItem, "proposals.create", http.StatusBadRequest)
			return
		}
		q := 1
		if i < len(qtys) && strings.TrimSpace(qtys[i]) != "" {
			parsed, qErr := strconv.Atoi(strings.TrimSpace(qtys[i]))
			if qErr != nil || parsed <= 0 {
				reject(w, fault.CodeInvalidCatalogItem, "proposals.create", http.StatusBadRequest)
				return
			}
			q = parsed
		}
		items = append(items, billing.SaleItemInput{CatalogItemID: iid, Quantity: q})
	}
	var discountCents int64
	if raw := strings.TrimSpace(r.PostForm.Get("discount")); raw != "" {
		parsed, dErr := catalog.ParseMoneyBRL(raw)
		if dErr != nil {
			reject(w, fault.CodeInvalidMoney, "proposals.create", http.StatusBadRequest)
			return
		}
		discountCents = parsed
	}
	installments := 1
	if raw := strings.TrimSpace(r.PostForm.Get("installments")); raw != "" {
		parsed, iErr := strconv.Atoi(raw)
		if iErr != nil {
			reject(w, fault.CodeInvalidInstallments, "proposals.create", http.StatusBadRequest)
			return
		}
		installments = parsed
	}
	id, err := a.billing.CreateProposal(r.Context(), account.ClinicID, account.AccountID, billing.CreateProposalInput{
		ClientID:       clientID,
		ProfessionalID: profID,
		Title:          r.PostForm.Get("title"),
		Notes:          r.PostForm.Get("notes"),
		Items:          items,
		DiscountCents:  discountCents,
		Installments:   installments,
		ValidUntil:     r.PostForm.Get("valid_until"),
	})
	if err != nil {
		var fe *fault.Error
		if errors.As(err, &fe) {
			respond(w, fe)
			return
		}
		unavailable(w, fault.CodeDatabaseQueryFailed, "proposals.create", err)
		return
	}
	http.Redirect(w, r, "/proposals/"+strconv.FormatInt(id, 10)+"?created=1", http.StatusSeeOther)
}

func (a *app) proposalDetailPage(w http.ResponseWriter, r *http.Request) {
	account, ok := a.requireClinicRole(w, r, "proposals.detail", identity.Roles.CanAccessFinance)
	if !ok {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		reject(w, fault.CodeInvalidForm, "proposals.detail", http.StatusBadRequest)
		return
	}
	detail, err := a.billing.GetProposal(r.Context(), account.ClinicID, account.Timezone, id)
	if err != nil {
		var fe *fault.Error
		if errors.As(err, &fe) {
			respond(w, fe)
			return
		}
		unavailable(w, fault.CodeDatabaseQueryFailed, "proposals.detail", err)
		return
	}
	pv := a.buildProposalView(detail.Proposal)
	key, err := newIdempotencyKey()
	if err != nil {
		unavailable(w, fault.CodeDatabaseQueryFailed, "proposals.detail", err)
		return
	}
	_, payReady, _ := a.payments.GetActiveProviderConfig(r.Context(), account.ClinicID)
	loc := dashboard.LoadLocation(account.Timezone)
	v := a.baseClinicView(account)
	v.ProposalDetail = &ProposalDetailView{
		ProposalDetail: detail,
		PublicURL:      pv.PublicURL,
		WhatsAppURL:    pv.WhatsAppURL,
		ConvertKey:     key,
		FirstDueOn:     time.Now().In(loc).Format("2006-01-02"),
		OnlinePayReady: payReady,
	}
	if r.URL.Query().Get("created") == "1" {
		v.Notice = "Orçamento criado. Compartilhe o link com a cliente para aprovação."
	} else if r.URL.Query().Get("cancelled") == "1" {
		v.Notice = "Orçamento cancelado."
	}
	render(w, http.StatusOK, v)
}

func (a *app) proposalCancel(w http.ResponseWriter, r *http.Request) {
	account, ok := a.requireClinicRole(w, r, "proposals.cancel", identity.Roles.CanAccessFinance)
	if !ok {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		reject(w, fault.CodeInvalidForm, "proposals.cancel", http.StatusBadRequest)
		return
	}
	if err := a.billing.CancelProposal(r.Context(), account.ClinicID, account.AccountID, id); err != nil {
		var fe *fault.Error
		if errors.As(err, &fe) {
			respond(w, fe)
			return
		}
		unavailable(w, fault.CodeDatabaseQueryFailed, "proposals.cancel", err)
		return
	}
	http.Redirect(w, r, "/proposals/"+strconv.FormatInt(id, 10)+"?cancelled=1", http.StatusSeeOther)
}

func (a *app) proposalConvert(w http.ResponseWriter, r *http.Request) {
	account, ok := a.requireClinicRole(w, r, "proposals.convert", identity.Roles.CanAccessFinance)
	if !ok {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		reject(w, fault.CodeInvalidForm, "proposals.convert", http.StatusBadRequest)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if err := r.ParseForm(); err != nil {
		reject(w, fault.CodeInvalidForm, "proposals.convert", http.StatusBadRequest)
		return
	}
	if !isValidIdempotencyKey(r.PostForm.Get("idempotency_key")) {
		reject(w, fault.CodeInvalidForm, "proposals.idempotency_key", http.StatusBadRequest)
		return
	}
	saleID, firstInstID, err := a.billing.ConvertProposalToSale(r.Context(), account.ClinicID, account.AccountID, id, r.PostForm.Get("first_due_on"))
	if err != nil {
		var fe *fault.Error
		if errors.As(err, &fe) {
			respond(w, fe)
			return
		}
		unavailable(w, fault.CodeDatabaseQueryFailed, "proposals.convert", err)
		return
	}
	// Best-effort automatic online charge link for installment #1 when provider is active.
	if firstInstID > 0 && r.PostForm.Get("create_charge") == "1" {
		if _, payReady, _ := a.payments.GetActiveProviderConfig(r.Context(), account.ClinicID); payReady {
			if cKey, kErr := newIdempotencyKey(); kErr == nil {
				_, _ = a.payments.CreateInstallmentCharge(r.Context(), account.ClinicID, account.AccountID, payments.CreateInstallmentChargeInput{
					InstallmentID:  firstInstID,
					Description:    "Orçamento #" + strconv.FormatInt(id, 10),
					IdempotencyKey: cKey,
				})
			}
		}
	}
	http.Redirect(w, r, "/sales/"+strconv.FormatInt(saleID, 10), http.StatusSeeOther)
}

func (a *app) publicProposalPage(w http.ResponseWriter, r *http.Request) {
	token := strings.TrimSpace(r.PathValue("token"))
	pp, err := a.billing.GetPublicProposalByToken(r.Context(), token)
	if err != nil {
		var fe *fault.Error
		if errors.As(err, &fe) {
			respond(w, fe)
			return
		}
		unavailable(w, fault.CodeDatabaseQueryFailed, "proposals.public", err)
		return
	}
	renderFragment(w, http.StatusOK, "public-proposal", view{
		PublicProposal:      &pp,
		PublicProposalToken: token,
		Notice:              map[bool]string{true: "Orçamento aprovado com sucesso! A clínica entrará em contato para confirmar os horários e pagamento."}[r.URL.Query().Get("approved") == "1"],
	})
}

func (a *app) publicProposalApprove(w http.ResponseWriter, r *http.Request) {
	token := strings.TrimSpace(r.PathValue("token"))
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if err := r.ParseForm(); err != nil {
		reject(w, fault.CodeInvalidForm, "proposals.approve", http.StatusBadRequest)
		return
	}
	if err := a.billing.ApprovePublicProposal(r.Context(), token, r.PostForm.Get("approver_name")); err != nil {
		pp, pErr := a.billing.GetPublicProposalByToken(r.Context(), token)
		if pErr != nil {
			var fe *fault.Error
			if errors.As(err, &fe) {
				respond(w, fe)
				return
			}
			unavailable(w, fault.CodeDatabaseQueryFailed, "proposals.approve", err)
			return
		}
		msg := "Não foi possível aprovar este orçamento."
		status := http.StatusBadRequest
		var fe *fault.Error
		if errors.As(err, &fe) {
			msg = publicMessage(fe.Code, fe.Status)
			status = fe.Status
		}
		renderFragment(w, status, "public-proposal", view{
			PublicProposal:      &pp,
			PublicProposalToken: token,
			Error:               msg,
		})
		return
	}
	http.Redirect(w, r, "/proposals/p/"+token+"?approved=1", http.StatusSeeOther)
}

