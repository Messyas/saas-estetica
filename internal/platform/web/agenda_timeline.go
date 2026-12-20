package web

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"
	"unicode"

	"estetica/internal/appointments"
	"estetica/internal/catalog"
)

const (
	timelineDefaultStartHour = 7
	timelineDefaultEndHour   = 20
	timelinePxPerMin         = 1.6
	timelineMinBlockPx       = 36
)

type TimelineHour struct {
	Hour  int
	Label string
	TopPx int
}

type TimelineSlot struct {
	TimeValue string
	Label     string
	TopPx     int
}

type TimelineBlock struct {
	ID              int64
	ClientName      string
	ServiceName     string
	ProfessionalID  int64
	TimeLabel       string
	DurationMinutes int
	Status          string
	TopPx           int
	HeightPx        int
	LaneIndex       int
	LaneCount       int
	startMin        int
	endMin          int
}

type TimelineColumn struct {
	ProfessionalID int64
	Name           string
	Initials       string
	Count          int
	Blocks         []TimelineBlock
	Slots          []TimelineSlot
}

type AgendaDayTimeline struct {
	Date          string
	TimeZone      string
	IsToday       bool
	StartHour     int
	EndHour       int
	StartMin      int
	TotalHeightPx int
	PxPerMin      string
	Hours         []TimelineHour
	Columns       []TimelineColumn
}

type WeekDayColumn struct {
	Date         string
	DateLabel    string
	WeekdayShort string
	IsToday      bool
	Items        []AgendaRow
}

type AgendaWeekTimeline struct {
	Days []WeekDayColumn
}

var weekdayShortPT = [7]string{"Dom", "Seg", "Ter", "Qua", "Qui", "Sex", "Sáb"}

func nameInitials(name string) string {
	parts := strings.Fields(strings.TrimSpace(name))
	var cleaned []string
	for _, p := range parts {
		low := strings.ToLower(strings.TrimSuffix(p, "."))
		if low == "dr" || low == "dra" || low == "sr" || low == "sra" || low == "prof" {
			continue
		}
		cleaned = append(cleaned, p)
	}
	if len(cleaned) == 0 {
		cleaned = parts
	}
	if len(cleaned) == 0 {
		return "?"
	}
	firstLetter := func(s string) string {
		for _, r := range s {
			if unicode.IsLetter(r) || unicode.IsDigit(r) {
				return strings.ToUpper(string(r))
			}
		}
		return ""
	}
	if len(cleaned) == 1 {
		runes := []rune(cleaned[0])
		if len(runes) >= 2 {
			return strings.ToUpper(string(runes[:2]))
		}
		return strings.ToUpper(string(runes))
	}
	return firstLetter(cleaned[0]) + firstLetter(cleaned[len(cleaned)-1])
}

func buildDayTimeline(day time.Time, dateStr string, isToday bool, profs []catalog.Professional, filterProfID int64, items []appointments.Appointment, loc *time.Location) AgendaDayTimeline {
	startHour := timelineDefaultStartHour
	endHour := timelineDefaultEndHour

	dayStart := time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, loc)
	dayEnd := dayStart.AddDate(0, 0, 1)

	for _, it := range items {
		ls := it.StartAt.In(loc)
		le := it.EndAt.In(loc)
		if ls.Before(dayStart) {
			ls = dayStart
		}
		if le.After(dayEnd) {
			le = dayEnd
		}
		sm := ls.Hour()*60 + ls.Minute()
		em := le.Hour()*60 + le.Minute()
		if le.Equal(dayEnd) {
			em = 24 * 60
		}
		if sm/60 < startHour {
			startHour = sm / 60
		}
		eh := (em + 59) / 60
		if eh > endHour {
			endHour = eh
		}
	}
	if startHour < 0 {
		startHour = 0
	}
	if endHour > 24 {
		endHour = 24
	}
	if endHour <= startHour {
		endHour = startHour + 1
	}

	startMin := startHour * 60
	totalHeight := int(math.Round(float64((endHour-startHour)*60) * timelinePxPerMin))

	hours := make([]TimelineHour, 0, endHour-startHour)
	for h := startHour; h < endHour; h++ {
		hours = append(hours, TimelineHour{
			Hour:  h,
			Label: fmt.Sprintf("%02d:00", h),
			TopPx: int(math.Round(float64((h-startHour)*60) * timelinePxPerMin)),
		})
	}

	slots := make([]TimelineSlot, 0, (endHour-startHour)*2)
	for m := startHour * 60; m < endHour*60; m += 30 {
		tv := fmt.Sprintf("%02d:%02d", m/60, m%60)
		slots = append(slots, TimelineSlot{
			TimeValue: tv,
			Label:     tv,
			TopPx:     int(math.Round(float64(m-startMin) * timelinePxPerMin)),
		})
	}

	// Build columns for active professionals (or filtered professional).
	colByProf := make(map[int64]int)
	var cols []TimelineColumn
	for _, p := range profs {
		if filterProfID > 0 && p.ID != filterProfID {
			continue
		}
		colByProf[p.ID] = len(cols)
		cols = append(cols, TimelineColumn{
			ProfessionalID: p.ID,
			Name:           p.Name,
			Initials:       nameInitials(p.Name),
			Slots:          slots,
		})
	}
	// Ensure appointments belonging to an archived professional still appear in a column.
	for _, it := range items {
		if _, ok := colByProf[it.ProfessionalID]; !ok {
			if filterProfID > 0 && it.ProfessionalID != filterProfID {
				continue
			}
			colByProf[it.ProfessionalID] = len(cols)
			cols = append(cols, TimelineColumn{
				ProfessionalID: it.ProfessionalID,
				Name:           it.ProfessionalName,
				Initials:       nameInitials(it.ProfessionalName),
			})
		}
	}

	for _, it := range items {
		idx, ok := colByProf[it.ProfessionalID]
		if !ok {
			continue
		}
		ls := it.StartAt.In(loc)
		le := it.EndAt.In(loc)
		trueDuration := int(math.Round(it.EndAt.Sub(it.StartAt).Minutes()))
		if trueDuration < 1 {
			trueDuration = 1
		}
		visStart := ls
		visEnd := le
		if visStart.Before(dayStart) {
			visStart = dayStart
		}
		if visEnd.After(dayEnd) {
			visEnd = dayEnd
		}
		sm := visStart.Hour()*60 + visStart.Minute()
		em := visEnd.Hour()*60 + visEnd.Minute()
		if visEnd.Equal(dayEnd) {
			em = 24 * 60
		}
		if em <= sm {
			em = sm + 15
		}
		topPx := int(math.Round(float64(sm-startMin) * timelinePxPerMin))
		heightPx := int(math.Round(float64(em-sm) * timelinePxPerMin))
		if heightPx < timelineMinBlockPx {
			heightPx = timelineMinBlockPx
		}
		totalHeight = max(totalHeight, topPx+heightPx)
		cols[idx].Blocks = append(cols[idx].Blocks, TimelineBlock{
			ID:              it.ID,
			ClientName:      it.ClientName,
			ServiceName:     it.ServiceName,
			ProfessionalID:  it.ProfessionalID,
			TimeLabel:       ls.Format("15:04") + "–" + le.Format("15:04"),
			DurationMinutes: trueDuration,
			Status:          it.Status,
			TopPx:           topPx,
			HeightPx:        heightPx,
			LaneIndex:       0,
			LaneCount:       1,
			startMin:        sm,
			endMin:          em,
		})
		cols[idx].Count++
	}

	for i := range cols {
		col := &cols[i]
		assignOverlapLanes(col.Blocks)
		// The visible minimum height is independent of the booking interval.
		// Offer only unoccupied starts. The server validates the full duration.
		if len(col.Slots) > 0 {
			free := make([]TimelineSlot, 0, len(slots))
			for j, slot := range slots {
				minute := startMin + j*30
				occupied := false
				for _, block := range col.Blocks {
					if block.startMin > minute {
						break
					}
					if block.endMin > minute && block.Status != appointments.StatusCancelled && block.Status != appointments.StatusRescheduled && block.Status != appointments.StatusNoShow {
						occupied = true
						break
					}
				}
				if !occupied {
					free = append(free, slot)
				}
			}
			col.Slots = free
		}
	}

	return AgendaDayTimeline{
		Date:          dateStr,
		TimeZone:      loc.String(),
		IsToday:       isToday,
		StartHour:     startHour,
		EndHour:       endHour,
		StartMin:      startMin,
		TotalHeightPx: totalHeight,
		PxPerMin:      fmt.Sprintf("%.1f", timelinePxPerMin),
		Hours:         hours,
		Columns:       cols,
	}
}

func (b TimelineBlock) bottomPx() int { return b.TopPx + b.HeightPx }

func assignOverlapLanes(blocks []TimelineBlock) {
	if len(blocks) <= 1 {
		return
	}
	sort.Slice(blocks, func(i, j int) bool {
		if blocks[i].TopPx != blocks[j].TopPx {
			return blocks[i].TopPx < blocks[j].TopPx
		}
		if blocks[i].bottomPx() != blocks[j].bottomPx() {
			return blocks[i].bottomPx() < blocks[j].bottomPx()
		}
		return blocks[i].ID < blocks[j].ID
	})

	clusterStart := 0
	clusterBottom := blocks[0].bottomPx()
	for i := 1; i <= len(blocks); i++ {
		if i < len(blocks) && blocks[i].TopPx < clusterBottom {
			if blocks[i].bottomPx() > clusterBottom {
				clusterBottom = blocks[i].bottomPx()
			}
			continue
		}
		// Assign lanes inside blocks[clusterStart:i].
		var laneEnds []int
		for j := clusterStart; j < i; j++ {
			placed := -1
			for l, bottom := range laneEnds {
				if bottom <= blocks[j].TopPx {
					placed = l
					laneEnds[l] = blocks[j].bottomPx()
					break
				}
			}
			if placed == -1 {
				placed = len(laneEnds)
				laneEnds = append(laneEnds, blocks[j].bottomPx())
			}
			blocks[j].LaneIndex = placed
		}
		lanes := len(laneEnds)
		if lanes < 1 {
			lanes = 1
		}
		for j := clusterStart; j < i; j++ {
			blocks[j].LaneCount = lanes
		}
		if i < len(blocks) {
			clusterStart = i
			clusterBottom = blocks[i].bottomPx()
		}
	}
}

func buildWeekTimeline(startDay time.Time, todayStr string, items []appointments.Appointment, loc *time.Location) AgendaWeekTimeline {
	days := make([]WeekDayColumn, 7)
	indexByDate := make(map[string]int, 7)
	for i := 0; i < 7; i++ {
		d := startDay.AddDate(0, 0, i)
		ds := d.Format("2006-01-02")
		indexByDate[ds] = i
		days[i] = WeekDayColumn{
			Date:         ds,
			DateLabel:    d.Format("02/01"),
			WeekdayShort: weekdayShortPT[int(d.Weekday())],
			IsToday:      ds == todayStr,
		}
	}
	for _, it := range items {
		ls := it.StartAt.In(loc)
		le := it.EndAt.In(loc)
		ds := ls.Format("2006-01-02")
		idx, ok := indexByDate[ds]
		if !ok {
			continue
		}
		days[idx].Items = append(days[idx].Items, AgendaRow{
			ID:               it.ID,
			DateLabel:        ls.Format("02/01"),
			TimeLabel:        ls.Format("15:04") + "–" + le.Format("15:04"),
			ClientName:       it.ClientName,
			ServiceName:      it.ServiceName,
			ProfessionalName: it.ProfessionalName,
			Status:           it.Status,
		})
	}
	return AgendaWeekTimeline{Days: days}
}
