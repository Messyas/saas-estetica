// Package alerts owns operational alert generation, deduplication, snoozing, and resolution.
package alerts

import "time"

const (
	StatusOpen     = "open"
	StatusSnoozed  = "snoozed"
	StatusResolved = "resolved"

	RuleReturnDue        = "return_due"
	RuleNoShow           = "no_show"
	RuleNoBuyMonth       = "no_buy_month"
	RulePaymentOverdue   = "payment_overdue"
	RuleCampaignTaskOpen = "campaign_task_open"
	RuleMissingEmail     = "missing_email"
	RuleEmailFailed      = "email_failed"
	RuleEmailUnknown     = "email_unknown"
	RuleSupplyLowStock   = "supply_low_stock"
	RuleSupplyExpiring   = "supply_expiring"
)

type Alert struct {
	ID                  int64
	ClinicID            int64
	RuleKey             string
	OccurrenceKey       string
	EntityType          string
	EntityID            int64
	OwnerProfessionalID int64
	Reason              string
	DueAt               *time.Time
	Status              string
	SnoozedUntil        *time.Time
	ResolvedAt          *time.Time
	ResolvedReason      string
	ReadAt              *time.Time
	CreatedAt           time.Time
}

type UpsertInput struct {
	RuleKey             string
	OccurrenceKey       string
	EntityType          string
	EntityID            int64
	OwnerProfessionalID int64
	Reason              string
	DueAt               *time.Time
}

type Filter struct {
	Status         string // "open", "snoozed", "resolved", "all"
	RuleKey        string
	ProfessionalID int64
	Limit          int
	Dir            string
	Cursor         string
}

type Page struct {
	Items      []Alert
	Limit      int
	HasPrev    bool
	HasNext    bool
	PrevCursor string
	NextCursor string
}
