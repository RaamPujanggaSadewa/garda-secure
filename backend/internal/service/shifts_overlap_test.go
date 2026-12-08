package service

import (
	"testing"
	"time"

	"github.com/securepatrol/backend/internal/model"
)

func TestTemplatesOverlap(t *testing.T) {
	jkt, err1 := time.LoadLocation("Asia/Jakarta")  // UTC+7
	jpr, err2 := time.LoadLocation("Asia/Jayapura") // UTC+9
	if err1 != nil || err2 != nil {
		t.Fatal(err1, err2)
	}
	now := time.Date(2026, 3, 2, 0, 0, 0, 0, time.UTC) // a Monday
	tpl := func(start, end, from string, days ...int16) model.ShiftTemplate {
		return model.ShiftTemplate{StartTime: start, EndTime: end, Weekdays: days, ValidFrom: from}
	}
	ended := tpl("08:00", "16:00", "2026-01-01", 1)
	until := "2026-02-01"
	ended.ValidUntil = &until

	for _, c := range []struct {
		name       string
		a, b       model.ShiftTemplate
		aLoc, bLoc *time.Location
		want       bool
	}{
		{"same hours", tpl("08:00", "16:00", "2026-01-01", 1), tpl("15:00", "20:00", "2026-01-01", 1), jkt, jkt, true},
		{"back to back", tpl("08:00", "16:00", "2026-01-01", 1), tpl("16:00", "20:00", "2026-01-01", 1), jkt, jkt, false},
		{"other weekday", tpl("08:00", "16:00", "2026-01-01", 1), tpl("08:00", "16:00", "2026-01-01", 2), jkt, jkt, false},
		{"night shift into next morning", tpl("22:00", "06:00", "2026-01-01", 7), tpl("05:00", "13:00", "2026-01-01", 1), jkt, jkt, true},
		// 08:00-16:00 Jakarta is 10:00-18:00 Jayapura.
		{"same instant, different clocks", tpl("08:00", "16:00", "2026-01-01", 3), tpl("17:00", "19:00", "2026-01-01", 3), jkt, jpr, true},
		{"same clock, different instants", tpl("08:00", "09:00", "2026-01-01", 3), tpl("08:00", "09:00", "2026-01-01", 3), jkt, jpr, false},
		// Monday 00:30 Jayapura is Sunday 22:30 Jakarta.
		{"other date in the other zone", tpl("22:00", "23:00", "2026-01-01", 7), tpl("00:30", "01:30", "2026-01-01", 1), jkt, jpr, true},
		{"far ahead", tpl("08:00", "16:00", "2026-01-01", 1), tpl("09:00", "10:00", "2026-09-01", 1), jkt, jkt, true},
		{"one has ended", ended, tpl("09:00", "10:00", "2026-01-01", 1), jkt, jkt, false},
	} {
		got, err := TemplatesOverlap(c.a, c.aLoc, c.b, c.bLoc, now)
		if err != nil || got != c.want {
			t.Errorf("%s: %v %v, want %v", c.name, got, err, c.want)
		}
	}
}

func TestBeyondHorizonClash(t *testing.T) {
	jkt, err := time.LoadLocation("Asia/Jakarta")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 3, 2, 3, 0, 0, 0, time.UTC) // Monday 10:00 WIB; the horizon ends with 16 March
	night := model.ShiftTemplate{StartTime: "22:00", EndTime: "06:00", Weekdays: []int16{1}, ValidFrom: "2026-01-01", Active: true}
	at := func(day, hour int) time.Time { return time.Date(2026, 3, day, hour, 0, 0, 0, jkt) }
	for _, c := range []struct {
		name       string
		start, end time.Time
		want       bool
	}{
		{"Monday night, far", at(23, 23), at(24, 1), true},
		{"the next morning it runs into", at(24, 5), at(24, 7), true},
		{"after it ends", at(24, 6), at(24, 8), false},
		{"another weekday", at(25, 23), at(26, 1), false},
		{"within the horizon: the rows decide", at(9, 23), at(10, 1), false},
		{"the last horizon day", at(16, 23), at(17, 1), false},
		{"the Monday after it", at(23, 22), at(23, 23), true},
	} {
		got, err := BeyondHorizonClash(night, jkt, c.start, c.end, now)
		if err != nil || got != c.want {
			t.Errorf("%s: %v %v, want %v", c.name, got, err, c.want)
		}
	}
}
