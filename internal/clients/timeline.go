package clients

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"estetica/internal/platform/fault"
	"estetica/internal/platform/pagination"
)

type TimelineEvent struct {
	At                                   time.Time
	Source, ID, Reference, Actor, Amount int64
	Action                               string
}

type TimelinePage struct {
	Items          []TimelineEvent
	Next, Previous string
}

type TimelineRequest struct {
	Clinic, Client, Account   int64
	Finance                   bool
	Role, Kind, After, Before string
}

// Source numbers are part of the cursor ordering. Never renumber existing sources.
// Every branch projects only structural metadata. Free text and care data stay out.
type eventSource struct {
	rank                      int
	kind, stamp, fields, from string
}

var eventSources = []eventSource{
	{1, "profile", "e.created_at", "e.action,e.resource_id,e.actor_account_id,0::bigint",
		`audit_events e WHERE e.clinic_id=$1 AND e.resource_id=$2 AND e.resource_type='client'
 AND e.action IN ('client.created','client.updated','client.archived','client.restored')`},
	{2, "visits", "e.occurred_at", "e.to_status,e.appointment_id,e.actor_account_id,0::bigint",
		`appointment_events e JOIN appointments a ON (a.clinic_id,a.id)=(e.clinic_id,e.appointment_id)
 WHERE e.clinic_id=$1 AND a.client_id=$2`},
	{3, "finance", "e.confirmed_at", `'sale',e.id,(SELECT au.actor_account_id FROM audit_events au
 WHERE au.clinic_id=e.clinic_id AND au.resource_type='sale' AND au.resource_id=e.id
 AND au.action='sale.confirmed' ORDER BY au.id LIMIT 1),e.net_cents`,
		`sales e WHERE e.clinic_id=$1 AND e.client_id=$2 AND e.status='confirmed' AND e.confirmed_at IS NOT NULL`},
	{4, "finance", "e.received_at", "'payment',e.sale_id,e.actor_account_id,e.amount_cents",
		`payments e JOIN sales s ON (s.clinic_id,s.id)=(e.clinic_id,e.sale_id)
 WHERE e.clinic_id=$1 AND s.client_id=$2 AND s.status='confirmed'`},
	{5, "finance", "e.effective_at", "e.kind,e.sale_id,e.actor_account_id,e.amount_cents",
		`financial_adjustments e JOIN sales s ON (s.clinic_id,s.id)=(e.clinic_id,e.sale_id)
 WHERE e.clinic_id=$1 AND s.client_id=$2 AND s.status='confirmed'`},
	{6, "finance", "e.used_at", "'package',p.sale_id,e.actor_account_id,0::bigint",
		`package_uses e JOIN package_entitlements p ON (p.clinic_id,p.id)=(e.clinic_id,e.entitlement_id)
 WHERE e.clinic_id=$1 AND p.client_id=$2`},
}

// SQL fragments come only from the static registry. Filtering happens before
// limiting each branch so excluded events never affect page boundaries.
func timelineSQL(r TimelineRequest, reverse, anchored bool) string {
	op, order := "<", "DESC"
	if reverse {
		op, order = ">", "ASC"
	}
	orderBy := " ORDER BY 1 " + order + ", 2 " + order + ", 3 " + order + " LIMIT $3"
	var parts []string
	for _, src := range eventSources {
		if (!r.Finance && src.kind == "finance") || (r.Kind != "all" && r.Kind != src.kind) {
			continue
		}
		branch := fmt.Sprintf("SELECT %s,%d,e.id,%s FROM %s", src.stamp, src.rank, src.fields, src.from)
		if anchored {
			branch += fmt.Sprintf(" AND (%s,%d,e.id) %s ($4::timestamptz,$5::integer,$6::bigint)", src.stamp, src.rank, op)
		}
		parts = append(parts, "("+branch+orderBy+")")
	}
	if len(parts) == 1 {
		return parts[0]
	}
	return strings.Join(parts, " UNION ALL ") + orderBy
}

func (r TimelineRequest) scope(direction string) pagination.Scope {
	return pagination.Scope{ClinicID: r.Clinic, List: "clients.timeline.v1", RoleScope: r.Role, Sort: "recent." + direction,
		FilterHash: pagination.FilterHash(map[string]string{"client": strconv.FormatInt(r.Client, 10), "account": strconv.FormatInt(r.Account, 10), "kind": r.Kind, "finance": strconv.FormatBool(r.Finance)})}
}

func (s Store) Timeline(ctx context.Context, codec pagination.Codec, r TimelineRequest) (TimelinePage, error) {
	var page TimelinePage
	switch r.Kind {
	case "":
		r.Kind = "all"
	case "all", "profile", "visits":
	case "finance":
		if !r.Finance {
			return page, fault.New(fault.CodeForbidden, "clients.timeline.finance", 403, nil)
		}
	default:
		return page, fault.New(fault.CodeInvalidForm, "clients.timeline.filter", 400, nil)
	}
	req, err := pagination.ParseRequest("", "recent", r.After, r.Before, []string{"recent"})
	if err != nil {
		return page, err
	}
	args := []any{r.Clinic, r.Client, req.Limit + 1}
	if req.Cursor != "" {
		anchor, e := codec.Decode(r.scope(req.Dir), req.Cursor)
		if e != nil {
			return page, e
		}
		rank, e := strconv.Atoi(anchor.Text)
		if e != nil || anchor.Time.IsZero() || anchor.ID <= 0 {
			return page, fault.New(fault.CodeInvalidCursor, "clients.timeline.cursor", 400, e)
		}
		args = append(args, anchor.Time, rank, anchor.ID)
	}
	reverse := req.Dir == "before"
	rows, err := s.db.QueryContext(ctx, timelineSQL(r, reverse, req.Cursor != ""), args...)
	if err != nil {
		return page, fault.New(fault.CodeDatabaseQueryFailed, "clients.timeline.query", 503, err)
	}
	defer rows.Close()
	for rows.Next() {
		var event TimelineEvent
		var actor *int64
		if err := rows.Scan(&event.At, &event.Source, &event.ID, &event.Action, &event.Reference, &actor, &event.Amount); err != nil {
			return page, fault.New(fault.CodeDatabaseQueryFailed, "clients.timeline.scan", 503, err)
		}
		if actor != nil {
			event.Actor = *actor
		}
		page.Items = append(page.Items, event)
	}
	if err := rows.Err(); err != nil {
		return page, fault.New(fault.CodeDatabaseQueryFailed, "clients.timeline.rows", 503, err)
	}
	if len(page.Items) == 0 {
		return page, nil
	}
	extra := len(page.Items) > req.Limit
	if extra {
		page.Items = page.Items[:req.Limit]
	}
	if reverse {
		slices.Reverse(page.Items)
	}
	encode := func(direction string, e TimelineEvent) (string, error) {
		return codec.Encode(r.scope(direction), pagination.Cursor{Time: e.At, Text: strconv.FormatInt(e.Source, 10), ID: e.ID})
	}
	if reverse || extra {
		page.Next, err = encode("after", page.Items[len(page.Items)-1])
		if err != nil {
			return page, err
		}
	}
	if (!reverse && req.Cursor != "") || (reverse && extra) {
		page.Previous, err = encode("before", page.Items[0])
	}
	return page, err
}
