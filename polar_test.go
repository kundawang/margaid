package margaid

import (
	"bytes"
	"fmt"
	"math"
	"strings"
	"testing"

	"github.com/erkkah/margaid/xt"
)

const (
	polarTestWidth     = 400
	polarTestHeight    = 400
	polarTestMinR      = 0.0
	polarTestMaxR      = 2.0
	polarTestTolerance = 0.0001
)

func newPolarDiagram() *Margaid {
	return New(polarTestWidth, polarTestHeight, WithInset(50))
}

func polarTestSeries() *Series {
	s := NewSeries()
	s.Add(
		MakeValue(350, 2),
		MakeValue(10, 2),
		MakeValue(90, 2),
	)
	return s
}

func TestPolarShortWrapArc(t *testing.T) {
	x := xt.X(t)

	m := newPolarDiagram()
	s := polarTestSeries()

	points := m.polarPoints(s, minmax{polarTestMinR, polarTestMaxR}, m.mustPolarRadius())

	// First and last projected endpoints
	first := points[0]
	last := points[len(points)-1]

	// 350 degrees is 10 degrees below the positive X axis:
	// x = r*cos(350), y = r*sin(350)
	expectedFirst := polarXY(polarTestPlotRadius(), 350)
	x.Assert(math.Abs(first.X-expectedFirst.X) < polarTestTolerance, "first endpoint X")
	x.Assert(math.Abs(first.Y-expectedFirst.Y) < polarTestTolerance, "first endpoint Y")

	// 90 degrees points straight up along the positive Y axis
	x.Assert(math.Abs(last.X-0.0) < polarTestTolerance, "last endpoint X")
	x.Assert(math.Abs(last.Y-polarTestPlotRadius()) < polarTestTolerance, "last endpoint Y")

	// The 10-degree sample stays on its unwrapped short arc (370 degrees),
	// never jumping through the center: every point stays near the outer radius
	for _, p := range points {
		distance := math.Hypot(p.X, p.Y)
		x.Assert(math.Abs(distance-polarTestPlotRadius()) < polarTestTolerance,
			"wrap-around segment must not cut across center")
	}

	// Unwrapped angles span 350 -> 370 -> 450, i.e. the short
	// counter-clockwise arc crossing 0/360 degrees. The 10-degree
	// sample is reached from below through angle 0 and then sits
	// above the X axis.
	x.True(points[0].Y < 0, "350 degree start is below the X axis")
	crossedZero := false
	for _, p := range points[1:] {
		if p.Y > 0 {
			crossedZero = true
			break
		}
	}
	x.True(crossedZero, "short arc crosses 0 degrees counter-clockwise")
}

func TestPolarAxisDirections(t *testing.T) {
	x := xt.X(t)

	m := newPolarDiagram()
	center, radius := m.polarGeometry()

	cardinals := []struct {
		angle    float64
		expected polarPoint
	}{
		{0, polarPoint{X: center.X + radius, Y: center.Y}},
		{90, polarPoint{X: center.X, Y: center.Y - radius}},
		{180, polarPoint{X: center.X - radius, Y: center.Y}},
		{270, polarPoint{X: center.X, Y: center.Y + radius}},
	}

	s := NewSeries()
	for _, c := range cardinals {
		s.Add(MakeValue(c.angle, 2))
	}

	points := m.polarPoints(s, minmax{polarTestMinR, polarTestMaxR}, radius)

	for _, c := range cardinals {
		found := false
		for _, p := range points {
			// Apply the Polar() screen transform: translate to
			// center and flip Y.
			screen := polarPoint{X: center.X + p.X, Y: center.Y - p.Y}
			if math.Abs(screen.X-c.expected.X) < polarTestTolerance &&
				math.Abs(screen.Y-c.expected.Y) < polarTestTolerance {
				found = true
				break
			}
		}
		x.True(found, "cardinal direction", c.angle, "degrees")
	}
}

func TestPolarEndpoints(t *testing.T) {
	x := xt.X(t)

	m := newPolarDiagram()
	s := polarTestSeries()
	points := m.polarPoints(s, minmax{polarTestMinR, polarTestMaxR}, polarTestPlotRadius())
	m.Polar(s, polarTestMinR, polarTestMaxR)

	var rendered bytes.Buffer
	err := m.Render(&rendered)
	x.Nil(err)

	output := rendered.String()
	x.True(strings.HasPrefix(output, "<svg"), "renders SVG")
	x.True(strings.Contains(output, "<path"), "renders a continuous path")

	// The curve path is the only stroked path starting at the
	// 350-degree point. It must not pass through the local origin.
	curvePath := fmt.Sprintf("M%e", points[0].X)
	x.True(strings.Contains(output, curvePath), "curve starts at first sample")
	for _, segment := range strings.Split(output, "d=\"") {
		if strings.HasPrefix(segment, curvePath) {
			x.False(strings.Contains(segment, "L0,0") ||
				strings.Contains(segment, "L0.000000e+00,0"),
				"no segment joins through the center")
		}
	}

	// Final endpoint is at 90 degrees: zero X (up to FP residual),
	// outer radius Y, expressed in %e format.
	last := points[len(points)-1]
	x.True(math.Abs(last.X) < polarTestTolerance, "90 degree endpoint X")
	x.True(math.Abs(last.Y-polarTestPlotRadius()) < polarTestTolerance,
		"90 degree endpoint Y")
	x.True(strings.Contains(output, fmt.Sprintf("%e,%e", last.X, last.Y)),
		"endpoint is rendered")
}

func TestPolarNegativeRadius(t *testing.T) {
	x := xt.X(t)

	m := newPolarDiagram()
	_, radius := m.polarGeometry()

	// r=-2 at 0 degrees is reflected to r=2 at 180 degrees
	s := NewSeries()
	s.Add(MakeValue(0, -2))
	points := m.polarPoints(s, minmax{0, 2}, radius)
	x.Equal(len(points), 1)
	x.Assert(math.Abs(points[0].X+radius) < polarTestTolerance, "reflected X")
	x.Assert(math.Abs(points[0].Y) < polarTestTolerance, "reflected Y")
}

func TestPolarNonFinite(t *testing.T) {
	x := xt.X(t)

	m := newPolarDiagram()
	_, radius := m.polarGeometry()

	s := NewSeries()
	s.Add(
		MakeValue(0, 1),
		MakeValue(math.NaN(), 1),
		MakeValue(45, math.Inf(1)),
		MakeValue(90, 1),
	)
	points := m.polarPoints(s, minmax{0, 2}, radius)

	// Two valid samples, but the non-finite values break the curve:
	// both remaining points must be marked as segment starts.
	x.Equal(len(points), 2)
	x.True(points[0].isBreak, "first point starts a segment")
	x.True(points[1].isBreak, "point after non-finite sample starts a new segment")
}

func TestPolarOutOfRange(t *testing.T) {
	x := xt.X(t)

	m := newPolarDiagram()
	_, radius := m.polarGeometry()

	s := NewSeries()
	s.Add(
		MakeValue(0, 1),
		MakeValue(45, 3),   // above max
		MakeValue(90, -1),  // reflected to r=1 at 270, still in range
		MakeValue(135, -3), // reflected to r=3 at 315, out of range
	)
	points := m.polarPoints(s, minmax{0, 2}, radius)

	// Two valid samples; the out-of-range ones break adjacency,
	// so no connecting subdivisions are generated.
	x.Equal(len(points), 2)
	for _, p := range points {
		x.True(p.isBreak, "all surviving points are separate segment starts")
	}

	// The negative in-range sample is reflected to 270 degrees (downwards)
	x.Assert(math.Abs(points[1].X) < polarTestTolerance, "reflected point X")
	x.Assert(points[1].Y < 0, "reflected point points down")
}

func TestPolarEmpty(t *testing.T) {
	x := xt.X(t)

	m := newPolarDiagram()
	s := NewSeries()
	before := len(m.plots)
	m.Polar(s, 0, 2)
	x.Equal(len(m.plots), before, "empty series adds no plot")

	var rendered bytes.Buffer
	x.Nil(m.Render(&rendered))
}

func TestPolarBadRange(t *testing.T) {
	x := xt.X(t)

	m := newPolarDiagram()
	s := polarTestSeries()

	m.Polar(s, 2, 2)  // empty range
	m.Polar(s, -1, 2) // negative minimum
	m.Polar(s, 0, -1) // inverted range
	m.Polar(s, 0, math.NaN())

	var rendered bytes.Buffer
	x.Nil(m.Render(&rendered))
	x.True(strings.Contains(rendered.String(), "red"), "bad ranges report an error")
}

func TestPolarStoresExplicitRadiusRange(t *testing.T) {
	x := xt.X(t)

	m := newPolarDiagram()
	m.Polar(polarTestSeries(), 0.5, 2.5)
	x.Equal(m.ranges[RAxis], minmax{0.5, 2.5})
}

// helpers

func (m *Margaid) mustPolarRadius() float64 {
	_, radius := m.polarGeometry()
	return radius
}

func polarTestPlotRadius() float64 {
	m := newPolarDiagram()
	_, radius := m.polarGeometry()
	return radius
}
