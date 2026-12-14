// Package schedule works out when the weekly steps are due, in local time.
package schedule

import (
	"fmt"
	"strings"
	"time"
)

// Slot is a moment in the week, e.g. Thursday 17:00.
type Slot struct {
	Day          time.Weekday
	Hour, Minute int
}

var days = map[string]time.Weekday{"sun": 0, "mon": 1, "tue": 2, "wed": 3, "thu": 4, "fri": 5, "sat": 6}

// Parse reads "Thu 17:00".
func Parse(s string) (Slot, error) {
	day, at, ok := strings.Cut(strings.TrimSpace(s), " ")
	d, known := days[strings.ToLower(day)]
	t, err := time.Parse("15:04", strings.TrimSpace(at))
	if !ok || !known || err != nil {
		return Slot{}, fmt.Errorf("%q must look like \"Thu 17:00\"", s)
	}
	return Slot{Day: d, Hour: t.Hour(), Minute: t.Minute()}, nil
}

// Due reports whether the slot's latest occurrence began less than window ago,
// and when it began. The window is how late a step may still run after the
// service was down.
func (s Slot) Due(now time.Time, window time.Duration) (time.Time, bool) {
	at := s.on(now, -((int(now.Weekday()) - int(s.Day) + 7) % 7))
	if at.After(now) {
		at = s.on(now, -7)
	}
	return at, now.Sub(at) < window
}

// Next is the slot's first occurrence after now.
func (s Slot) Next(now time.Time) time.Time {
	ahead := (int(s.Day) - int(now.Weekday()) + 7) % 7
	if at := s.on(now, ahead); at.After(now) {
		return at
	}
	return s.on(now, ahead+7)
}

// on uses the calendar, so a slot keeps its clock time when the clocks change.
func (s Slot) on(now time.Time, addDays int) time.Time {
	return time.Date(now.Year(), now.Month(), now.Day()+addDays, s.Hour, s.Minute, 0, 0, now.Location())
}

// ThisWeek is the Sunday the current week began on, as YYYY-MM-DD.
func ThisWeek(t time.Time) string {
	return time.Date(t.Year(), t.Month(), t.Day()-int(t.Weekday()), 0, 0, 0, 0, t.Location()).Format("2006-01-02")
}

// Week is the planned week a step on this day belongs to: the next Sunday,
// as YYYY-MM-DD. Weeks run Sunday to Saturday.
func Week(t time.Time) string {
	return time.Date(t.Year(), t.Month(), t.Day()+7-int(t.Weekday()), 0, 0, 0, 0, t.Location()).Format("2006-01-02")
}
