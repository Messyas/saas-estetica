package web

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"estetica/internal/catalog"
	"estetica/internal/dashboard"
	"estetica/internal/identity"
	"estetica/internal/platform/fault"
)

func (a *app) catalogSuppliesPage(w http.ResponseWriter, r *http.Request) {
	account, ok := a.requireClinic(w, r)
	if !ok {
		return
	}
	loc := dashboard.LoadLocation(account.Timezone)
	todayLocal := time.Now().In(loc).Format("2006-01-02")
	archived := r.URL.Query().Get("status") == "archived"
	allSupplies, err := a.catalog.ListSupplies(r.Context(), account.ClinicID, todayLocal, !archived)
	if err != nil {
		unavailable(w, fault.CodeDatabaseQueryFailed, "supplies.list", err)
		return
	}
	var supplies []catalog.SupplyItem
	if archived {
		for _, s := range allSupplies {
			if !s.Active {
				supplies = append(supplies, s)
			}
		}
	} else {
		supplies = allSupplies
	}
	availLots, err := a.catalog.ListAvailableLots(r.Context(), account.ClinicID, todayLocal)
	if err != nil {
		unavailable(w, fault.CodeDatabaseQueryFailed, "supplies.lots", err)
		return
	}
	movements, err := a.catalog.ListRecentSupplyMovements(r.Context(), account.ClinicID, 25)
	if err != nil {
		unavailable(w, fault.CodeDatabaseQueryFailed, "supplies.movements", err)
		return
	}
	consumeKey, err := newIdempotencyKey()
	if err != nil {
		unavailable(w, fault.CodeDatabaseQueryFailed, "supplies.idempotency_key", err)
		return
	}
	v := a.baseClinicView(account)
	v.Catalog = true
	v.CatalogShowSupplies = true
	v.CatalogArchived = archived
	v.SupplyItems = supplies
	v.AvailableSupplyLots = availLots
	v.SupplyMovements = movements
	v.SupplyIdempotencyKey = consumeKey
	switch r.URL.Query().Get("msg") {
	case "created":
		v.Notice = "Insumo cadastrado."
	case "toggled":
		v.Notice = "Situação do insumo atualizada."
	case "lot_added":
		v.Notice = "Entrada de lote registrada."
	case "consumed":
		v.Notice = "Movimentação de estoque registrada."
	}
	render(w, http.StatusOK, v)
}

func (a *app) catalogSupplyCreate(w http.ResponseWriter, r *http.Request) {
	account, ok := a.requireClinicRole(w, r, "supplies.create", identity.Roles.CanManageTeam)
	if !ok {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if err := r.ParseForm(); err != nil {
		reject(w, fault.CodeInvalidForm, "supplies.create", http.StatusBadRequest)
		return
	}
	minQty := 0
	if raw := strings.TrimSpace(r.PostForm.Get("min_quantity")); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 0 {
			reject(w, fault.CodeInvalidForm, "supplies.create", http.StatusBadRequest)
			return
		}
		minQty = parsed
	}
	if _, err := a.catalog.CreateSupply(r.Context(), account.ClinicID, account.AccountID, catalog.SupplyItemInput{
		Name:        r.PostForm.Get("name"),
		Unit:        r.PostForm.Get("unit"),
		MinQuantity: minQty,
	}); err != nil {
		var fe *fault.Error
		if errors.As(err, &fe) {
			respond(w, fe)
			return
		}
		unavailable(w, fault.CodeDatabaseQueryFailed, "supplies.create", err)
		return
	}
	http.Redirect(w, r, "/catalog/supplies?msg=created", http.StatusSeeOther)
}

func (a *app) catalogSupplyToggle(w http.ResponseWriter, r *http.Request) {
	account, ok := a.requireClinicRole(w, r, "supplies.toggle", identity.Roles.CanManageTeam)
	if !ok {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		reject(w, fault.CodeInvalidForm, "supplies.toggle", http.StatusBadRequest)
		return
	}
	if err := a.catalog.ToggleSupply(r.Context(), account.ClinicID, account.AccountID, id); err != nil {
		var fe *fault.Error
		if errors.As(err, &fe) {
			respond(w, fe)
			return
		}
		unavailable(w, fault.CodeDatabaseQueryFailed, "supplies.toggle", err)
		return
	}
	_ = a.alerts.EvaluateClinic(r.Context(), account.ClinicID, account.Timezone, time.Now())
	http.Redirect(w, r, "/catalog/supplies?msg=toggled", http.StatusSeeOther)
}

func (a *app) catalogSupplyLotAdd(w http.ResponseWriter, r *http.Request) {
	account, ok := a.requireClinicRole(w, r, "supplies.add_lot", identity.Roles.CanManageTeam)
	if !ok {
		return
	}
	supplyID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || supplyID <= 0 {
		reject(w, fault.CodeInvalidForm, "supplies.add_lot", http.StatusBadRequest)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if err := r.ParseForm(); err != nil {
		reject(w, fault.CodeInvalidForm, "supplies.add_lot", http.StatusBadRequest)
		return
	}
	qty, err := strconv.Atoi(strings.TrimSpace(r.PostForm.Get("quantity")))
	if err != nil || qty <= 0 {
		reject(w, fault.CodeInvalidForm, "supplies.add_lot", http.StatusBadRequest)
		return
	}
	var unitCost int64
	if raw := strings.TrimSpace(r.PostForm.Get("unit_cost")); raw != "" {
		parsed, cErr := catalog.ParseMoneyBRL(raw)
		if cErr != nil {
			reject(w, fault.CodeInvalidMoney, "supplies.add_lot", http.StatusBadRequest)
			return
		}
		unitCost = parsed
	}
	if _, err := a.catalog.AddSupplyLot(r.Context(), account.ClinicID, account.AccountID, supplyID, catalog.SupplyLotInput{
		LotCode:         r.PostForm.Get("lot_code"),
		ExpiresOn:       r.PostForm.Get("expires_on"),
		InitialQuantity: qty,
		UnitCostCents:   unitCost,
		Notes:           r.PostForm.Get("notes"),
	}); err != nil {
		var fe *fault.Error
		if errors.As(err, &fe) {
			respond(w, fe)
			return
		}
		unavailable(w, fault.CodeDatabaseQueryFailed, "supplies.add_lot", err)
		return
	}
	_ = a.alerts.EvaluateClinic(r.Context(), account.ClinicID, account.Timezone, time.Now())
	http.Redirect(w, r, "/catalog/supplies?msg=lot_added", http.StatusSeeOther)
}

func (a *app) catalogSupplyConsume(w http.ResponseWriter, r *http.Request) {
	account, ok := a.requireClinicRole(w, r, "supplies.consume", identity.Roles.CanOperate)
	if !ok {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if err := r.ParseForm(); err != nil {
		reject(w, fault.CodeInvalidForm, "supplies.consume", http.StatusBadRequest)
		return
	}
	idemKey := strings.TrimSpace(r.PostForm.Get("idempotency_key"))
	if !isValidIdempotencyKey(idemKey) {
		reject(w, fault.CodeInvalidForm, "supplies.idempotency_key", http.StatusBadRequest)
		return
	}
	lotID, err1 := strconv.ParseInt(strings.TrimSpace(r.PostForm.Get("lot_id")), 10, 64)
	qty, err2 := strconv.Atoi(strings.TrimSpace(r.PostForm.Get("quantity")))
	if err1 != nil || err2 != nil || lotID <= 0 || qty <= 0 {
		reject(w, fault.CodeInvalidForm, "supplies.consume", http.StatusBadRequest)
		return
	}
	kind := strings.TrimSpace(r.PostForm.Get("kind"))
	if kind == "" {
		kind = catalog.SupplyMovementConsume
	}
	loc := dashboard.LoadLocation(account.Timezone)
	if err := a.catalog.ConsumeSupplyLot(r.Context(), account.ClinicID, account.AccountID, catalog.ConsumeSupplyInput{
		LotID:          lotID,
		Quantity:       qty,
		Kind:           kind,
		Reason:         r.PostForm.Get("reason"),
		IdempotencyKey: idemKey,
		TodayLocal:     time.Now().In(loc).Format("2006-01-02"),
	}); err != nil {
		var fe *fault.Error
		if errors.As(err, &fe) {
			respond(w, fe)
			return
		}
		unavailable(w, fault.CodeDatabaseQueryFailed, "supplies.consume", err)
		return
	}
	_ = a.alerts.EvaluateClinic(r.Context(), account.ClinicID, account.Timezone, time.Now())
	http.Redirect(w, r, "/catalog/supplies?msg=consumed", http.StatusSeeOther)
}

func (a *app) appointmentSupplyConsume(w http.ResponseWriter, r *http.Request) {
	account, ok := a.requireClinicRole(w, r, "appointments.consume_supply", identity.Roles.CanOperate)
	if !ok {
		return
	}
	apptID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || apptID <= 0 {
		reject(w, fault.CodeInvalidForm, "appointments.consume_supply", http.StatusBadRequest)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if err := r.ParseForm(); err != nil {
		reject(w, fault.CodeInvalidForm, "appointments.consume_supply", http.StatusBadRequest)
		return
	}
	idemKey := strings.TrimSpace(r.PostForm.Get("idempotency_key"))
	if !isValidIdempotencyKey(idemKey) {
		reject(w, fault.CodeInvalidForm, "supplies.idempotency_key", http.StatusBadRequest)
		return
	}
	lotID, err1 := strconv.ParseInt(strings.TrimSpace(r.PostForm.Get("lot_id")), 10, 64)
	qty, err2 := strconv.Atoi(strings.TrimSpace(r.PostForm.Get("quantity")))
	if err1 != nil || err2 != nil || lotID <= 0 || qty <= 0 {
		reject(w, fault.CodeInvalidForm, "appointments.consume_supply", http.StatusBadRequest)
		return
	}
	loc := dashboard.LoadLocation(account.Timezone)
	if err := a.catalog.ConsumeSupplyLot(r.Context(), account.ClinicID, account.AccountID, catalog.ConsumeSupplyInput{
		LotID:          lotID,
		Quantity:       qty,
		Kind:           catalog.SupplyMovementConsume,
		AppointmentID:  apptID,
		Reason:         "Aplicado no atendimento #" + strconv.FormatInt(apptID, 10),
		IdempotencyKey: idemKey,
		TodayLocal:     time.Now().In(loc).Format("2006-01-02"),
	}); err != nil {
		var fe *fault.Error
		if errors.As(err, &fe) {
			respond(w, fe)
			return
		}
		unavailable(w, fault.CodeDatabaseQueryFailed, "appointments.consume_supply", err)
		return
	}
	_ = a.alerts.EvaluateClinic(r.Context(), account.ClinicID, account.Timezone, time.Now())
	if r.Header.Get("HX-Request") == "true" {
		v, vErr := a.buildAppointmentDetailView(r, account, apptID, r.PostForm.Get("filter_view"), r.PostForm.Get("filter_date"), 0)
		if vErr != nil {
			unavailable(w, fault.CodeDatabaseQueryFailed, "appointments.detail", vErr)
			return
		}
		v.Notice = "Insumo baixado do estoque."
		setHXTriggerAfterSwap(w, false, "Insumo baixado do estoque.", "success")
		renderFragment(w, http.StatusOK, "appointment-detail-card", v)
		return
	}
	http.Redirect(w, r, "/appointments/"+strconv.FormatInt(apptID, 10), http.StatusSeeOther)
}

