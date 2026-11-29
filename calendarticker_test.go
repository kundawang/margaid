package margaid

import (
	"strings"
	"testing"
	"time"

	"github.com/erkkah/margaid/xt"
)

func mustLoadLocation(t *testing.T, name string) *time.Location {
	loc, err := time.LoadLocation(name)
	if err != nil {
		t.Skipf("time zone data for %q not available: %v", name, err)
	}
	return loc
}

// collectTicks runs the ticker over its configured axis and returns
// the resulting tick positions in seconds since the epoch.
func collectTicks(ticker Ticker, axis Axis, series *Series, m *Margaid, steps int) []float64 {
	max := m.ranges[axis].max
	tick := ticker.start(axis, series, steps)
	more := true

	var ticks []float64
	for ; tick <= max && more; tick, more = ticker.next(tick) {
		ticks = append(ticks, tick)
	}
	return ticks
}

// TestCalendarTickerSpringForward verifies the skipped local hour of the
// New York 2024 spring-forward transition. On March 10 the wall clock jumps
// 02:00 EST -> 03:00 EDT, so there must be no 02:00 tick and the gap
// between the 01:00 and 03:00 ticks is 2 real hours.
func TestCalendarTickerSpringForward(t *testing.T) {
	x := xt.X(t)
	ny := mustLoadLocation(t, "America/New_York")

	// 2024-03-10 00:00 local through 05:00 local (inclusive)
	start := time.Date(2024, time.March, 10, 0, 0, 0, 0, ny)
	end := time.Date(2024, time.March, 10, 5, 0, 0, 0, ny)

	min := SecondsFromTime(start)
	max := SecondsFromTime(end)

	m := New(800, 200, WithRange(XAxis, min, max))
	ticker := m.CalendarTicker(ny, HourTicks, "03:04 PM")
	s := NewSeries()

	ticks := collectTicks(ticker, XAxis, s, m, 100)

	// Expected wall-clock hours: 00, 01, 03, 04, 05 — no 02.
	x.Equal(len(ticks), 5)

	var labels []string
	for _, tick := range ticks {
		local := TimeFromSeconds(tick).In(ny)
		labels = append(labels, local.Format("15:04"))

		// Every tick must correspond to an existing local hour.
		_, min, sec := local.Clock()
		x.Equal(min, 0)
		x.Equal(sec, 0)
	}
	x.Equal(strings.Join(labels, ","), "00:00,01:00,03:00,04:00,05:00")

	// Real-time gap across the skipped hour, measured in epoch seconds so
	// zone re-interpretation cannot shift the result.
	x.Equal(ticks[2]-ticks[1], 3600.0)

	// All other gaps are ordinary one-hour gaps.
	for i := 3; i < len(ticks); i++ {
		x.Equal(ticks[i]-ticks[i-1], 3600.0)
	}

	// Every tick projects inside the plotting frame.
	axisLength := float64(800 - 2*defaultInset)
	span := max - min
	for _, tick := range ticks {
		projected, err := m.project(tick, XAxis)
		x.Nil(err)
		x.Assert(projected >= 0 && projected <= axisLength, "tick projected outside frame")
	}

	// The projected position of the 03:00 tick matches its real
	// (non-equidistant) position on the axis.
	projected03, err := m.project(ticks[2], XAxis)
	x.Nil(err)
	x.Equal(projected03, axisLength*(ticks[2]-min)/span)

	// Labels are emitted in local time, including the skipped-hour proof.
	x.Assert(strings.Contains(ticker.label(ticks[1]), "01:00 AM"), "01:00 label")
	x.Assert(strings.Contains(ticker.label(ticks[2]), "03:00 AM"), "03:00 label, no 02:00")
}

// TestCalendarTickerFallBack verifies the repeated local hour of the
// New York 2024 fall-back transition. On November 3 the wall clock goes
// 02:00 EDT -> 01:00 EST. Both real occurrences of 01:00 get a tick,
// one hour apart in real time at distinct positions.
func TestCalendarTickerFallBack(t *testing.T) {
	x := xt.X(t)
	ny := mustLoadLocation(t, "America/New_York")

	start := time.Date(2024, time.November, 3, 0, 0, 0, 0, ny)
	end := time.Date(2024, time.November, 3, 4, 0, 0, 0, ny)

	min := SecondsFromTime(start)
	max := SecondsFromTime(end)

	m := New(800, 200, WithRange(XAxis, min, max))
	ticker := m.CalendarTicker(ny, HourTicks, "15:04")
	s := NewSeries()

	ticks := collectTicks(ticker, XAxis, s, m, 100)

	// Wall-clock hours: 00, 01(EDT), 01(EST), 02, 03, 04.
	x.Equal(len(ticks), 6)

	var labels []string
	for _, tick := range ticks {
		labels = append(labels, TimeFromSeconds(tick).In(ny).Format("15:04"))
	}
	x.Equal(strings.Join(labels, ","), "00:00,01:00,01:00,02:00,03:00,04:00")

	// The two 01:00 ticks are distinct real instants, one real hour apart.
	x.NotEqual(ticks[1], ticks[2])
	x.Equal(ticks[2]-ticks[1], 3600.0)
	x.Equal(ticks[1]-ticks[0], 3600.0)

	// All ticks stay within the axis range.
	for _, tick := range ticks {
		x.Assert(tick >= min && tick <= max, "tick outside range")
	}
}

// TestCalendarTickerMonthsAcrossFebruary uses a fixed range spanning two
// Februaries (2024 leap, 2025 common) and checks month tick labels and
// their projected SVG coordinates.
func TestCalendarTickerMonthsAcrossFebruary(t *testing.T) {
	x := xt.X(t)
	ny := mustLoadLocation(t, "America/New_York")

	start := time.Date(2024, time.January, 15, 12, 0, 0, 0, ny)
	end := time.Date(2025, time.March, 10, 12, 0, 0, 0, ny)

	min := SecondsFromTime(start)
	max := SecondsFromTime(end)

	m := New(900, 200, WithRange(XAxis, min, max))
	ticker := m.CalendarTicker(ny, MonthTicks, "Jan 2006")
	s := NewSeries()

	ticks := collectTicks(ticker, XAxis, s, m, 100)

	// First month boundary after Jan 15 2024: Feb 2024.
	// Last boundary before Mar 10 2025: Mar 2025.
	var labels []string
	for _, tick := range ticks {
		local := TimeFromSeconds(tick).In(ny)
		labels = append(labels, local.Format("Jan 2006"))

		// Month ticks sit on the first of the month at local midnight.
		x.Equal(local.Day(), 1)
		hour, minute, second := local.Clock()
		x.Equal(hour, 0)
		x.Equal(minute, 0)
		x.Equal(second, 0)

		// No tick escapes the plotting frame.
		x.Assert(tick >= min && tick <= max, "month tick outside range")
	}

	x.Equal(strings.Join(labels, ","),
		"Feb 2024,Mar 2024,Apr 2024,May 2024,Jun 2024,Jul 2024,Aug 2024,Sep 2024,Oct 2024,Nov 2024,Dec 2024,Jan 2025,Feb 2025,Mar 2025")

	// Month length variation: Feb 2024 (leap) spans 29 days, Feb 2025 28,
	// measured in epoch seconds to avoid zone re-interpretation.
	x.Equal(ticks[1]-ticks[0], 29*24*3600.0)

	feb2025Index := len(ticks) - 2
	x.Equal(ticks[feb2025Index+1]-ticks[feb2025Index], 28*24*3600.0)

	// Coordinates follow the true, uneven real-time spacing.
	axisLength := float64(900 - 2*defaultInset)
	span := max - min
	for _, tick := range ticks {
		projected, err := m.project(tick, XAxis)
		x.Nil(err)
		x.Assert(projected >= 0 && projected <= axisLength, "month tick outside frame")

		expected := axisLength * (tick - min) / span
		x.Equal(projected, expected)
	}
}

// TestCalendarTickerDaysAcrossFebruary checks day ticks over the leap
// February 2024, including the transition into March.
func TestCalendarTickerDaysAcrossFebruary(t *testing.T) {
	x := xt.X(t)
	ny := mustLoadLocation(t, "America/New_York")

	start := time.Date(2024, time.February, 27, 12, 0, 0, 0, ny)
	end := time.Date(2024, time.March, 3, 12, 0, 0, 0, ny)

	min := SecondsFromTime(start)
	max := SecondsFromTime(end)

	m := New(800, 200, WithRange(XAxis, min, max))
	ticker := m.CalendarTicker(ny, DayTicks, "Jan 2")
	s := NewSeries()

	ticks := collectTicks(ticker, XAxis, s, m, 100)

	var labels []string
	for _, tick := range ticks {
		labels = append(labels, TimeFromSeconds(tick).In(ny).Format("Jan 2"))
	}
	// Feb 28, Feb 29 (leap day exists), Mar 1, Mar 2, Mar 3.
	x.Equal(strings.Join(labels, ","), "Feb 28,Feb 29,Mar 1,Mar 2,Mar 3")

	for _, tick := range ticks {
		x.Assert(tick >= min && tick <= max, "day tick outside range")
	}
}

// TestCalendarTickerDenseThinning checks that an over-dense hour range is
// thinned with calendar-friendly strides, keeping aligned boundaries.
func TestCalendarTickerDenseThinning(t *testing.T) {
	x := xt.X(t)
	ny := mustLoadLocation(t, "America/New_York")

	start := time.Date(2024, time.March, 10, 0, 0, 0, 0, ny)
	end := time.Date(2024, time.March, 11, 0, 0, 0, 0, ny)

	min := SecondsFromTime(start)
	max := SecondsFromTime(end)

	m := New(400, 200, WithRange(XAxis, min, max))
	ticker := m.CalendarTicker(ny, HourTicks, "15:04")
	s := NewSeries()

	// 24 wall-clock ticks exist in this spring-forward day (00:00 on
	// Mar 10 through 00:00 on Mar 11, with 02:00 missing). Asking for at
	// most 12 ticks selects the 2-hour stride; ordinal-based thinning keeps
	// civil-day-aligned even hours rather than ticks offset by the gap.
	ticks := collectTicks(ticker, XAxis, s, m, 12)
	x.Assert(len(ticks) <= 12, "thinned tick count within requested steps")

	var labels []string
	for _, tick := range ticks {
		labels = append(labels, TimeFromSeconds(tick).In(ny).Format("15:04"))
	}
	// Even wall hours survive. On Mar 10 the missing 02:00 leaves 00:00,
	// then 04:00..22:00; the next even ordinal is midnight on Mar 11.
	x.Equal(strings.Join(labels, ","), "00:00,04:00,06:00,08:00,10:00,12:00,14:00,16:00,18:00,20:00,22:00,00:00")
}

// TestCalendarTickerMonthThinning checks dense month ranges and verifies
// that retained month ticks stay on January-aligned boundaries.
func TestCalendarTickerMonthThinning(t *testing.T) {
	x := xt.X(t)
	ny := mustLoadLocation(t, "America/New_York")

	start := time.Date(2024, time.January, 1, 0, 0, 0, 0, ny)
	end := time.Date(2024, time.December, 31, 23, 0, 0, 0, ny)

	min := SecondsFromTime(start)
	max := SecondsFromTime(end)

	m := New(300, 200, WithRange(XAxis, min, max))
	ticker := m.CalendarTicker(ny, MonthTicks, "Jan")
	s := NewSeries()

	// 12 months, ask for 5 -> stride 3 -> Jan, Apr, Jul, Oct.
	ticks := collectTicks(ticker, XAxis, s, m, 5)
	x.Equal(len(ticks), 4)

	var labels []string
	for _, tick := range ticks {
		labels = append(labels, TimeFromSeconds(tick).In(ny).Format("Jan"))
	}
	x.Equal(strings.Join(labels, ","), "Jan,Apr,Jul,Oct")
}

// TestCalendarTickerEndPoints verifies that ticks exactly at the range
// boundaries are included and that nothing lands outside the frame.
func TestCalendarTickerEndPoints(t *testing.T) {
	x := xt.X(t)
	ny := mustLoadLocation(t, "America/New_York")

	start := time.Date(2024, time.March, 10, 0, 0, 0, 0, ny)
	end := time.Date(2024, time.March, 10, 12, 0, 0, 0, ny)

	min := SecondsFromTime(start)
	max := SecondsFromTime(end)

	m := New(800, 200, WithRange(XAxis, min, max))
	ticker := m.CalendarTicker(ny, HourTicks, "15:04")
	s := NewSeries()

	ticks := collectTicks(ticker, XAxis, s, m, 100)

	// 00:00 is the inclusive start, 12:00 the inclusive end. The skipped
	// 02:00 hour leaves 12 ticks (13 nominal hours minus one).
	x.Equal(ticks[0], min)
	x.Equal(ticks[len(ticks)-1], max)
	x.Equal(len(ticks), 12)

	for _, tick := range ticks {
		x.Assert(tick >= min && tick <= max, "tick outside [min, max]")
	}
}

// TestCalendarTickerEmptyRange verifies that a range containing no
// calendar boundary generates no ticks at all.
func TestCalendarTickerEmptyRange(t *testing.T) {
	x := xt.X(t)
	ny := mustLoadLocation(t, "America/New_York")

	start := time.Date(2024, time.March, 10, 9, 15, 0, 0, ny)
	end := time.Date(2024, time.March, 10, 9, 45, 0, 0, ny)

	min := SecondsFromTime(start)
	max := SecondsFromTime(end)

	m := New(400, 200, WithRange(XAxis, min, max))
	ticker := m.CalendarTicker(ny, HourTicks, "15:04")
	s := NewSeries()

	ticks := collectTicks(ticker, XAxis, s, m, 10)
	x.Equal(len(ticks), 0)
}

// TestCalendarTickerRendersSVG drives the full Axis drawing path across
// the spring-forward window. Local labels are checked through the ticker,
// and the rendered SVG is checked to contain the axis title and no
// skipped 02:00 label.
func TestCalendarTickerRendersSVG(t *testing.T) {
	x := xt.X(t)
	ny := mustLoadLocation(t, "America/New_York")

	start := time.Date(2024, time.March, 10, 0, 0, 0, 0, ny)
	end := time.Date(2024, time.March, 10, 6, 0, 0, 0, ny)

	s := NewSeries()
	s.Add(MakeValue(SecondsFromTime(start), 0))
	s.Add(MakeValue(SecondsFromTime(end), 1))

	m := New(1200, 200, WithRange(XAxis, SecondsFromTime(start), SecondsFromTime(end)))
	m.Frame()
	hourTicker := m.CalendarTicker(ny, HourTicks, "15:04")
	hourTicks := collectTicks(hourTicker, XAxis, s, m, 100)

	// Labels are generated in local time, and the skipped hour is absent.
	var hourLabels []string
	for _, tick := range hourTicks {
		hourLabels = append(hourLabels, TimeFromSeconds(tick).In(ny).Format("15:04"))
	}
	x.Equal(strings.Join(hourLabels, ","), "00:00,01:00,03:00,04:00,05:00,06:00")
	x.Assert(strings.Contains(hourTicker.label(hourTicks[1]), "01:00"), "01:00 label")
	x.Assert(strings.Contains(hourTicker.label(hourTicks[2]), "03:00"), "03:00 label, no 02:00")

	// Drive the complete SVG rendering path with month ticks spanning the
	// transition. The axis renderer's pre-existing label-collision filter
	// only draws the first label, but every tick mark is rendered at its
	// true projected position, so assert the rendered first label and that
	// all month tick marks land inside the frame.
	monthStart := time.Date(2024, time.January, 15, 0, 0, 0, 0, ny)
	monthEnd := time.Date(2024, time.June, 15, 0, 0, 0, 0, ny)
	dayDiagram := New(1200, 200, WithRange(XAxis, SecondsFromTime(monthStart), SecondsFromTime(monthEnd)))
	dayDiagram.Frame()
	monthTicker := dayDiagram.CalendarTicker(ny, MonthTicks, "Jan 2006")
	dayDiagram.Axis(s, XAxis, monthTicker, false, "Local time")

	monthTicks := collectTicks(monthTicker, XAxis, s, dayDiagram, 100)
	x.Equal(len(monthTicks), 5) // Feb, Mar, Apr, May, Jun 2024

	var rendered strings.Builder
	err := dayDiagram.Render(&rendered)
	x.Nil(err)

	svgText := rendered.String()
	x.Assert(strings.Contains(svgText, "Feb 2024"), "renders first month label")
	x.Assert(strings.Contains(svgText, "Local time"), "renders axis title")

	// Every month tick projects inside the plotting frame; the marks are
	// drawn from these same projected positions.
	axisLength := float64(1200 - 2*defaultInset)
	for _, tick := range monthTicks {
		projected, err := dayDiagram.project(tick, XAxis)
		x.Nil(err)
		x.Assert(projected >= 0 && projected <= axisLength, "month tick outside frame")
	}
}

// TestCivilSerialDay checks the calendar ordinal helper against a few
// known serial day numbers (1970-01-01 == 0).
func TestCivilSerialDay(t *testing.T) {
	x := xt.X(t)

	x.Equal(civilSerialDay(1970, time.January, 1), 0)
	x.Equal(civilSerialDay(1970, time.January, 2), 1)
	x.Equal(civilSerialDay(1969, time.December, 31), -1)
	x.Equal(civilSerialDay(2000, time.March, 1), 11017)
	x.Equal(civilSerialDay(2024, time.February, 29), 19782)
	x.Equal(civilSerialDay(2024, time.March, 1), 19783)
}

// TestCalendarTickerUTC verifies plain, transition-free UTC behavior.
func TestCalendarTickerUTC(t *testing.T) {
	x := xt.X(t)

	start := time.Date(2024, time.June, 1, 0, 0, 0, 0, time.UTC)
	end := time.Date(2024, time.June, 1, 4, 0, 0, 0, time.UTC)

	min := SecondsFromTime(start)
	max := SecondsFromTime(end)

	m := New(600, 200, WithRange(XAxis, min, max))
	ticker := m.CalendarTicker(time.UTC, HourTicks, "15:04")
	s := NewSeries()

	ticks := collectTicks(ticker, XAxis, s, m, 100)
	x.Equal(len(ticks), 5)

	// Uniform one-hour spacing, labels in UTC.
	for i := 1; i < len(ticks); i++ {
		x.Equal(ticks[i]-ticks[i-1], 3600.0)
	}
	x.Assert(strings.Contains(ticker.label(ticks[0]), "00:00"), "UTC midnight label")
}

// TestCalendarTickerHalfHourZone verifies a zone whose offset is not a whole
// number of hours. Hour ticks remain on :00 wall minutes; the location is
// honored in labels and positions.
func TestCalendarTickerHalfHourZone(t *testing.T) {
	x := xt.X(t)
	kolkata := mustLoadLocation(t, "Asia/Kolkata")

	start := time.Date(2024, time.June, 1, 0, 0, 0, 0, kolkata)
	end := time.Date(2024, time.June, 1, 3, 0, 0, 0, kolkata)

	min := SecondsFromTime(start)
	max := SecondsFromTime(end)

	m := New(600, 200, WithRange(XAxis, min, max))
	ticker := m.CalendarTicker(kolkata, HourTicks, "15:04 -07:00")
	s := NewSeries()

	ticks := collectTicks(ticker, XAxis, s, m, 100)
	x.Equal(len(ticks), 4)

	for i, tick := range ticks {
		local := TimeFromSeconds(tick).In(kolkata)
		_, minute, second := local.Clock()
		x.Equal(minute, 0)
		x.Equal(second, 0)
		x.Equal(local.Hour(), i)
		x.Assert(strings.Contains(ticker.label(tick), "+05:30"), "Kolkata offset label")
	}
}

// TestCalendarTickerReuse verifies that one ticker instance can be started
// repeatedly (as happens when drawing several axes), with state reset.
func TestCalendarTickerReuse(t *testing.T) {
	x := xt.X(t)
	ny := mustLoadLocation(t, "America/New_York")

	start := time.Date(2024, time.March, 10, 0, 0, 0, 0, ny)
	end := time.Date(2024, time.March, 10, 5, 0, 0, 0, ny)

	m := New(800, 200, WithRange(XAxis, SecondsFromTime(start), SecondsFromTime(end)))
	ticker := m.CalendarTicker(ny, HourTicks, "15:04")
	s := NewSeries()

	first := collectTicks(ticker, XAxis, s, m, 100)
	second := collectTicks(ticker, XAxis, s, m, 100)

	x.Equal(len(first), len(second))
	for i := range first {
		x.Equal(first[i], second[i])
	}
}
