package margaid

import (
	"time"

	"github.com/erkkah/margaid/svg"
)

// CalendarGranularity selects the local calendar unit that
// CalendarTicker aligns its ticks to.
type CalendarGranularity int

// Calendar granularity constants
const (
	// HourTicks places a tick at the start of each local hour.
	HourTicks CalendarGranularity = iota
	// DayTicks places a tick at local midnight of each day.
	DayTicks
	// MonthTicks places a tick at local midnight on the first day of each month.
	MonthTicks
)

// CalendarTicker returns tick marks and labels aligned to local calendar
// boundaries in the explicit location.
//
// Where TimeTicker assumes that time is linear and steps by fixed numbers of
// seconds, CalendarTicker walks the wall-clock calendar of the given
// location. Tick positions are still stored as real seconds since the epoch,
// so each tick is projected at its true position on the time axis.
//
// Walking the local calendar means that:
//   - local hours skipped by a spring-forward DST transition never get a
//     tick, since no such local instant exists,
//   - local hours repeated by a fall-back transition get one tick per real
//     occurrence, at their distinct real positions,
//   - days and months of varying length are handled by calendar arithmetic
//     instead of fixed second offsets,
//   - only ticks inside the current axis range are generated, never outside
//     the plotting frame.
//
// Labels are formatted with the given Go time layout in the ticker location.
// When the range holds more ticks than fit in the requested number of steps,
// ticks are thinned using calendar-friendly strides, keeping naturally
// aligned boundaries (e.g. every 3rd hour or every 2nd month).
func (m *Margaid) CalendarTicker(location *time.Location, granularity CalendarGranularity, format string) Ticker {
	return &calendarTicker{
		m:           m,
		location:    location,
		granularity: granularity,
		format:      format,
	}
}

type calendarTicker struct {
	m           *Margaid
	location    *time.Location
	granularity CalendarGranularity
	format      string

	ticks []float64
	index int
}

func (t *calendarTicker) label(value float64) string {
	formatted := TimeFromSeconds(value).In(t.location).Format(t.format)
	return svg.EncodeText(formatted, svg.HAlignMiddle)
}

func (t *calendarTicker) start(axis Axis, _ *Series, steps int) float64 {
	t.index = 0
	rangeForAxis := t.m.ranges[axis]
	t.ticks = t.generate(rangeForAxis, steps)

	// No valid calendar boundary inside the range: return a position
	// past the end of the axis so that the drawing loop does not emit
	// a single out-of-range tick.
	if len(t.ticks) == 0 {
		return rangeForAxis.max + 1
	}
	return t.ticks[0]
}

func (t *calendarTicker) next(previous float64) (float64, bool) {
	// Like LabeledTicker, this ticker carries state and assumes a
	// strict linear calling order.
	if t.index >= len(t.ticks) || previous != t.ticks[t.index] {
		return previous, false
	}

	t.index++
	if t.index < len(t.ticks) {
		return t.ticks[t.index], true
	}
	return 0, false
}

func (t *calendarTicker) generate(rangeForAxis minmax, steps int) []float64 {
	loc := t.location
	minTime := TimeFromSeconds(rangeForAxis.min).In(loc)

	var ticks []float64

	switch t.granularity {
	case HourTicks:
		// Walk real time one hour at a time from the first hour boundary
		// at or after the range start. Every visited instant exists, so a
		// spring-forward gap is never walked through (the skipped 02:00
		// tick never appears), while a fall-back repeats the wall hour as
		// two distinct real instants that each get their own tick.
		year, month, day := minTime.Date()
		candidate := time.Date(year, month, day, minTime.Hour(), 0, 0, 0, loc)

		// time.Date may normalize a non-existent wall hour (e.g. 02:00
		// during a spring-forward) forward to 03:00. Step back to the
		// nearest preceding real hour boundary so the Add-walk below
		// reaches every existing hour exactly once.
		if candidate.Hour() != minTime.Hour() || candidate.Minute() != 0 || candidate.Second() != 0 {
			candidate = candidate.Add(-time.Hour)
		}

		for SecondsFromTime(candidate) <= rangeForAxis.max {
			if secs := SecondsFromTime(candidate); secs >= rangeForAxis.min {
				ticks = append(ticks, secs)
			}
			candidate = candidate.Add(time.Hour)
		}

	case DayTicks:
		year, month, day := minTime.Date()
		candidate := time.Date(year, month, day, 0, 0, 0, 0, loc)

		for SecondsFromTime(candidate) <= rangeForAxis.max {
			// time.Date normalizes a non-existent local midnight forward.
			// Compare against the requested wall date to detect that.
			if secs := SecondsFromTime(candidate); secs >= rangeForAxis.min &&
				wallMidnightExists(candidate, year, month, day) {
				ticks = append(ticks, secs)
			}
			// Re-derive the requested wall fields from AddDate so that
			// short and long months need no fixed-second assumptions and
			// the integer fields can never overflow.
			next := candidate.AddDate(0, 0, 1)
			year, month, day = next.Date()
			candidate = time.Date(year, month, day, 0, 0, 0, 0, loc)
		}

	case MonthTicks:
		year, month, _ := minTime.Date()
		candidate := time.Date(year, month, 1, 0, 0, 0, 0, loc)

		for SecondsFromTime(candidate) <= rangeForAxis.max {
			if secs := SecondsFromTime(candidate); secs >= rangeForAxis.min &&
				wallMidnightExists(candidate, year, month, 1) {
				ticks = append(ticks, secs)
			}
			next := candidate.AddDate(0, 1, 0)
			year, month = next.Year(), next.Month()
			candidate = time.Date(year, month, 1, 0, 0, 0, 0, loc)
		}
	}

	return t.thin(ticks, steps)
}

// wallMidnightExists reports whether the wall-clock midnight y/m/d 00:00:00
// exists. Some zones shift clocks at midnight, in which case the requested
// fields come back normalized and no tick is generated.
func wallMidnightExists(t time.Time, year int, month time.Month, day int) bool {
	ty, tm, td := t.Date()
	th, minute, second := t.Clock()
	return ty == year && tm == month && td == day &&
		th == 0 && minute == 0 && second == 0
}

// thin reduces the tick count when there are more ticks than requested
// steps. Ticks are filtered by wall-calendar ordinals so that the retained
// ticks stay on natural boundaries instead of being offset by the range
// start.
func (t *calendarTicker) thin(ticks []float64, steps int) []float64 {
	if steps <= 0 || len(ticks) <= steps {
		return ticks
	}

	var strides []int
	switch t.granularity {
	case HourTicks:
		strides = []int{2, 3, 4, 6, 12}
	case DayTicks:
		strides = []int{2, 7, 14}
	case MonthTicks:
		strides = []int{2, 3, 4, 6, 12}
	}

	needed := (len(ticks) + steps - 1) / steps
	stride := strides[len(strides)-1]
	for _, candidate := range strides {
		if candidate >= needed {
			stride = candidate
			break
		}
	}

	thinned := make([]float64, 0, len(ticks)/stride+1)
	for _, tick := range ticks {
		local := TimeFromSeconds(tick).In(t.location)
		year, month, day := local.Date()

		var ordinal int
		switch t.granularity {
		case HourTicks:
			ordinal = civilSerialDay(year, month, day)*24 + local.Hour()
		case DayTicks:
			ordinal = civilSerialDay(year, month, day)
		case MonthTicks:
			ordinal = year*12 + int(month) - 1
		}

		if ordinal%stride == 0 {
			thinned = append(thinned, tick)
		}
	}
	return thinned
}

// civilSerialDay returns the proleptic Gregorian serial day number
// (Howard Hinnant's daysFromCivil), computed purely from wall-clock date
// fields. It is independent of time zones and DST.
func civilSerialDay(year int, month time.Month, day int) int {
	y := year
	m := int(month)
	if m <= 2 {
		y--
		m += 12
	}

	var era int
	if y >= 0 {
		era = y / 400
	} else {
		era = (y - 399) / 400
	}

	yearOfEra := y - era*400
	dayOfYear := (153*(m-3)+2)/5 + day - 1
	dayOfEra := yearOfEra*365 + yearOfEra/4 - yearOfEra/100 + dayOfYear
	return era*146097 + dayOfEra - 719468
}
