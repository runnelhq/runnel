package record

import (
	"testing"
	"time"
	_ "time/tzdata" // Windows has no time zones of its own
)

// inZone makes name the local time zone for a test.
func inZone(t *testing.T, name string) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation(name)
	if err != nil {
		t.Fatal(err)
	}
	old := time.Local
	time.Local = loc
	t.Cleanup(func() { time.Local = old })
	return loc
}

// Every day of a year keeps its day as a time, in zones whose clocks change at midnight,
// at 1, 2 or 3 o'clock and by half an hour.
func TestDaysStay(t *testing.T) {
	for _, zone := range []string{"America/Santiago", "America/Havana", "Africa/Cairo", "Asia/Beirut", "America/Asuncion",
		"Europe/Berlin", "America/New_York", "Australia/Lord_Howe", "UTC"} {
		t.Run(zone, func(t *testing.T) {
			loc := inZone(t, zone)
			start := Date{2018, 1, 1}.In(loc)
			for i := range 9 * 365 {
				want := DateOf(time.Date(2018, 1, 1+i, 0, 0, 0, 0, time.UTC))
				if got := DateOf(want.In(loc)); got != want {
					t.Fatalf("%s became %s", want, got)
				}
				if got, err := ParseLocal(time.DateOnly, want.String()); err != nil || !got.Equal(want.In(loc)) {
					t.Fatalf("%s read as %s, %v", want, got, err)
				}
				if got := AddDate(start, 0, i); !got.Equal(want.In(loc)) {
					t.Fatalf("%d days later: %s, want %s", i, got, want.In(loc))
				}
				if got := AddDate(want.In(loc), 0, 1); !got.Equal(DateOf(time.Date(2018, 1, 2+i, 0, 0, 0, 0, time.UTC)).In(loc)) {
					t.Fatalf("the day after %s: %s", want, got)
				}
			}
		})
	}
}

func TestLocalTimeInGap(t *testing.T) {
	loc := inZone(t, "America/Santiago") // 2026-09-06: 00:00 becomes 01:00
	for _, c := range []struct{ in, want string }{
		{"2026-09-06 00:00", "2026-09-06 01:00"},
		{"2026-09-06 00:30", "2026-09-06 01:30"},
		{"2026-09-06 01:00", "2026-09-06 01:00"},
		{"2026-09-05 23:30", "2026-09-05 23:30"},
		{"2026-04-05 00:00", "2026-04-05 00:00"}, // the clocks go back
	} {
		got, err := ParseLocal("2006-01-02 15:04", c.in)
		if err != nil || got.Format("2006-01-02 15:04") != c.want {
			t.Errorf("%s: %s, want %s (%v)", c.in, got, c.want, err)
		}
	}
	// A time of day moves with its day, a text with its own zone is left alone.
	if got := AddDate(time.Date(2026, 9, 5, 0, 30, 0, 0, loc), 0, 1); got.Format("2006-01-02 15:04") != "2026-09-06 01:30" {
		t.Error(got)
	}
	got, err := ParseLocal(time.RFC3339, "2026-09-06T00:00:00Z")
	if err != nil || !got.Equal(time.Date(2026, 9, 6, 0, 0, 0, 0, time.UTC)) {
		t.Error(got, err)
	}
	if got, err = ParseLocal(time.RFC3339, "2026-09-05T23:00:00-04:00"); err != nil || got.Day() != 5 {
		t.Error(got, err)
	}
}
