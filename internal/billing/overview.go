package billing

import (
	"context"
	"estetica/internal/platform/fault"
	"time"
)

// ClientOverview is a current snapshot. Only purchases use the clinic month.
// Open installments and package balances are the live transaction counters.
type ClientOverview struct {
	Purchased, Open, Overdue, Remaining int64
	OverdueSale, NextSale               int64
	NextDue, Month                      string
}

func (s Store) Overview(ctx context.Context, clinic, client int64, now time.Time) (ClientOverview, error) {
	start := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())
	out := ClientOverview{Month: now.Format("01/2006")}
	err := s.db.QueryRowContext(ctx, `WITH owned AS (
 SELECT id,net_cents,confirmed_at FROM sales WHERE clinic_id=$1 AND client_id=$2 AND status='confirmed' AND confirmed_at<=$3
 ), monthly AS (
 SELECT s.id,s.net_cents-coalesce(sum(a.amount_cents),0) AS amount FROM owned s
 LEFT JOIN financial_adjustments a ON a.clinic_id=$1 AND a.sale_id=s.id AND a.kind='return' AND a.effective_at<=$3
 WHERE s.confirmed_at>=$4 GROUP BY s.id,s.net_cents
 ), outstanding AS (
 SELECT i.sale_id,i.id,i.due_on,i.amount_cents-i.paid_cents-i.cancelled_cents AS balance
 FROM installments i JOIN owned s ON s.id=i.sale_id
 WHERE i.clinic_id=$1 AND i.amount_cents>i.paid_cents+i.cancelled_cents
 ), upcoming AS (
 SELECT sale_id,due_on FROM outstanding WHERE due_on>=$5::date ORDER BY due_on,id LIMIT 1
 )
 SELECT coalesce((SELECT sum(amount) FROM monthly),0),
 coalesce(sum(balance),0), coalesce(sum(balance) FILTER(WHERE due_on<$5::date),0),
 coalesce((SELECT sale_id FROM outstanding WHERE due_on<$5::date ORDER BY due_on,id LIMIT 1),0),
 coalesce((SELECT sale_id FROM upcoming),0),coalesce((SELECT to_char(due_on,'DD/MM/YYYY') FROM upcoming),''),
 coalesce((SELECT sum(e.remaining_sessions) FROM package_entitlements e JOIN owned s ON e.sale_id=s.id
 WHERE e.clinic_id=$1 AND e.client_id=$2),0)
 FROM outstanding`, clinic, client, now, start, now.Format(time.DateOnly)).Scan(&out.Purchased, &out.Open, &out.Overdue, &out.OverdueSale, &out.NextSale, &out.NextDue, &out.Remaining)
	if err != nil {
		return ClientOverview{}, fault.New(fault.CodeDatabaseQueryFailed, "billing.client_overview", 503, err)
	}
	return out, nil
}
