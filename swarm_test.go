package margaid

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/erkkah/margaid/xt"
)

var (
	circlePattern = regexp.MustCompile(
		`<circle(?:\s+[a-z-]+="[^"]*")*\s+cx="([^"]+)"\s+cy="([^"]+)"\s+r="([^"]+)"`)
	// defsPattern matches the marker definitions, which also contain
	// circles but are never plot output.
	defsPattern = regexp.MustCompile(`<defs>.*</defs>`)
)

// drawnCircle is one circle parsed back out of rendered SVG output.
type drawnCircle struct {
	cx, cy, r float64
}

// renderSVG renders a diagram to a string.
func renderSVG(m *Margaid) string {
	var builder strings.Builder
	m.Render(&builder)
	return builder.String()
}

// circles extracts all plotted circles from rendered SVG, in drawing
// order. Marker definitions are stripped first: they are part of every
// image, but they are not plot output.
func circles(rendered string) []drawnCircle {
	var result []drawnCircle
	plotOnly := defsPattern.ReplaceAllString(rendered, "")
	for _, match := range circlePattern.FindAllStringSubmatch(plotOnly, -1) {
		cx, _ := strconv.ParseFloat(match[1], 64)
		cy, _ := strconv.ParseFloat(match[2], 64)
		r, _ := strconv.ParseFloat(match[3], 64)
		result = append(result, drawnCircle{cx: cx, cy: cy, r: r})
	}
	return result
}

// swarmDiagram creates a 200x200 diagram with a 72x72 plotting area
// (default inset 64). X is fixed to [0..4] and Y to [0..100], so the
// baseline is projected onto the vertical axis.
func swarmDiagram(options ...Option) *Margaid {
	base := []Option{
		WithRange(XAxis, 0, 4),
		WithRange(YAxis, 0, 100),
	}
	return New(200, 200, append(base, options...)...)
}

// swarmX returns the X position in the plotting area for a value in
// the [0..4] axis range (72 pixels wide).
func swarmX(value float64) float64 {
	return value / 4 * 72
}

// swarmY returns the Y position in the plotting area for a value in
// the [0..100] axis range (72 pixels high).
func swarmY(value float64) float64 {
	return value / 100 * 72
}

func closeTo(a, b float64) bool {
	return math.Abs(a-b) < 1e-6
}

// TestSwarmRealProjection keeps dots at their true X projection and
// spreads equal X values around the baseline.
func TestSwarmRealProjection(t *testing.T) {
	x := xt.X(t)

	series := NewSeries()
	series.Add(
		MakeValue(1, 10),
		MakeValue(1, 10),
		MakeValue(1, 10),
		MakeValue(2, 10),
	)

	diagram := swarmDiagram()
	diagram.Swarm(series, UsingBaseline(50))
	rendered := renderSVG(diagram)

	dots := circles(rendered)
	x.Equal(len(dots), 4, "One dot per sample: "+rendered)

	// Every dot keeps the projected X of its value, regardless of
	// how it is stacked vertically.
	for _, dot := range dots {
		if closeTo(dot.cx, swarmX(1)) {
			continue
		}
		x.True(closeTo(dot.cx, swarmX(2)), "Unexpected X position: "+rendered)
	}

	// The three equal-X dots cannot overlap, and the odd one out is
	// not moved vertically: it stays on the baseline.
	equal := []drawnCircle{}
	alone := drawnCircle{}
	for _, dot := range dots {
		if closeTo(dot.cx, swarmX(1)) {
			equal = append(equal, dot)
		} else {
			alone = dot
		}
	}
	x.Equal(len(equal), 3, "Expected three equal-X dots: "+rendered)
	x.True(closeTo(alone.cy, swarmY(50)), "Adjacent dot moved off the baseline: "+rendered)

	for i := range equal {
		for j := i + 1; j < len(equal); j++ {
			distance := math.Hypot(equal[i].cx-equal[j].cx, equal[i].cy-equal[j].cy)
			x.True(distance >= 2*equal[i].r-1e-6,
				fmt.Sprintf("Equal-X dots %d and %d overlap: %v", i, j, equal))
		}
	}

	// Stacking alternates around the baseline: the first dot is on
	// it, the others are one diameter above and below.
	x.True(closeTo(equal[0].cy, swarmY(50)), "First dot should stay on the baseline: "+rendered)
	x.True(closeTo(equal[1].cy, swarmY(50)+2*equal[1].r), "Second dot should stack up: "+rendered)
	x.True(closeTo(equal[2].cy, swarmY(50)-2*equal[2].r), "Third dot should stack down: "+rendered)
}

// TestSwarmStableOrder checks that the stacking order is stable and
// that re-rendering the same input produces byte-identical SVG.
func TestSwarmStableOrder(t *testing.T) {
	x := xt.X(t)

	series := NewSeries()
	series.Add(
		MakeValue(1, 0),
		MakeValue(1, 0),
		MakeValue(1, 0),
		MakeValue(2, 0),
	)

	first := renderSVG(swarmDiagramWith(series))
	second := renderSVG(swarmDiagramWith(series))
	x.Equal(first, second, "Repeated rendering must produce identical SVG")

	// A freshly built diagram must produce the same bytes as well.
	third := renderSVG(swarmDiagramWith(cloneSeries(series)))
	x.Equal(first, third, "Fresh rendering must produce identical SVG")

	// The third equal-X dot stacks below the baseline both times.
	dots := circles(first)
	x.Equal(len(dots), 4, "One dot per sample: "+first)
	x.True(dots[2].cy < dots[0].cy, "Stacking order changed: "+first)
	x.True(dots[0].cy < dots[1].cy, "Stacking order changed: "+first)
}

// swarmDiagramWith builds the fixed diagram used by the stability test.
func swarmDiagramWith(series *Series) *Margaid {
	diagram := swarmDiagram()
	diagram.Swarm(series, UsingBaseline(50))
	diagram.Frame()
	diagram.Legend(RightTop)
	return diagram
}

// cloneSeries copies values into a new, untitled series.
func cloneSeries(series *Series) *Series {
	clone := NewSeries()
	values := series.Values()
	for values.Next() {
		clone.Add(values.Get())
	}
	return clone
}

// TestSwarmTwoSeries checks that a second series stacks independently
// and gets its own color and legend entry.
func TestSwarmTwoSeries(t *testing.T) {
	x := xt.X(t)

	a := NewSeries(Titled("A"))
	a.Add(MakeValue(2, 1), MakeValue(2, 1))
	b := NewSeries(Titled("B"))
	b.Add(MakeValue(2, 1), MakeValue(2, 1))

	diagram := swarmDiagram()
	diagram.Swarm(a, UsingBaseline(50))
	diagram.Swarm(b, UsingBaseline(50))
	diagram.Legend(RightTop)
	rendered := renderSVG(diagram)

	dots := circles(rendered)
	x.Equal(len(dots), 4, "One dot per sample: "+rendered)

	// Series B starts over on the baseline instead of being pushed
	// around by series A: it does not depend on series A's stack.
	diagramA := swarmDiagram()
	diagramA.Swarm(a, UsingBaseline(50))
	renderedA := renderSVG(diagramA)
	dotsA := circles(renderedA)
	x.Equal(len(dotsA), 2)

	x.True(closeTo(dots[2].cx, dots[0].cx), "Series B X changed: "+rendered)
	x.True(closeTo(dots[2].cy, swarmY(50)), "Series B should start on the baseline: "+rendered)

	// The two series get different colors and both show up in the legend.
	colors := regexp.MustCompile(`fill="(hsl\([^)]*\))"`).FindAllStringSubmatch(rendered, -1)
	x.True(len(colors) >= 2, "Expected two plot colors: "+rendered)
	x.True(colors[0][1] != colors[1][1], "Series colors should differ: "+rendered)
	x.True(strings.Contains(rendered, ">A<"), "Legend entry A missing: "+rendered)
	x.True(strings.Contains(rendered, ">B<"), "Legend entry B missing: "+rendered)
}

// TestSwarmWithinPlotArea keeps dots inside the plotting area, even
// when the baseline sits on an edge or outside the axis range.
func TestSwarmWithinPlotArea(t *testing.T) {
	x := xt.X(t)

	for _, baseline := range []float64{0, 100, -50, 150} {
		series := NewSeries()
		for i := 0; i < 5; i++ {
			series.Add(MakeValue(1, float64(i)))
		}

		diagram := swarmDiagram()
		diagram.Swarm(series, UsingBaseline(baseline))
		dots := circles(renderSVG(diagram))
		x.Equal(len(dots), 5, "One dot per sample")

		for _, dot := range dots {
			x.True(dot.cy-dot.r >= -1e-6, "Dot above the plot area")
			x.True(dot.cy+dot.r <= 72+1e-6, "Dot below the plot area")
			x.True(dot.cx-dot.r >= -1e-6, "Dot left of the plot area")
			x.True(dot.cx+dot.r <= 72+1e-6, "Dot right of the plot area")
		}

		// No two dots of this series overlap either.
		for i := range dots {
			for j := i + 1; j < len(dots); j++ {
				distance := math.Hypot(dots[i].cx-dots[j].cx, dots[i].cy-dots[j].cy)
				x.True(distance >= 2*dots[i].r-1e-6, "Dots overlap")
			}
		}
	}
}

// TestSwarmEmptyAndInvalidInput checks the edge cases without drawing.
func TestSwarmEmptyAndInvalidInput(t *testing.T) {
	x := xt.X(t)

	// Empty series draw nothing and add no legend entry.
	diagram := swarmDiagram()
	diagram.Swarm(NewSeries(Titled("empty")))
	rendered := renderSVG(diagram)
	x.False(strings.Contains(rendered, "hsl("), "Empty series should not draw: "+rendered)

	// Samples with non-finite X are skipped, finite ones still draw.
	nan := math.NaN()
	series := NewSeries()
	series.Add(
		MakeValue(nan, 1),
		MakeValue(math.Inf(1), 1),
		MakeValue(math.Inf(-1), 1),
		MakeValue(1, nan),
		MakeValue(2, 1),
	)
	diagram = swarmDiagram()
	diagram.Swarm(series)
	rendered = renderSVG(diagram)
	dots := circles(rendered)
	x.Equal(len(dots), 2, "Only finite X values should draw: "+rendered)
	x.False(strings.Contains(rendered, "NaN"), "NaN leaked into output")
	x.False(strings.Contains(rendered, "Inf"), "Inf leaked into output")

	// An invalid logarithmic range is reported like in other plots.
	diagram = swarmDiagram(WithRange(YAxis, -1, 100), WithProjection(YAxis, Log))
	diagram.Swarm(series)
	rendered = renderSVG(diagram)
	x.True(strings.Contains(rendered, "Cannot have axis range"),
		"Expected log range error: "+rendered)
	x.False(strings.Contains(rendered, "hsl("), "No dots on invalid range: "+rendered)

	// A non-positive X cannot be projected on a log axis: skipped.
	series = NewSeries()
	series.Add(MakeValue(0, 1), MakeValue(2, 1))
	diagram = swarmDiagram(WithRange(XAxis, 1, 10), WithProjection(XAxis, Log))
	diagram.Swarm(series)
	dots = circles(renderSVG(diagram))
	x.Equal(len(dots), 1, "Non-projectable X should be skipped")
}

// TestSwarmSecondaryAxes checks that both the X and Y axis selection
// is respected.
func TestSwarmSecondaryAxes(t *testing.T) {
	x := xt.X(t)

	series := NewSeries()
	series.Add(MakeValue(1, 0), MakeValue(1, 0))

	diagram := New(200, 200,
		WithRange(X1Axis, 0, 4),
		WithRange(Y2Axis, 0, 100),
		WithRange(X2Axis, 0, 8),
	)
	diagram.Swarm(series, UsingAxes(X2Axis, Y2Axis), UsingBaseline(50))
	rendered := renderSVG(diagram)

	dots := circles(rendered)
	x.Equal(len(dots), 2, "One dot per sample: "+rendered)
	// X2 range [0..8]: value 1 projects to 9 of 72 pixels.
	for _, dot := range dots {
		x.True(closeTo(dot.cx, 9), "Dot should use the X2 axis: "+rendered)
	}
}

// TestSwarmRadiusOption checks the configurable dot radius and its
// fallback for unusable values.
func TestSwarmRadiusOption(t *testing.T) {
	x := xt.X(t)

	series := NewSeries()
	series.Add(MakeValue(1, 0), MakeValue(1, 0))

	diagram := swarmDiagram()
	diagram.Swarm(series, UsingDotRadius(7))
	dots := circles(renderSVG(diagram))
	x.Equal(len(dots), 2)
	x.True(closeTo(dots[0].r, 7), "Custom radius ignored")
	// The vertical spacing follows the radius.
	x.True(closeTo(dots[1].cy-dots[0].cy, 14), "Spacing should follow the radius")

	for _, radius := range []float64{0, -3, math.NaN(), math.Inf(1)} {
		diagram = swarmDiagram()
		diagram.Swarm(series, UsingDotRadius(radius))
		dots = circles(renderSVG(diagram))
		x.Equal(len(dots), 2)
		x.True(closeTo(dots[0].r, defaultSwarmRadius), "Invalid radius should fall back")
	}
}

// TestSwarmNearbyX checks that nearby but distinct X values, closer
// than a dot diameter, are separated vertically only as needed.
func TestSwarmNearbyX(t *testing.T) {
	x := xt.X(t)

	series := NewSeries()
	series.Add(MakeValue(1, 0), MakeValue(1.01, 0), MakeValue(1, 0))

	diagram := swarmDiagram()
	diagram.Swarm(series, UsingBaseline(50))
	rendered := renderSVG(diagram)
	dots := circles(rendered)
	x.Equal(len(dots), 3, "One dot per sample: "+rendered)

	x.True(closeTo(dots[0].cx, swarmX(1)), "X position changed: "+rendered)
	x.True(closeTo(dots[1].cx, swarmX(1.01)), "X position changed: "+rendered)
	x.True(closeTo(dots[2].cx, swarmX(1)), "X position changed: "+rendered)

	for i := range dots {
		for j := i + 1; j < len(dots); j++ {
			distance := math.Hypot(dots[i].cx-dots[j].cx, dots[i].cy-dots[j].cy)
			x.True(distance >= 2*dots[i].r-1e-6,
				fmt.Sprintf("Dots %d and %d overlap", i, j))
		}
	}
}

// TestSwarmDenseFallback checks that a swarm denser than the plotting
// area can hold still produces a dot per sample, deterministically,
// without leaking invalid coordinates.
func TestSwarmDenseFallback(t *testing.T) {
	x := xt.X(t)

	series := NewSeries()
	const samples = 500
	for i := 0; i < samples; i++ {
		series.Add(MakeValue(1, 0))
	}

	first := renderSVG(swarmDiagramWith(series))
	second := renderSVG(swarmDiagramWith(cloneSeries(series)))
	x.Equal(first, second, "Dense swarms must be reproducible")

	dots := circles(first)
	x.Equal(len(dots), samples, "One dot per sample")
	x.False(strings.Contains(first, "NaN"), "NaN leaked into output")

	for _, dot := range dots {
		x.True(closeTo(dot.cx, swarmX(1)), "Dense dot left its X projection")
		x.True(dot.cy-dot.r >= -1e-6 && dot.cy+dot.r <= 72+1e-6,
			"Dense dot left the plot area")
	}
}

// TestSwarmDefaultLayout checks the behaviour without explicit options:
// the default baseline is Y = 0 and dots respect inset and padding.
func TestSwarmDefaultLayout(t *testing.T) {
	x := xt.X(t)

	series := NewSeries()
	series.Add(MakeValue(0, 0), MakeValue(0, 0))

	diagram := New(200, 200,
		WithRange(XAxis, 0, 4),
		WithRange(YAxis, 0, 100),
		WithPadding(10),
	)
	diagram.Swarm(series)
	rendered := renderSVG(diagram)
	dots := circles(rendered)
	x.Equal(len(dots), 2, "One dot per sample: "+rendered)

	// Default baseline 0 projects to the bottom of the padded area.
	// Padding is 10% of 72 pixels, so the baseline is at 7.2. The first
	// dot sits on it, the second one diameter above. Padding narrows
	// the X projection as well, putting X = 0 at 7.2.
	x.True(closeTo(dots[0].cx, 7.2), "Padding should affect the X projection: "+rendered)
	x.True(closeTo(dots[0].cy, 7.2), "Default baseline stack wrong: "+rendered)
	x.True(closeTo(dots[1].cy, 7.2+6), "Default baseline stack wrong: "+rendered)
}

// TestSwarmOverlaysLine checks that swarms can be overlaid with the
// existing plot types without disturbing them.
func TestSwarmOverlaysLine(t *testing.T) {
	x := xt.X(t)

	line := NewSeries()
	line.Add(MakeValue(0, 0), MakeValue(4, 100))

	swarm := NewSeries()
	swarm.Add(MakeValue(2, 0), MakeValue(2, 0))

	diagram := swarmDiagram()
	diagram.Swarm(swarm, UsingBaseline(50))
	diagram.Line(line)
	rendered := renderSVG(diagram)

	x.True(strings.Contains(rendered, `d="M0,0 L72,72 "`),
		"Line plot changed: "+rendered)
	x.Equal(len(circles(rendered)), 2, "Swarm dots missing: "+rendered)
}
