package web

import (
	"testing"
	"time"

	"estetica/internal/appointments"
	"estetica/internal/catalog"
	"estetica/internal/dashboard"
)

func TestBuildAgendaTimelinePositioningAndLanes(t *testing.T) {
	loc := dashboard.LoadLocation("America/Manaus")
	day := time.Date(2026, 12, 20, 0, 0, 0, 0, loc)

	profs := []catalog.Professional{
		{ID: 1, Name: "Dra. Beatriz Almeida", Active: true},
		{ID: 2, Name: "Dra. Fernanda Costa", Active: true},
	}
	items := []appointments.Appointment{
		{
			ID: 10, ClientName: "Ana Carolina", ServiceName: "Limpeza",
			ProfessionalID: 1, ProfessionalName: "Dra. Beatriz Almeida", Status: appointments.StatusConfirmed,
			StartAt: time.Date(2026, 12, 20, 9, 0, 0, 0, loc).UTC(),
			EndAt:   time.Date(2026, 12, 20, 10, 0, 0, 0, loc).UTC(),
		},
		{
			// Overlapping cancelled slot on same professional -> separate visual lane
			ID: 11, ClientName: "Maria Jose", ServiceName: "Peeling",
			ProfessionalID: 1, ProfessionalName: "Dra. Beatriz Almeida", Status: appointments.StatusCancelled,
			StartAt: time.Date(2026, 12, 20, 9, 30, 0, 0, loc).UTC(),
			EndAt:   time.Date(2026, 12, 20, 10, 30, 0, 0, loc).UTC(),
		},
		{
			// Short 15-minute slot on professional 2 -> visual min height without altering duration
			ID: 12, ClientName: "Beatriz Rocha", ServiceName: "Retorno",
			ProfessionalID: 2, ProfessionalName: "Dra. Fernanda Costa", Status: appointments.StatusScheduled,
			StartAt: time.Date(2026, 12, 20, 8, 15, 0, 0, loc).UTC(),
			EndAt:   time.Date(2026, 12, 20, 8, 30, 0, 0, loc).UTC(),
		},
	}

	tl := buildDayTimeline(day, "2026-12-20", true, profs, 0, items, loc)
	if tl.StartHour != 7 || tl.EndHour != 20 {
		t.Fatalf("expected default 07:00-20:00 range, got %02d:00-%02d:00", tl.StartHour, tl.EndHour)
	}
	if len(tl.Columns) != 2 {
		t.Fatalf("expected 2 professional columns, got %d", len(tl.Columns))
	}
	col1 := tl.Columns[0]
	if col1.Initials != "BA" {
		t.Fatalf("expected initials BA for Dra. Beatriz Almeida, got %q", col1.Initials)
	}
	if len(col1.Blocks) != 2 {
		t.Fatalf("expected 2 blocks in column 1, got %d", len(col1.Blocks))
	}
	if col1.Blocks[0].TopPx != 192 || col1.Blocks[0].HeightPx != 96 {
		t.Fatalf("expected 09:00-10:00 block top=192px height=96px (1.6px/min from 07:00), got top=%d height=%d", col1.Blocks[0].TopPx, col1.Blocks[0].HeightPx)
	}
	if col1.Blocks[0].LaneCount != 2 || col1.Blocks[1].LaneCount != 2 || col1.Blocks[0].LaneIndex == col1.Blocks[1].LaneIndex {
		t.Fatalf("expected distinct overlap lanes (count=2), got b0=(%d/%d) b1=(%d/%d)",
			col1.Blocks[0].LaneIndex, col1.Blocks[0].LaneCount, col1.Blocks[1].LaneIndex, col1.Blocks[1].LaneCount)
	}

	col2 := tl.Columns[1]
	if len(col2.Blocks) != 1 {
		t.Fatalf("expected 1 block in column 2, got %d", len(col2.Blocks))
	}
	if col2.Blocks[0].DurationMinutes != 15 {
		t.Fatalf("expected true duration 15 min preserved, got %d", col2.Blocks[0].DurationMinutes)
	}
	if col2.Blocks[0].HeightPx < 36 {
		t.Fatalf("expected visual min clickable height >= 36px, got %d", col2.Blocks[0].HeightPx)
	}
	if len(col2.Slots) != (20-7)*2 {
		t.Fatalf("expected 26 half-hour clickable slots, got %d", len(col2.Slots))
	}
	if col2.Slots[0].TimeValue != "07:00" || col2.Slots[1].TimeValue != "07:30" {
		t.Fatalf("unexpected slot times: %q, %q", col2.Slots[0].TimeValue, col2.Slots[1].TimeValue)
	}
}

func TestBuildAgendaTimelineDynamicHoursAndProfFilter(t *testing.T) {
	loc := dashboard.LoadLocation("America/Manaus")
	day := time.Date(2026, 12, 20, 0, 0, 0, 0, loc)
	profs := []catalog.Professional{
		{ID: 1, Name: "Camila Nogueira", Active: true},
		{ID: 2, Name: "Marina Vasconcelos", Active: true},
	}
	items := []appointments.Appointment{
		{
			ID: 20, ClientName: "Early", ServiceName: "S1",
			ProfessionalID: 2, ProfessionalName: "Marina Vasconcelos", Status: appointments.StatusConfirmed,
			StartAt: time.Date(2026, 12, 20, 6, 15, 0, 0, loc).UTC(),
			EndAt:   time.Date(2026, 12, 20, 7, 0, 0, 0, loc).UTC(),
		},
		{
			ID: 21, ClientName: "Late", ServiceName: "S2",
			ProfessionalID: 2, ProfessionalName: "Marina Vasconcelos", Status: appointments.StatusConfirmed,
			StartAt: time.Date(2026, 12, 20, 20, 30, 0, 0, loc).UTC(),
			EndAt:   time.Date(2026, 12, 20, 21, 30, 0, 0, loc).UTC(),
		},
	}

	tl := buildDayTimeline(day, "2026-12-20", false, profs, 2, items, loc)
	if tl.StartHour != 6 || tl.EndHour != 22 {
		t.Fatalf("expected expanded 06:00-22:00 range, got %02d:00-%02d:00", tl.StartHour, tl.EndHour)
	}
	if len(tl.Columns) != 1 || tl.Columns[0].ProfessionalID != 2 {
		t.Fatalf("expected filtered 1 column for prof 2, got %+v", tl.Columns)
	}
}

func TestBuildWeekTimelineGroupsSevenLocalDays(t *testing.T) {
	loc := dashboard.LoadLocation("America/Manaus")
	start := time.Date(2026, 12, 20, 0, 0, 0, 0, loc) // Sunday
	items := []appointments.Appointment{
		{
			ID: 30, ClientName: "Cliente A", ServiceName: "Limpeza",
			ProfessionalID: 1, ProfessionalName: "Dra. Beatriz", Status: appointments.StatusConfirmed,
			StartAt: time.Date(2026, 12, 20, 22, 0, 0, 0, loc).UTC(), // 02:00 UTC next day -> must still map to 20/12 local!
			EndAt:   time.Date(2026, 12, 20, 23, 0, 0, 0, loc).UTC(),
		},
		{
			ID: 31, ClientName: "Cliente B", ServiceName: "Peeling",
			ProfessionalID: 1, ProfessionalName: "Dra. Beatriz", Status: appointments.StatusScheduled,
			StartAt: time.Date(2026, 12, 22, 14, 0, 0, 0, loc).UTC(),
			EndAt:   time.Date(2026, 12, 22, 15, 0, 0, 0, loc).UTC(),
		},
	}

	wk := buildWeekTimeline(start, "2026-12-20", items, loc)
	if len(wk.Days) != 7 {
		t.Fatalf("expected 7 days in week timeline, got %d", len(wk.Days))
	}
	if !wk.Days[0].IsToday || wk.Days[0].WeekdayShort != "Dom" || len(wk.Days[0].Items) != 1 {
		t.Fatalf("expected Sunday 20/12 with 1 late-night local item, got %+v", wk.Days[0])
	}
	if wk.Days[2].WeekdayShort != "Ter" || len(wk.Days[2].Items) != 1 {
		t.Fatalf("expected Tuesday 22/12 with 1 item, got %+v", wk.Days[2])
	}
}

func TestShortAppointmentsAndArchivedStaff(t *testing.T) {
	day := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	var items []appointments.Appointment
	for i := 0; i < 3; i++ {
		start := day.Add(9*time.Hour + time.Duration(i)*15*time.Minute)
		items = append(items, appointments.Appointment{ID: int64(i + 1), ProfessionalID: 1, StartAt: start, EndAt: start.Add(15 * time.Minute), Status: appointments.StatusConfirmed})
	}
	items[2].ProfessionalID = 2
	tl := buildDayTimeline(day, "2026-12-20", false, []catalog.Professional{{ID: 1, Active: true}}, 0, items, time.UTC)
	c := tl.Columns[0]
	if c.Blocks[0].LaneIndex == c.Blocks[1].LaneIndex {
		t.Error("minimum-height blocks overlap in the same lane")
	}
	if len(tl.Columns[1].Slots) > 0 {
		t.Error("archived staff must not offer new bookings")
	}
	for _, slot := range c.Slots {
		if slot.TimeValue == "09:00" {
			t.Error("occupied start offered as a free slot")
		}
	}
}
