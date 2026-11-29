package margaid

import (
	"fmt"
	"math"
	"strings"

	"github.com/erkkah/margaid/svg"
)

// RAxis is the radial axis of a polar plot.
// Series X values carry angles in degrees, Y values carry radii.
const RAxis Axis = 'r'

const (
	// arcStep is the maximum angular span, in degrees, between two
	// adjacent points of a drawn polar segment. Subdividing segments
	// keeps wrap-around curves on their short arc and away from the
	// plot center.
	arcStep = 5.0

	// labelOffset is the distance between the outer range circle
	// and the angular direction labels.
	labelOffset = tickSize + textSpacing + 8
)

// polarPoint is one projected point in local polar plot coordinates:
// origin at the plot center, positive Y pointing up.
type polarPoint struct {
	X, Y    float64
	isBreak bool
}

func isFinite(value float64) bool {
	return !math.IsNaN(value) && !math.IsInf(value, 0)
}

func polarXY(radius, angle float64) struct{ X, Y float64 } {
	radians := angle * math.Pi / 180
	return struct{ X, Y float64 }{
		X: radius * math.Cos(radians),
		Y: radius * math.Sin(radians),
	}
}

// circlePath builds a full circle of the given radius around the
// local origin as an SVG path, since the SVG builder has no circle primitive.
func circlePath(radius float64) string {
	return fmt.Sprintf(
		"M%e,0 A%e,%e 0 1 0 %e,0 A%e,%e 0 1 0 %e,0 ",
		-radius, radius, radius, radius, radius, radius, -radius,
	)
}

// polarGeometry returns the plot center in screen coordinates and
// the pixel radius of the outer range circle.
func (m *Margaid) polarGeometry() (polarPoint, float64) {
	center := polarPoint{X: m.width / 2, Y: m.height / 2}
	radius := math.Min(m.width, m.height)/2 - m.inset
	return center, radius
}

// Polar draws an ordered series of angle/radius samples as a continuous
// polar curve. Series X values are angles in degrees, where 0 degrees
// points along the positive X axis and increasing angles run
// counter-clockwise. Series Y values are radii.
//
// The radius range is explicit and shared by subsequent PolarAxis
// drawing on the same diagram.
//
// Sample rules:
//   - Angles are unwrapped across the 0/360 degree boundary along the
//     shortest direction, so adjacent samples stay connected by their
//     short arc instead of being joined through the plot center.
//   - A negative radius is reflected through the origin:
//     (r, angle) becomes (-r, angle+180 degrees), then range-checked.
//   - Non-finite angles or radii are dropped and break the curve.
//   - Radii outside [minRadius, maxRadius] are dropped and break the
//     curve rather than being silently clamped.
//   - An empty series, or one without any valid samples, draws nothing.
func (m *Margaid) Polar(series *Series, minRadius, maxRadius float64) {
	if !isFinite(minRadius) || !isFinite(maxRadius) ||
		minRadius < 0 || minRadius >= maxRadius {
		m.error("Polar requires a finite radius range with 0 <= min < max")
		return
	}

	center, plotRadius := m.polarGeometry()
	if plotRadius <= 0 {
		m.error("Not enough space for a polar plot")
		return
	}

	rRange := minmax{minRadius, maxRadius}
	m.ranges[RAxis] = rRange

	points := m.polarPoints(series, rRange, plotRadius)
	if len(points) == 0 {
		// Empty series or no valid samples: nothing is drawn.
		return
	}

	id := m.addPlot(series.title)
	color := m.getPlotColor(id)

	var path strings.Builder
	for i, p := range points {
		command := "L"
		if i == 0 || p.isBreak {
			command = "M"
		}
		path.WriteString(fmt.Sprintf("%s%e,%e ", command, p.X, p.Y))
	}

	m.g.
		StrokeWidth("3px").
		Fill("none").
		Stroke(color).
		Transform(
			svg.Translation(center.X, center.Y),
			svg.Scaling(1, -1),
		).
		Path(path.String()).
		Transform()
}

// polarPoints projects an ordered angle/radius series to local plot
// coordinates. Segments between adjacent valid samples are subdivided
// into short chord steps, which keeps the drawn curve on the short arc
// and guarantees that wrap-around segments never cut across the center.
func (m *Margaid) polarPoints(series *Series, rRange minmax, plotRadius float64) []polarPoint {
	type sample struct {
		angle  float64
		radius float64
	}

	var samples []sample
	var breaks []bool

	havePrevious := false
	previousAngle := 0.0

	values := series.Values()
	for values.Next() {
		v := values.Get()

		if !isFinite(v.X) || !isFinite(v.Y) {
			havePrevious = false
			continue
		}

		angle, radius := v.X, v.Y

		// Reflect negative radii through the origin.
		if radius < 0 {
			radius = -radius
			angle += 180
		}

		// Out-of-range samples are dropped and break the curve.
		if radius < rRange.min || radius > rRange.max {
			havePrevious = false
			continue
		}

		// Unwrap angles along the shortest direction so that
		// crossing 0/360 degrees preserves adjacency.
		if havePrevious {
			for angle-previousAngle > 180 {
				angle -= 360
			}
			for angle-previousAngle < -180 {
				angle += 360
			}
		}

		breaks = append(breaks, !havePrevious)
		samples = append(samples, sample{angle, radius})
		previousAngle = angle
		havePrevious = true
	}

	project := func(angle, radius float64) polarPoint {
		screenRadius := plotRadius * (radius - rRange.min) / (rRange.max - rRange.min)
		point := polarXY(screenRadius, angle)
		return polarPoint{X: point.X, Y: point.Y}
	}

	var points []polarPoint

	for i, current := range samples {
		start := project(current.angle, current.radius)
		start.isBreak = breaks[i]
		points = append(points, start)

		if i+1 >= len(samples) || breaks[i+1] {
			continue
		}

		next := samples[i+1]
		delta := next.angle - current.angle
		steps := int(math.Ceil(math.Abs(delta) / arcStep))
		if steps < 1 {
			steps = 1
		}

		// Intermediate steps only; the next sample emits its own point.
		for step := 1; step < steps; step++ {
			t := float64(step) / float64(steps)
			angle := current.angle + delta*t
			radius := current.radius + (next.radius-current.radius)*t
			points = append(points, project(angle, radius))
		}
	}

	return points
}

// PolarAxis draws the polar coordinate system: the outer range circle,
// angular direction spokes every 45 degrees with degree labels and a
// counter-clockwise direction arrow, and radial ticks produced by the
// given ticker. The ticker is driven by the explicit Polar radius range
// and must not depend on series data (use ValueTicker or TimeTicker).
// When grid is true, each radial tick also gets a concentric grid circle.
func (m *Margaid) PolarAxis(ticker Ticker, grid bool, title string) {
	rRange := m.ranges[RAxis]
	center, plotRadius := m.polarGeometry()

	if plotRadius <= 0 {
		m.error("Not enough space for a polar plot")
		return
	}

	m.g.
		Transform(
			svg.Translation(center.X, center.Y),
			svg.Scaling(1, -1),
		).
		StrokeWidth("1px").
		Stroke("black").
		Fill("none")

	// Outer range circle
	m.g.Path(circlePath(plotRadius))

	// Angular direction spokes
	for angle := 0.0; angle < 360; angle += 45 {
		m.g.Polyline(
			struct{ X, Y float64 }{0, 0},
			polarXY(plotRadius, angle),
		)
	}

	// Counter-clockwise direction arrow
	const (
		arrowRadiusFactor = 0.85
		arrowStart        = 20.0
		arrowEnd          = 55.0
		headLength        = 12.0
		headWidth         = 5.0
	)

	arrowRadius := plotRadius * arrowRadiusFactor
	var arrow []struct{ X, Y float64 }
	for angle := arrowStart; angle < arrowEnd; angle += arcStep {
		arrow = append(arrow, polarXY(arrowRadius, angle))
	}
	arrow = append(arrow, polarXY(arrowRadius, arrowEnd))
	m.g.Polyline(arrow...)

	tip := polarXY(arrowRadius, arrowEnd)
	tangent := (arrowEnd + 90) * math.Pi / 180
	back := polarPoint{
		X: tip.X - headLength*math.Cos(tangent),
		Y: tip.Y - headLength*math.Sin(tangent),
	}
	radial := arrowEnd * math.Pi / 180
	base1 := polarPoint{
		X: back.X + headWidth*math.Cos(radial),
		Y: back.Y + headWidth*math.Sin(radial),
	}
	base2 := polarPoint{
		X: back.X - headWidth*math.Cos(radial),
		Y: back.Y - headWidth*math.Sin(radial),
	}
	head := fmt.Sprintf("M%e,%e L%e,%e L%e,%e Z",
		tip.X, tip.Y, base1.X, base1.Y, base2.X, base2.Y)
	m.g.Fill("black").Path(head).Fill("none")

	// Radial ticks and optional grid circles
	steps := plotRadius / tickDistance
	start := ticker.start(RAxis, nil, int(steps))

	type radialTick struct {
		value  float64
		screen float64
	}
	var ticks []radialTick

	tick, hasMore := start, true
	for tick <= rRange.max && hasMore {
		if tick >= rRange.min {
			screen := plotRadius * (tick - rRange.min) / (rRange.max - rRange.min)
			if screen > 0 {
				ticks = append(ticks, radialTick{tick, screen})

				// Tick mark crossing the 0 degree spoke
				m.g.Polyline(
					struct{ X, Y float64 }{screen, -tickSize},
					struct{ X, Y float64 }{screen, tickSize},
				)

				if grid {
					m.g.
						StrokeWidth("0.5px").
						Stroke("gray").
						Path(circlePath(screen)).
						StrokeWidth("1px").
						Stroke("black")
				}
			}
		}
		tick, hasMore = ticker.next(tick)
	}

	// Labels are drawn in screen coordinates, outside the Y-flipped transform
	m.g.
		Transform().
		Font(m.labelFamily, fmt.Sprintf("%dpx", m.labelSize)).
		FontStyle(svg.StyleNormal, svg.WeightNormal).
		Fill("black")

	// Radial tick labels, placed along the 0 degree direction
	m.g.Alignment(svg.HAlignStart, svg.VAlignCentral)
	for _, t := range ticks {
		m.g.Text(center.X+t.screen+textSpacing, center.Y, ticker.label(t.value))
	}

	// Angular direction labels
	m.g.Alignment(svg.HAlignMiddle, svg.VAlignCentral)
	for angle := 0.0; angle < 360; angle += 45 {
		labelRadius := plotRadius + labelOffset
		position := polarXY(labelRadius, angle)
		m.g.Text(center.X+position.X, center.Y-position.Y,
			fmt.Sprintf("%d°", int(angle)))
	}

	if title != "" {
		m.g.
			FontStyle(svg.StyleNormal, svg.WeightBold).
			Alignment(svg.HAlignMiddle, svg.VAlignCentral)
		m.g.Text(m.width/2, m.inset/2, title)
	}
}
