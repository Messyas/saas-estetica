// Package appointments owns scheduling, collision protection, attendance, and state history.
package appointments

import "time"

const (
	StatusScheduled   = "scheduled"
	StatusConfirmed   = "confirmed"
	StatusWaiting     = "waiting"
	StatusInProgress  = "in_progress"
	StatusCompleted   = "completed"
	StatusCancelled   = "cancelled"
	StatusNoShow      = "no_show"
	StatusRescheduled = "rescheduled"
)

type BookInput struct {
	ClientID         int64
	ProfessionalID   int64
	ServiceID        int64
	SourceCampaignID int64
	StartAt          time.Time
	EndAt            time.Time
	Notes            string
	IdempotencyKey   string
}

type Appointment struct {
	ID               int64
	ClinicID         int64
	ClientID         int64
	ClientName       string
	ClientArchived   bool
	ProfessionalID   int64
	ProfessionalName string
	ServiceID        int64
	ServiceName      string
	PreviousID       int64
	StartAt          time.Time
	EndAt            time.Time
	Status           string
	CameAt           *time.Time
	Notes            string
}

type Event struct {
	ID         int64
	FromStatus string
	ToStatus   string
	Note       string
	OccurredAt time.Time
}

var allowedTransitions = map[string][]string{
	StatusScheduled:  {StatusConfirmed, StatusWaiting, StatusCancelled, StatusNoShow},
	StatusConfirmed:  {StatusWaiting, StatusCancelled, StatusNoShow},
	StatusWaiting:    {StatusInProgress, StatusCancelled},
	StatusInProgress: {StatusCompleted},
}

func CanTransition(from, to string) bool {
	for _, allowed := range allowedTransitions[from] {
		if allowed == to {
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

func IsTerminal(status string) bool {
	return status == StatusCompleted || status == StatusCancelled || status == StatusNoShow || status == StatusRescheduled
}

func CanEditDetails(status string) bool {
	return status == StatusScheduled || status == StatusConfirmed
}
