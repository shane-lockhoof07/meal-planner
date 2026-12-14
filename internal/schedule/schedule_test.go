package schedule

import (
	"testing"
	"time"
)

func denver(t *testing.T) *time.Location {
	l, err := time.LoadLocation("America/Denver")
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func TestParse(t *testing.T) {
	s, err := Parse("Thu 17:00")
	if err != nil || s != (Slot{time.Thursday, 17, 0}) {
		t.Fatalf("%v %v", s, err)
	}
	for _, bad := range []string{"", "Thu", "Thursday 17:00", "Thu 25:00", "17:00"} {
		if _, err := Parse(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestDue(t *testing.T) {
	l := denver(t)
	s := Slot{time.Thursday, 17, 0}
	for _, c := range []struct {
		at   time.Time
		want bool
	}{
		{time.Date(2026, 12, 17, 16, 59, 59, 0, l), false}, // last week's is long past
		{time.Date(2026, 12, 17, 17, 0, 0, 0, l), true},
		{time.Date(2026, 12, 17, 21, 59, 0, 0, l), true},
		{time.Date(2026, 12, 17, 22, 0, 0, 0, l), false}, // too late to ask
		{time.Date(2026, 12, 18, 17, 0, 0, 0, l), false},
	} {
		if _, got := s.Due(c.at, 5*time.Hour); got != c.want {
			t.Errorf("%s: due %v", c.at, got)
		}
	}
	// A late slot is still due after midnight, and belongs to the day it began.
	at, ok := Slot{time.Thursday, 23, 0}.Due(time.Date(2026, 12, 18, 1, 0, 0, 0, l), 5*time.Hour)
	if !ok || at.Day() != 17 {
		t.Errorf("after midnight: %s %v", at, ok)
	}
}

func TestNextKeepsClockTimeAcrossDST(t *testing.T) {
	l := denver(t)
	// Clocks go forward on 2027-03-14.
	got := Slot{time.Thursday, 17, 0}.Next(time.Date(2027, 3, 11, 17, 0, 0, 0, l))
	if want := time.Date(2027, 3, 18, 17, 0, 0, 0, l); !got.Equal(want) {
		t.Fatalf("got %s", got)
	}
}

func TestWeek(t *testing.T) {
	l := denver(t)
	for day, want := range map[int]string{
		13: "2026-12-20", // a Sunday plans the week after
		17: "2026-12-20", 18: "2026-12-20", 19: "2026-12-20", 20: "2026-12-27", 31: "2027-01-03",
	} {
		if got := Week(time.Date(2026, 12, day, 17, 0, 0, 0, l)); got != want {
			t.Errorf("Dec %d: %s, want %s", day, got, want)
		}
	}
}
