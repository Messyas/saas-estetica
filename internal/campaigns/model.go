// Package campaigns owns annual campaign planning, recurrence generation,
// eligibility evaluation, unique task materialization, and campaign attribution results.
package campaigns

import "time"

const (
	ObjectiveRecoverClients = "recover_clients"
	ObjectiveFillSlots      = "fill_slots"
	ObjectiveRepurchase     = "repurchase"

	StatusDraft     = "draft"
	StatusScheduled = "scheduled"
	StatusActive    = "active"
	StatusPaused    = "paused"
	StatusEnded     = "ended"

	RecurrenceOnce    = "once"
	RecurrenceMonthly = "monthly"
	RecurrenceYearly  = "yearly"

	TaskPending   = "pending"
	TaskOpened    = "opened"
	TaskSent      = "sent"
	TaskSkipped   = "skipped"
	TaskCancelled = "cancelled"
)

type Campaign struct {
	ID                  int64
	ClinicID            int64
	Name                string
	Objective           string
	Status              string
	StartsOn            string
	EndsOn              string
	Recurrence          string
	RecurrenceDay       int
	SeriesEndsOn        string
	InactiveDays        int
	IncludeNeverVisited bool
	OwnerProfessionalID int64
	OwnerName           string
	Channel             string
	TemplateID          int64
	TemplateTitle       string
	ContactWindowStart  string
	ContactWindowEnd    string
	CreatedAt           time.Time
	UpdatedAt           time.Time
}

type CampaignInput struct {
	Name                string
	Objective           string
	StartsOn            string
	EndsOn              string
	Recurrence          string
	RecurrenceDay       int
	SeriesEndsOn        string
	InactiveDays        int
	IncludeNeverVisited bool
	OwnerProfessionalID int64
	Channel             string
	TemplateID          int64
	ContactWindowStart  string
	ContactWindowEnd    string
}

type Occurrence struct {
	ID               int64
	CampaignID       int64
	OccurrenceDate   string
	OccurrenceKey    string
	Status           string
	EligibleSnapshot int
}

type EligibleClient struct {
	ID        int64
	Name      string
	PhoneE164 string
	Email     string
}

type Task struct {
	ID              int64
	CampaignID      int64
	OccurrenceID    int64
	ClientID        int64
	ClientName      string
	ClientPhone     string
	ClientEmail     string
	Channel         string
	Status          string
	SkipReason      string
	TemplateVersion int
	OpenedAt        *time.Time
	SentAt          *time.Time
}

type TaskPage struct {
	Items      []Task
	Limit      int
	HasPrev    bool
	HasNext    bool
	PrevCursor string
	NextCursor string
}

type Results struct {
	CampaignID             int64
	EligibleSnapshot       int
	PendingTasks           int
	WhatsAppOpens          int
	DeclaredSends          int
	AcceptedEmails         int
	AttributedAppointments int
	AttributedPresences    int
	DistinctBuyers         int
	AttributedRevenueCents int64
}

var allowedTransitions = map[string][]string{
	StatusDraft:     {StatusScheduled, StatusActive, StatusEnded},
	StatusScheduled: {StatusActive, StatusPaused, StatusEnded},
	StatusActive:    {StatusPaused, StatusEnded},
	StatusPaused:    {StatusActive, StatusEnded},
}

func CanTransition(from, to string) bool {
	for _, s := range allowedTransitions[from] {
		if s == to {
			return true
		}
	}
	return false
}

func AllowedTransitions(from string) []string {
	out := make([]string, len(allowedTransitions[from]))
	copy(out, allowedTransitions[from])
	return out
}
