package model

import (
	"testing"
	"time"
)

func TestDescribeSchedule(t *testing.T) {
	for spec, want := range map[string]string{
		"0 2 * * 1-5":       "At 02:00, Monday to Friday",
		"30 6,18 * * *":     "At 06:30 and 18:30, every day",
		"15 * * * *":        "Every hour, at minute 15, every day",
		"*/15 * * * *":      "Every 15 minutes, every day",
		"*/10 8-17 * * MON": "Every 10 minutes from 08:00 to 17:59, on Monday",
		"0 0 1,15 * *":      "At 00:00, on day 1 and 15 of the month",
		"0 9 1 1 *":         "At 09:00, on day 1 of the month in January",
		"0 9 * 12 0,6":      "At 09:00, on Sunday and Saturday in December",
		"@daily":            "At 00:00, every day",
		"0 9 1 * 1":         "",
		"0-30 * * * *":      "",
		"0 2 * *":           "",
	} {
		if got := DescribeSchedule(spec); got != want {
			t.Errorf("%q: %q, want %q", spec, got, want)
		}
	}
	at := time.Date(2026, 11, 23, 20, 0, 0, 0, time.UTC) // a Monday
	times, err := ScheduleTimes("0 2 * * 1-5", "Europe/Berlin", at, 3)
	if err != nil || len(times) != 3 || times[0].Format(time.RFC3339) != "2026-11-24T02:00:00+01:00" || times[2].Weekday() != time.Thursday {
		t.Fatalf("%v %v", times, err)
	}
	if _, err := ScheduleTimes("0 2 * * 1-5", "Mars/Base", at, 3); err == nil {
		t.Error("unknown time zone accepted")
	}
	if _, err := ScheduleTimes("61 * * * *", "", at, 3); err == nil {
		t.Error("invalid schedule accepted")
	}
}
