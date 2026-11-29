package margaid

import (
	"math"

	"github.com/erkkah/margaid/svg"
)

// Defaults for vector field rendering. Lengths are in pixels, and the
// scale is in pixels per data unit.
const (
	defaultVectorScale     = 20.0
	defaultArrowHeadLength = 10.0
	defaultArrowHeadWidth  = 7.0
)

// vectorPoint is an alias for the anonymous point type used by the svg
// package, making slices of it directly usable with svg.Polyline and
// svg.Polygon.
type vectorPoint = struct{ X, Y float64 }

// Vector is one sample of a two dimensional vector field: a position
// (X, Y) and the horizontal and vertical components (U, V) at that
// position.
//
// X and Y are projected using the axes selected with UsingAxes. U and V
// are drawn in data units using one pixel scale for both axes, so the
// direction and relative length of the arrow do not depend on the axis
// ranges or their aspect ratio.
type Vector struct {
	X float64
	Y float64
	U float64
	V float64
}

// MakeVector creates a Vector from a position and its components.
func MakeVector(x, y, u, v float64) Vector {
	return Vector{X: x, Y: y, U: u, V: v}
}

// UsingVectorScale sets the arrow length in pixels per data unit.
// The default is 20 pixels per unit. Non-finite or non-positive values
// fall back to the default.
func UsingVectorScale(scale float64) Using {
	return func(o *plotOptions) {
		if isFinite(scale) && scale > 0 {
			o.vectorScale = scale
		} else {
			o.vectorScale = defaultVectorScale
		}
	}
}

// UsingArrowHead sets the arrow head length and width in pixels.
// Negative or non-finite values fall back to the defaults. A zero
// length or width disables the head, leaving a plain shaft.
func UsingArrowHead(length, width float64) Using {
	return func(o *plotOptions) {
		if isFinite(length) && length >= 0 {
			o.arrowHeadLength = length
		} else {
			o.arrowHeadLength = defaultArrowHeadLength
		}
		if isFinite(width) && width >= 0 {
			o.arrowHeadWidth = width
		} else {
			o.arrowHeadWidth = defaultArrowHeadWidth
		}
	}
}

// UsingTitle sets the plot name used by the legend for vector fields.
func UsingTitle(title string) Using {
	return func(o *plotOptions) {
		o.title = title
	}
}

// VectorField draws a field of arrows, one for each vector, and can be
// overlaid on any other plot.
//
// Each arrow starts at the projected position (X, Y) and points in the
// direction of its components (U, V). Both components are scaled by the
// same number of pixels per data unit (see UsingVectorScale), so axis
// ranges, projections and the aspect ratio of the plotting area never
// change the direction or relative length of an arrow.
//
// Edge cases have the following behavior:
//   - Zero length vectors are skipped.
//   - Samples with a non-finite position or component are skipped.
//   - Positions that cannot be projected, such as values <= 0 on a
//     logarithmic axis, are skipped. An axis range <= 0 on a logarithmic
//     axis is a configuration error and is reported like in the other
//     plots.
//   - Arrow heads longer than their arrows are clamped to the arrow
//     length, so the head never extends past the tail.
//   - Shafts and heads are clipped to the plotting area. Arrows crossing
//     the frame are cut off; arrows completely outside it are not drawn.
func (m *Margaid) VectorField(vectors []Vector, using ...Using) {
	options := getPlotOptions(using)

	for _, axis := range []Axis{options.xAxis, options.yAxis} {
		if m.projections[axis] == Log {
			axisRange := m.ranges[axis]
			if axisRange.min <= 0 || axisRange.max <= 0 {
				m.error("Cannot have axis range <= 0 on log scale")
				return
			}
		}
	}

	id := m.addPlot(options.title)
	color := m.getPlotColor(id)

	area := plotBox{
		minX: 0,
		minY: 0,
		maxX: m.width - 2*m.inset,
		maxY: m.height - 2*m.inset,
	}

	m.g.
		StrokeWidth("2px").
		Color(color).
		Transform(
			svg.Translation(m.inset, m.height-m.inset),
			svg.Scaling(1, -1),
		)

	for _, vector := range vectors {
		arrow, ok := m.getVectorArrow(vector, options, area)
		if !ok {
			continue
		}
		if arrow.hasShaft {
			m.g.Segment(arrow.shaft[0].X, arrow.shaft[0].Y, arrow.shaft[1].X, arrow.shaft[1].Y)
		}
		if len(arrow.head) >= 3 {
			m.g.Polygon(arrow.head...)
		}
	}

	m.g.Fill("none").Transform()
}

// vectorArrow is the clipped, drawable geometry of one arrow, in the
// local coordinates of the plotting area.
type vectorArrow struct {
	shaft    [2]vectorPoint
	hasShaft bool
	head     []vectorPoint
}

// getVectorArrow projects a vector and builds its clipped shaft and
// arrow head. It returns false if the vector cannot or need not be
// drawn.
func (m *Margaid) getVectorArrow(vector Vector, options plotOptions, area plotBox) (vectorArrow, bool) {
	if !isFinite(vector.X) || !isFinite(vector.Y) ||
		!isFinite(vector.U) || !isFinite(vector.V) {
		return vectorArrow{}, false
	}

	px, err := m.project(vector.X, options.xAxis)
	if err != nil {
		return vectorArrow{}, false
	}
	py, err := m.project(vector.Y, options.yAxis)
	if err != nil {
		return vectorArrow{}, false
	}
	if !isFinite(px) || !isFinite(py) {
		return vectorArrow{}, false
	}

	// One scale for both axes: the projected position determines where
	// the arrow is, the raw components determine where it points.
	dx := vector.U * options.vectorScale
	dy := vector.V * options.vectorScale
	length := math.Hypot(dx, dy)
	if !isFinite(length) || length == 0 {
		return vectorArrow{}, false
	}

	tail := vectorPoint{X: px, Y: py}
	tip := vectorPoint{X: px + dx, Y: py + dy}
	direction := vectorPoint{X: dx / length, Y: dy / length}

	headLength := options.arrowHeadLength
	if headLength > length {
		headLength = length
	}
	headWidth := options.arrowHeadWidth

	hasHead := headLength > 0 && headWidth > 0
	base := tip
	if hasHead {
		base = vectorPoint{
			X: tip.X - direction.X*headLength,
			Y: tip.Y - direction.Y*headLength,
		}
	}

	var arrow vectorArrow

	if x0, y0, x1, y1, visible := clipSegment(tail.X, tail.Y, base.X, base.Y, area); visible &&
		(x0 != x1 || y0 != y1) {
		arrow.shaft = [2]vectorPoint{{X: x0, Y: y0}, {X: x1, Y: y1}}
		arrow.hasShaft = true
	}

	if hasHead {
		perpendicular := vectorPoint{X: -direction.Y, Y: direction.X}
		halfWidth := headWidth / 2
		triangle := []vectorPoint{
			tip,
			{
				X: base.X + perpendicular.X*halfWidth,
				Y: base.Y + perpendicular.Y*halfWidth,
			},
			{
				X: base.X - perpendicular.X*halfWidth,
				Y: base.Y - perpendicular.Y*halfWidth,
			},
		}
		head := dedupeRing(clipPolygon(triangle, area))
		if len(head) >= 3 && math.Abs(polygonArea(head)) > 1e-9 {
			arrow.head = head
		}
	}

	if !arrow.hasShaft && len(arrow.head) == 0 {
		return vectorArrow{}, false
	}
	return arrow, true
}

// plotBox is the axis aligned rectangle that arrows are clipped to, in
// the local coordinates of the plotting area.
type plotBox struct {
	minX, minY, maxX, maxY float64
}

// clipSegment clips the segment (ax, ay)-(bx, by) to the box using the
// Liang-Barsky algorithm.
func clipSegment(ax, ay, bx, by float64, box plotBox) (x0, y0, x1, y1 float64, visible bool) {
	dx := bx - ax
	dy := by - ay

	enter := 0.0
	leave := 1.0

	clip := func(p, q float64) bool {
		if p == 0 {
			return q >= 0
		}
		r := q / p
		if p < 0 {
			if r > leave {
				return false
			}
			if r > enter {
				enter = r
			}
		} else {
			if r < enter {
				return false
			}
			if r < leave {
				leave = r
			}
		}
		return true
	}

	if !clip(-dx, ax-box.minX) ||
		!clip(dx, box.maxX-ax) ||
		!clip(-dy, ay-box.minY) ||
		!clip(dy, box.maxY-ay) {
		return
	}

	x0 = ax + enter*dx
	y0 = ay + enter*dy
	x1 = ax + leave*dx
	y1 = ay + leave*dy
	visible = true
	return
}

// clipPolygon clips a convex polygon to the box using the
// Sutherland-Hodgman algorithm.
func clipPolygon(polygon []vectorPoint, box plotBox) []vectorPoint {
	type edge struct {
		inside    func(vectorPoint) bool
		intersect func(a, b vectorPoint) vectorPoint
	}

	edges := []edge{
		{
			inside:    func(p vectorPoint) bool { return p.X >= box.minX },
			intersect: func(a, b vectorPoint) vectorPoint { return intersectX(a, b, box.minX) },
		},
		{
			inside:    func(p vectorPoint) bool { return p.X <= box.maxX },
			intersect: func(a, b vectorPoint) vectorPoint { return intersectX(a, b, box.maxX) },
		},
		{
			inside:    func(p vectorPoint) bool { return p.Y >= box.minY },
			intersect: func(a, b vectorPoint) vectorPoint { return intersectY(a, b, box.minY) },
		},
		{
			inside:    func(p vectorPoint) bool { return p.Y <= box.maxY },
			intersect: func(a, b vectorPoint) vectorPoint { return intersectY(a, b, box.maxY) },
		},
	}

	result := polygon
	for _, e := range edges {
		if len(result) == 0 {
			return nil
		}

		input := result
		result = nil

		previous := input[len(input)-1]
		previousInside := e.inside(previous)

		for _, current := range input {
			currentInside := e.inside(current)
			if currentInside {
				if !previousInside {
					result = append(result, e.intersect(previous, current))
				}
				result = append(result, current)
			} else if previousInside {
				result = append(result, e.intersect(previous, current))
			}
			previous = current
			previousInside = currentInside
		}
	}

	return result
}

func intersectX(a, b vectorPoint, x float64) vectorPoint {
	if a.X == b.X {
		return vectorPoint{X: x, Y: a.Y}
	}
	t := (x - a.X) / (b.X - a.X)
	return vectorPoint{X: x, Y: a.Y + t*(b.Y-a.Y)}
}

func intersectY(a, b vectorPoint, y float64) vectorPoint {
	if a.Y == b.Y {
		return vectorPoint{X: a.X, Y: y}
	}
	t := (y - a.Y) / (b.Y - a.Y)
	return vectorPoint{X: a.X + t*(b.X-a.X), Y: y}
}

// dedupeRing removes consecutive duplicate vertices, including a
// duplicate across the closing edge, so clipped polygons contain only
// distinct corners.
func dedupeRing(polygon []vectorPoint) []vectorPoint {
	result := make([]vectorPoint, 0, len(polygon))
	for _, p := range polygon {
		if len(result) > 0 {
			last := result[len(result)-1]
			if last.X == p.X && last.Y == p.Y {
				continue
			}
		}
		result = append(result, p)
	}
	for len(result) > 1 {
		first := result[0]
		last := result[len(result)-1]
		if first.X != last.X || first.Y != last.Y {
			break
		}
		result = result[:len(result)-1]
	}
	return result
}

// polygonArea returns the signed shoelace area of a polygon.
func polygonArea(polygon []vectorPoint) float64 {
	var area float64
	for i, p := range polygon {
		next := polygon[(i+1)%len(polygon)]
		area += p.X*next.Y - next.X*p.Y
	}
	return area / 2
}

// isFinite reports whether v is neither NaN nor +/-Inf.
func isFinite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}
