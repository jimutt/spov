package cli

import (
	"strings"
	"time"
)

// formatWhen is a point in time as a person reads it, in the machine's
// zone: "Mon 8 Dec 15:04" within the current year, "8 Dec 2025 15:04"
// outside it. --json keeps the API's RFC3339.
//
// @decision(DL-252)
func formatWhen(t, now time.Time) string {
	return whenIn(t, now, time.Local)
}

// whenIn is formatWhen in loc, naming loc's zone when it is not the
// machine's at that moment.
//
// @decision(DL-252)
func whenIn(t, now time.Time, loc *time.Location) string {
	if t.IsZero() {
		return "-"
	}
	at := t.In(loc)
	s := at.Format("Mon 2 Jan 15:04")
	if at.Year() != now.In(loc).Year() {
		s = at.Format("2 Jan 2006 15:04")
	}
	name, offset := at.Zone()
	if localName, localOffset := t.In(time.Local).Zone(); name != localName || offset != localOffset {
		s += " " + name
	}
	return s
}

// formatDate is a day as a person reads it: "8 Dec", or "8 Dec 2025"
// outside the current year.
//
// @decision(DL-252)
func formatDate(t, now time.Time) string {
	at := t.In(time.Local)
	if at.Year() != now.In(time.Local).Year() {
		return at.Format("2 Jan 2006")
	}
	return at.Format("2 Jan")
}

// formatAge is how long ago something was, as humanDuration says it, or
// "-" for a time not yet past.
//
// @decision(DL-252)
func formatAge(d time.Duration) string {
	if d <= 0 {
		return "-"
	}
	return humanDuration(d)
}

// formatDurationText is a duration the API sends as Go's text (1h0m0s)
// as humanDuration says it, or the text itself when it does not parse.
//
// @decision(DL-252)
func formatDurationText(s string) string {
	d, err := time.ParseDuration(s)
	if err != nil {
		return s
	}
	return humanDuration(d)
}

// shortDuration is d in the shortest form a config file reads back:
// 168h, not 168h0m0s.
//
// @decision(DL-252)
func shortDuration(d time.Duration) string {
	s := d.String()
	if strings.HasSuffix(s, "m0s") {
		s = strings.TrimSuffix(s, "0s")
	}
	if strings.HasSuffix(s, "h0m") {
		s = strings.TrimSuffix(s, "0m")
	}
	return s
}

// shortDurationText is shortDuration of Go's text for a duration, or the
// text itself when it does not parse.
func shortDurationText(s string) string {
	d, err := time.ParseDuration(s)
	if err != nil {
		return s
	}
	return shortDuration(d)
}
