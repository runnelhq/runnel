package record

import (
	"fmt"
	"time"
)

// Date is a day without time of day and time zone (value type "date", ADR 0007). It
// stays a date when passed on, e.g. a CSV output writes 2026-11-20, and it does not
// move across midnight when time zones differ.
type Date struct {
	Year  int
	Month time.Month
	Day   int
}

// DateOf returns the day of t in t's time zone.
func DateOf(t time.Time) Date {
	y, m, d := t.Date()
	return Date{y, m, d}
}

// ParseDate reads a date in ISO 8601 form, e.g. 2026-11-20.
func ParseDate(s string) (Date, error) {
	t, err := time.Parse(time.DateOnly, s)
	if err != nil {
		return Date{}, fmt.Errorf("%q is not a date (expected YYYY-MM-DD)", s)
	}
	return DateOf(t), nil
}

// String returns the date in ISO 8601 form, e.g. 2026-11-20.
func (d Date) String() string {
	return fmt.Sprintf("%04d-%02d-%02d", d.Year, int(d.Month), d.Day)
}

// In returns the start of the day in a time zone.
func (d Date) In(loc *time.Location) time.Time {
	return LocalTime(d.Year, d.Month, d.Day, 0, 0, 0, 0, loc)
}

// Before reports whether d is earlier than e.
func (d Date) Before(e Date) bool {
	if d.Year != e.Year {
		return d.Year < e.Year
	}
	if d.Month != e.Month {
		return d.Month < e.Month
	}
	return d.Day < e.Day
}

// MarshalText writes the date as 2026-11-20 (also for JSON).
func (d Date) MarshalText() ([]byte, error) { return []byte(d.String()), nil }

// UnmarshalText reads a date written by MarshalText.
func (d *Date) UnmarshalText(b []byte) error {
	v, err := ParseDate(string(b))
	if err != nil {
		return err
	}
	*d = v
	return nil
}

// LocalTime is time.Date for a time of day read or computed without its own zone. Where the
// clocks go forward at midnight (e.g. America/Santiago), 00:00 of that day does not exist and
// time.Date may return 23:00 of the day before: the day would change. LocalTime returns the
// time after the change then, for 00:00 the start of the day.
func LocalTime(year int, month time.Month, day, hour, minute, sec, nsec int, loc *time.Location) time.Time {
	return KeepDay(time.Date(year, month, day, hour, minute, sec, nsec, loc), func() time.Time {
		return time.Date(year, month, day, hour, minute, sec, nsec, time.UTC)
	})
}

// KeepDay corrects a time that was made from the clock reading wall (in UTC) and moved to the
// day before, because that reading does not exist (see LocalTime). wall is only called when
// the clocks change within a day after t.
func KeepDay(t time.Time, wall func() time.Time) time.Time {
	_, before := t.Zone()
	_, after := t.Add(24 * time.Hour).Zone()
	if after <= before {
		return t
	}
	w := wall()
	if !DateOf(t).Before(DateOf(w)) {
		return t
	}
	return t.Add(time.Duration(after-before) * time.Second)
}

// ParseLocal is time.ParseInLocation for the local time zone, with the days of LocalTime.
func ParseLocal(layout, s string) (time.Time, error) {
	t, err := time.ParseInLocation(layout, s, time.Local)
	if err != nil {
		return t, err
	}
	return KeepDay(t, func() time.Time {
		w, _ := time.Parse(layout, s)
		y, m, d := w.Date()
		return time.Date(y, m, d, w.Hour(), w.Minute(), w.Second(), w.Nanosecond(), time.UTC)
	}), nil
}

// AddDate is t.AddDate, with the days of LocalTime. The start of a day stays the start of a
// day, so that days computed from each other and dates of records compare as equal.
func AddDate(t time.Time, months, days int) time.Time {
	y, m, d := t.Date()
	if t.Equal(LocalTime(y, m, d, 0, 0, 0, 0, t.Location())) {
		return LocalTime(y, m+time.Month(months), d+days, 0, 0, 0, 0, t.Location())
	}
	return LocalTime(y, m+time.Month(months), d+days, t.Hour(), t.Minute(), t.Second(), t.Nanosecond(), t.Location())
}
