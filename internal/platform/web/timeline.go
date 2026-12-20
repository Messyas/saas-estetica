package web

import (
	"net/http"
	"net/url"
	"time"

	"estetica/internal/clients"
	"estetica/internal/identity"
	"estetica/internal/platform/fault"
)

type timelineRow struct {
	clients.TimelineEvent
	Title, LocalTime, Timestamp string
}
type timelineView struct {
	Items              []timelineRow
	Filters            []clientSection
	Kind, Newer, Older string
}

func eventTitle(event clients.TimelineEvent) string {
	if event.Source == 2 {
		return "Agendamento · " + stateLabel(event.Action)
	}
	switch event.Action {
	case "client.created":
		return "Cadastro criado"
	case "client.updated":
		return "Cadastro atualizado"
	case "client.archived":
		return "Cadastro arquivado"
	case "client.restored":
		return "Cadastro reativado"
	case "sale":
		return "Venda confirmada"
	case "payment":
		return "Pagamento recebido"
	case "return":
		return "Devolução registrada"
	case "refund":
		return "Valor reembolsado"
	case "package":
		return "Sessão de pacote utilizada"
	}
	return "Movimentação"
}

func (a *app) clientTimeline(r *http.Request, account identity.AccountSummary, id int64, loc *time.Location) (timelineView, error) {
	q := r.URL.Query()
	var v timelineView
	for _, key := range []string{"kind", "after", "before"} {
		if len(q[key]) > 1 {
			return v, fault.New(fault.CodeInvalidForm, "clients.timeline.parameters", 400, nil)
		}
	}
	v.Kind = q.Get("kind")
	if v.Kind == "" {
		v.Kind = "all"
	}
	finance := account.Roles.CanAccessFinance()
	page, err := a.clients.Timeline(r.Context(), a.pager, clients.TimelineRequest{
		Clinic: account.ClinicID, Account: account.AccountID, Client: id, Finance: finance,
		Role: roleScope(account.Roles), Kind: v.Kind, After: q.Get("after"), Before: q.Get("before"),
	})
	if err != nil {
		return v, err
	}
	v.Filters = []clientSection{{"all", "Tudo"}, {"profile", "Cadastro"}, {"visits", "Agenda"}}
	if finance {
		v.Filters = append(v.Filters, clientSection{"finance", "Financeiro"})
	}
	for _, event := range page.Items {
		at := event.At.In(loc)
		v.Items = append(v.Items, timelineRow{TimelineEvent: event, Title: eventTitle(event), LocalTime: at.Format("02/01/2006 · 15:04"), Timestamp: at.Format(time.RFC3339)})
	}
	// The same query string is used for the full page and its sheet fragment.
	link := func(direction, token string) string {
		if token == "" {
			return ""
		}
		return "?section=timeline&" + url.Values{"kind": {v.Kind}, direction: {token}}.Encode()
	}
	v.Newer = link("before", page.Previous)
	v.Older = link("after", page.Next)
	return v, nil
}
