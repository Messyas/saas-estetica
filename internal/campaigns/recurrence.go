package campaigns

import (
	"fmt"
	"time"

	"estetica/internal/platform/fault"
)

type PlannedOccurrence struct {
	Date string
	Key  string
}

func daysInMonth(year int, month time.Month) int {
	return time.Date(year, month+1, 0, 0, 0, 0, 0, time.UTC).Day()
}

// GenerateOccurrences produces deterministic local dates for a campaign series.
// For monthly recurrence on day 29-31, months without that day are skipped per MVP spec.
func GenerateOccurrences(startsOn, endsOn, seriesEndsOn, recurrence string, recurrenceDay int) ([]PlannedOccurrence, error) {
	const op = "campaigns.generate_occurrences"
	start, err := time.Parse("2006-01-02", startsOn)
	if err != nil {
		return nil, fault.New(fault.CodeInvalidForm, op, 400, err)
	}
	end, err := time.Parse("2006-01-02", endsOn)
	if err != nil || end.Before(start) {
		return nil, fault.New(fault.CodeInvalidForm, op, 400, err)
	}
	limit := end
	if seriesEndsOn != "" {
		seriesEnd, err := time.Parse("2006-01-02", seriesEndsOn)
		if err != nil || seriesEnd.Before(start) {
			return nil, fault.New(fault.CodeInvalidForm, op, 400, err)
		}
		limit = seriesEnd
	}

	switch recurrence {
	case "", RecurrenceOnce:
		ds := start.Format("2006-01-02")
		return []PlannedOccurrence{{Date: ds, Key: "once:" + ds}}, nil
	case RecurrenceMonthly:
		day := recurrenceDay
		if day <= 0 {
			day = start.Day()
		}
		if day < 1 || day > 31 {
			return nil, fault.New(fault.CodeInvalidForm, op, 400, nil)
		}
		var out []PlannedOccurrence
		y, m := start.Year(), start.Month()
		for i := 0; i < 120; i++ {
			if day <= daysInMonth(y, m) {
				cand := time.Date(y, m, day, 0, 0, 0, 0, time.UTC)
				if cand.After(limit) {
					break
				}
				if !cand.Before(start) {
					ds := cand.Format("2006-01-02")
					out = append(out, PlannedOccurrence{Date: ds, Key: fmt.Sprintf("monthly:%s", ds)})
				}
			} else {
				// Stop once month start exceeds limit.
				if time.Date(y, m, 1, 0, 0, 0, 0, time.UTC).After(limit) {
					break
				}
			}
			m++
			if m > 12 {
				m = 1
				y++
			}
		}
		return out, nil
	case RecurrenceYearly:
		var out []PlannedOccurrence
		for y := start.Year(); y <= limit.Year(); y++ {
			if int(start.Month()) == 2 && start.Day() == 29 && daysInMonth(y, time.February) < 29 {
				continue
			}
			cand := time.Date(y, start.Month(), start.Day(), 0, 0, 0, 0, time.UTC)
			if cand.Before(start) {
				continue
			}
			if cand.After(limit) {
				break
			}
			ds := cand.Format("2006-01-02")
			out = append(out, PlannedOccurrence{Date: ds, Key: fmt.Sprintf("yearly:%s", ds)})
		}
		return out, nil
	default:
		return nil, fault.New(fault.CodeInvalidForm, op, 400, nil)
	}
}
