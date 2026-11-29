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

// drawnPath is one subpath parsed back out of rendered SVG output.
type drawnPath struct {
	points []struct{ X, Y float64 }
	closed bool
}

var (
	pathDataPattern  = regexp.MustCompile(`d="([^"]*)"`)
	pathTokenPattern = regexp.MustCompile(
		`[MLZ]|-?[0-9]+(?:\.[0-9]+)?(?:[eE][-+]?[0-9]+)?`)
)

// extractPaths parses every path subpath from rendered SVG in drawing
// order. Consecutive figures may be merged into one path element by the
// SVG builder, so subpaths rather than elements are returned.
func extractPaths(rendered string) []drawnPath {
	var paths []drawnPath

	for _, match := range pathDataPattern.FindAllStringSubmatch(rendered, -1) {
		tokens := pathTokenPattern.FindAllString(match[1], -1)
		var current *drawnPath

		for i := 0; i < len(tokens); {
			switch tokens[i] {
			case "M", "L":
				x, _ := strconv.ParseFloat(tokens[i+1], 64)
				y, _ := strconv.ParseFloat(tokens[i+2], 64)
				if tokens[i] == "M" {
					if current != nil {
						paths = append(paths, *current)
					}
					current = &drawnPath{}
				}
				current.points = append(current.points, struct{ X, Y float64 }{x, y})
				i += 3
			case "Z":
				if current != nil {
					current.closed = true
				}
				i++
			default:
				i++
			}
		}
		if current != nil {
			paths = append(paths, *current)
		}
	}

	return paths
}

func renderSVG(m *Margaid) string {
	var builder strings.Builder
	m.Render(&builder)
	return builder.String()
}

// vectorDiagram creates a 200x200 diagram with a 72x72 plotting area
// (default inset 64) centered on the origin.
func vectorDiagram(options ...Option) *Margaid {
	base := []Option{
		WithRange(XAxis, -10, 10),
		WithRange(YAxis, -10, 10),
	}
	return New(200, 200, append(base, options...)...)
}

func closeTo(a, b float64) bool {
	return math.Abs(a-b) < 1e-4
}

func pointClose(a, b struct{ X, Y float64 }) bool {
	return closeTo(a.X, b.X) && closeTo(a.Y, b.Y)
}

func pointString(p struct{ X, Y float64 }) string {
	return fmt.Sprintf("(%v, %v)", p.X, p.Y)
}

// loadBearingPaths splits rendered output into shaft and head subpaths.
func loadBearingPaths(t *testing.T, rendered string) (shafts, heads []drawnPath) {
	t.Helper()
	for _, path := range extractPaths(rendered) {
		if len(path.points) < 2 {
			continue
		}
		if path.closed {
			heads = append(heads, path)
		} else {
			shafts = append(shafts, path)
		}
	}
	return
}

// TestVectorFixedVectorsAtOrigin checks the three fixed vectors
// (1,0), (0,1) and (-1,-1) at (0,0) against exact SVG endpoints and
// arrow head directions.
func TestVectorFixedVectorsAtOrigin(t *testing.T) {
	x := xt.X(t)

	// Ranges centered on the origin put (0,0) at the center of the
	// 72x72 plotting area: local (36,36).
	diagram := vectorDiagram()
	diagram.VectorField([]Vector{
		MakeVector(0, 0, 1, 0),
		MakeVector(0, 0, 0, 1),
		MakeVector(0, 0, -1, -1),
	})
	rendered := renderSVG(diagram)

	shafts, heads := loadBearingPaths(t, rendered)
	x.Equal(len(shafts), 3, "expected one shaft per fixed vector: "+rendered)
	x.Equal(len(heads), 3, "expected one arrow head per fixed vector: "+rendered)

	tail := struct{ X, Y float64 }{36, 36}

	// With the default 20 px/unit scale and a 10 px head:
	//   (1,0)  -> tip (56,36), head base corners (46,39.5), (46,32.5)
	//   (0,1)  -> tip (36,56), head base corners (39.5,46), (32.5,46)
	//   (-1,-1)-> tip (36-20,36-20)=(16,16), base corners shifted by
	//             +/- 3.5 px perpendicular to (-1,-1)/sqrt(2)
	expectations := []struct {
		tip struct{ X, Y float64 }
	}{
		{struct{ X, Y float64 }{56, 36}},
		{struct{ X, Y float64 }{36, 56}},
		{struct{ X, Y float64 }{16, 16}},
	}
	baseCorners := [][2]struct{ X, Y float64 }{
		{
			{46, 39.5},
			{46, 32.5},
		},
		{
			{39.5, 46},
			{32.5, 46},
		},
		{
			{16 + 10/math.Sqrt2 + 3.5/math.Sqrt2, 16 + 10/math.Sqrt2 - 3.5/math.Sqrt2},
			{16 + 10/math.Sqrt2 - 3.5/math.Sqrt2, 16 + 10/math.Sqrt2 + 3.5/math.Sqrt2},
		},
	}

	for i, expected := range expectations {
		shaft := shafts[i]
		x.True(pointClose(shaft.points[0], tail),
			fmt.Sprintf("vector %d does not start at the projected origin: %s",
				i, pointString(shaft.points[0])))

		head := heads[i]
		x.Equal(len(head.points), 3, fmt.Sprintf("vector %d head should be a triangle", i))

		// The apex is the head vertex farthest from the tail, and must
		// sit at the projected position plus the scaled vector.
		apex := head.points[0]
		for _, p := range head.points[1:] {
			dx, dy := p.X-tail.X, p.Y-tail.Y
			adx, ady := apex.X-tail.X, apex.Y-tail.Y
			if math.Hypot(dx, dy) > math.Hypot(adx, ady) {
				apex = p
			}
		}
		x.True(pointClose(apex, expected.tip),
			fmt.Sprintf("vector %d apex is %s, want %s (rendered: %s)",
				i, pointString(apex), pointString(expected.tip), rendered))

		// The head base corners enclose the shaft end, which pins both
		// the arrow direction and its head orientation.
		for _, corner := range baseCorners[i] {
			found := false
			for _, p := range head.points {
				if pointClose(p, corner) {
					found = true
				}
			}
			x.True(found, fmt.Sprintf("vector %d is missing head corner %s (rendered: %s)",
				i, pointString(corner), rendered))
		}

		// The shaft ends at the head base, i.e. it points at the apex.
		shaftEnd := shaft.points[len(shaft.points)-1]
		shaftDir := struct{ X, Y float64 }{apex.X - shaft.points[0].X, apex.Y - shaft.points[0].Y}
		endDir := struct{ X, Y float64 }{apex.X - shaftEnd.X, apex.Y - shaftEnd.Y}
		dot := shaftDir.X*endDir.X + shaftDir.Y*endDir.Y
		x.True(dot > 0, fmt.Sprintf("vector %d shaft does not point at its head", i))
	}
}

func TestVectorScaleOption(t *testing.T) {
	x := xt.X(t)

	diagram := vectorDiagram()
	diagram.VectorField([]Vector{MakeVector(0, 0, 1, 0)}, UsingVectorScale(10), UsingArrowHead(4, 4))
	shafts, heads := loadBearingPaths(t, renderSVG(diagram))

	x.Equal(len(shafts), 1)
	x.Equal(len(heads), 1)
	x.True(pointClose(shafts[0].points[0], struct{ X, Y float64 }{36, 36}))
	x.True(pointClose(shafts[0].points[1], struct{ X, Y float64 }{42, 36}),
		"scale 10 should put the head base 6 px from the tail")

	// Non-positive and non-finite scales fall back to the default.
	for _, scale := range []float64{0, -5, math.NaN(), math.Inf(1)} {
		diagram = vectorDiagram()
		diagram.VectorField([]Vector{MakeVector(0, 0, 1, 0)}, UsingVectorScale(scale))
		rendered := renderSVG(diagram)
		shafts, _ = loadBearingPaths(t, rendered)
		x.True(len(shafts) == 1 && pointClose(shafts[0].points[1], struct{ X, Y float64 }{46, 36}),
			fmt.Sprintf("invalid scale %v should fall back to the default: %s", scale, rendered))
	}
}

func TestVectorArrowHeadOption(t *testing.T) {
	x := xt.X(t)

	// Zero length and width disable the head, leaving only the shaft.
	diagram := vectorDiagram()
	diagram.VectorField([]Vector{MakeVector(0, 0, 1, 0)}, UsingArrowHead(0, 0))
	shafts, heads := loadBearingPaths(t, renderSVG(diagram))
	x.Equal(len(shafts), 1)
	x.Equal(len(heads), 0, "zero arrow head should not render a head")
	x.True(pointClose(shafts[0].points[1], struct{ X, Y float64 }{56, 36}))

	// A custom head length moves the base corners closer to the tip.
	diagram = vectorDiagram()
	diagram.VectorField([]Vector{MakeVector(0, 0, 1, 0)}, UsingArrowHead(5, 4))
	shafts, heads = loadBearingPaths(t, renderSVG(diagram))
	x.Equal(len(heads), 1)
	x.True(pointClose(shafts[0].points[1], struct{ X, Y float64 }{51, 36}))
	x.True(pointClose(heads[0].points[0], struct{ X, Y float64 }{56, 36}))
}

func TestVectorHeadClampedToShortArrow(t *testing.T) {
	x := xt.X(t)

	// A 4 px arrow with a 10 px head: the head is clamped to the arrow
	// length, so its base sits at the tail and no zero-length shaft is
	// emitted.
	diagram := vectorDiagram()
	diagram.VectorField(
		[]Vector{MakeVector(0, 0, 0.2, 0)},
		UsingVectorScale(20),
		UsingArrowHead(10, 7),
	)
	shafts, heads := loadBearingPaths(t, renderSVG(diagram))
	x.Equal(len(shafts), 0, "zero-length shaft should be dropped")
	x.Equal(len(heads), 1, "clamped head should still be drawn")
	x.True(pointClose(heads[0].points[0], struct{ X, Y float64 }{40, 36}),
		"clamped apex should stay at the arrow tip")
}

func TestVectorZeroAndNonFiniteSkipped(t *testing.T) {
	x := xt.X(t)

	nan := math.NaN()
	inf := math.Inf(1)

	diagram := vectorDiagram()
	diagram.VectorField([]Vector{
		MakeVector(0, 0, 0, 0),                           // zero vector
		MakeVector(nan, 0, 1, 0),                         // bad position
		MakeVector(0, inf, 1, 0),                         // bad position
		MakeVector(0, 0, nan, 1),                         // bad component
		MakeVector(0, 0, 1, inf),                         // bad component
		MakeVector(1, 1, 1, 0),                           // the only drawable vector
		MakeVector(0, 0, math.SmallestNonzeroFloat64, 0), // harmless
	})
	rendered := renderSVG(diagram)

	x.False(strings.Contains(rendered, "NaN"), "NaN leaked into output")
	x.False(strings.Contains(rendered, "Inf"), "Inf leaked into output")

	shafts, _ := loadBearingPaths(t, rendered)
	// The (1,1) vector draws a shaft; the tiny vector is a valid but
	// effectively invisible arrow and may or may not survive clipping.
	x.True(len(shafts) >= 1, "expected the finite vector to be drawn: "+rendered)
	// (1,1) projects to local (36+3.6, 36+3.6) and draws 20 px right.
	x.True(pointClose(shafts[0].points[0], struct{ X, Y float64 }{39.6, 39.6}),
		"unexpected shaft start: "+pointString(shafts[0].points[0]))
	for _, shaft := range shafts[1:] {
		x.True(pointClose(shaft.points[0], struct{ X, Y float64 }{36, 36}),
			"only the tiny origin vector may share this start: "+pointString(shaft.points[0]))
	}

	// An empty field draws nothing at all.
	diagram = vectorDiagram()
	diagram.VectorField(nil)
	x.Equal(len(extractPaths(renderSVG(diagram))), 0)
}

func TestVectorAxisAspectRatioDoesNotRotate(t *testing.T) {
	x := xt.X(t)

	// Same vector at the same screen position, but with wildly
	// different X and Y ranges. The drawn geometry must be identical:
	// the components use one shared pixel scale, not the axis scales.
	square := New(200, 200,
		WithRange(XAxis, 0, 100),
		WithRange(YAxis, 0, 100),
	)
	square.VectorField([]Vector{MakeVector(50, 50, 1, 1)})
	squarePaths := extractPaths(renderSVG(square))

	wide := New(200, 200,
		WithRange(XAxis, 0, 100),
		WithRange(YAxis, 0, 1),
	)
	wide.VectorField([]Vector{MakeVector(50, 0.5, 1, 1)})
	widePaths := extractPaths(renderSVG(wide))

	x.Equal(len(squarePaths), len(widePaths))
	for i := range squarePaths {
		x.Equal(squarePaths[i].closed, widePaths[i].closed)
		x.Equal(len(squarePaths[i].points), len(widePaths[i].points))
		for j := range squarePaths[i].points {
			x.True(pointClose(squarePaths[i].points[j], widePaths[i].points[j]),
				fmt.Sprintf("path %d point %d differs: %s vs %s",
					i, j,
					pointString(squarePaths[i].points[j]),
					pointString(widePaths[i].points[j])))
		}
	}
}

func TestVectorLogAxes(t *testing.T) {
	x := xt.X(t)

	diagram := New(200, 200,
		WithRange(XAxis, 1, 100),
		WithRange(YAxis, 1, 100),
		WithProjection(XAxis, Log),
		WithProjection(YAxis, Log),
	)
	// log10(10)/2 * 72 = 36
	diagram.VectorField([]Vector{MakeVector(10, 10, 1, 0)})
	shafts, heads := loadBearingPaths(t, renderSVG(diagram))
	x.Equal(len(shafts), 1)
	x.Equal(len(heads), 1)
	x.True(pointClose(shafts[0].points[0], struct{ X, Y float64 }{36, 36}))

	// Non-positive positions cannot be projected and are skipped.
	diagram = New(200, 200,
		WithRange(XAxis, 1, 100),
		WithRange(YAxis, 1, 100),
		WithProjection(XAxis, Log),
		WithProjection(YAxis, Log),
	)
	diagram.VectorField([]Vector{MakeVector(0, 0, 1, 0)})
	x.Equal(len(extractPaths(renderSVG(diagram))), 0)

	// A non-positive log range is a configuration error.
	diagram = New(200, 200,
		WithRange(XAxis, 1, 100),
		WithRange(YAxis, -1, 100),
		WithProjection(YAxis, Log),
	)
	diagram.VectorField([]Vector{MakeVector(10, 10, 1, 0)})
	rendered := renderSVG(diagram)
	x.True(strings.Contains(rendered, "axis range &lt;= 0 on log scale") ||
		strings.Contains(rendered, "axis range <= 0 on log scale"),
		"expected log range error: "+rendered)
}

func TestVectorClipsToPlotArea(t *testing.T) {
	x := xt.X(t)

	// An arrow starting at the (9,9) corner pointing further out is
	// cut off at the 72x72 plotting area.
	diagram := vectorDiagram()
	diagram.VectorField([]Vector{MakeVector(9, 9, 1, 1)})
	rendered := renderSVG(diagram)

	for _, path := range extractPaths(rendered) {
		for _, p := range path.points {
			x.True(p.X >= -1e-9 && p.X <= 72+1e-9 && p.Y >= -1e-9 && p.Y <= 72+1e-9,
				"coordinate outside plotting area: "+pointString(p))
		}
	}

	shafts, heads := loadBearingPaths(t, rendered)
	x.Equal(len(shafts), 1, "shaft should be clipped, not dropped")
	x.True(pointClose(shafts[0].points[0], struct{ X, Y float64 }{68.4, 68.4}))
	x.True(pointClose(shafts[0].points[1], struct{ X, Y float64 }{72, 72}))
	x.Equal(len(heads), 0, "a head entirely outside the area should be dropped")

	// An arrow starting inside the area but pointing out of it has its
	// head cut off along with the shaft.
	diagram = vectorDiagram()
	diagram.VectorField([]Vector{MakeVector(9, 5, 1, 0)})
	rendered = renderSVG(diagram)
	for _, path := range extractPaths(rendered) {
		for _, p := range path.points {
			x.True(p.X >= -1e-9 && p.X <= 72+1e-9 && p.Y >= -1e-9 && p.Y <= 72+1e-9,
				"coordinate outside plotting area: "+pointString(p))
		}
	}
	shafts, heads = loadBearingPaths(t, rendered)
	x.Equal(len(heads), 0, "clipped-away head should be dropped")
	// Tail (68.4,54), tip (88.4,54): clipped to the right edge.
	x.True(len(shafts) == 1 && pointClose(shafts[0].points[0], struct{ X, Y float64 }{68.4, 54}),
		"shaft should start inside the area")
	x.True(len(shafts) == 1 && pointClose(shafts[0].points[1], struct{ X, Y float64 }{72, 54}),
		"shaft should end at the right edge")

	// An arrow entirely outside the plotting area is not drawn.
	diagram = vectorDiagram()
	diagram.VectorField([]Vector{MakeVector(-10, -10, -1, -1)})
	x.Equal(len(extractPaths(renderSVG(diagram))), 0,
		"an arrow outside the plot area should not be drawn: "+renderSVG(diagram))

	// An empty field is fine.
	diagram = vectorDiagram()
	diagram.VectorField([]Vector{})
	x.Equal(len(extractPaths(renderSVG(diagram))), 0)
}

func TestVectorOverlaysOtherPlots(t *testing.T) {
	x := xt.X(t)

	series := NewSeries()
	series.Add(MakeValue(-10, -10), MakeValue(10, 10))

	diagram := vectorDiagram()
	diagram.Line(series)
	diagram.VectorField([]Vector{MakeVector(0, 0, 1, 0)})
	diagram.Frame()
	rendered := renderSVG(diagram)

	// Both the line and an arrow shaft are present.
	x.True(strings.Contains(rendered, `d="M0,0 L72,72 "`),
		"line plot missing: "+rendered)
	shafts, heads := loadBearingPaths(t, rendered)
	x.True(len(shafts) >= 1, "vector field missing: "+rendered)
	x.True(len(heads) >= 1, "arrow head missing: "+rendered)

	// The vector field is drawn after the line, so it is on top.
	lineAt := strings.Index(rendered, `d="M0,0 L72,72 "`)
	headAt := strings.Index(rendered, "Z ")
	x.True(lineAt >= 0 && headAt > lineAt, "vector field should be drawn on top")
}

func TestVectorLegendTitle(t *testing.T) {
	x := xt.X(t)

	diagram := vectorDiagram()
	diagram.VectorField([]Vector{MakeVector(0, 0, 1, 0)}, UsingTitle("Wind"))
	diagram.Legend(RightTop)
	rendered := renderSVG(diagram)

	x.True(strings.Contains(rendered, ">Wind<"), "vector title missing from legend: "+rendered)
}

// TestVectorDirectionInvariantUnderAxisFlip documents that the projected
// Y axis is inverted by the renderer transform, and that the vector
// components follow the same convention: a positive V points up on the
// screen regardless of the axis range.
func TestVectorDirectionInvariantUnderAxisFlip(t *testing.T) {
	x := xt.X(t)

	diagram := vectorDiagram()
	diagram.VectorField([]Vector{MakeVector(0, 0, 0, 1)})
	shafts, heads := loadBearingPaths(t, renderSVG(diagram))

	// Local +Y is up in the flipped frame; in the rendered SVG the
	// shaft goes from (36,36) towards (36,56).
	x.Equal(len(shafts), 1)
	x.True(shafts[0].points[1].Y > shafts[0].points[0].Y,
		"positive V should point towards increasing local Y")
	x.True(pointClose(heads[0].points[0], struct{ X, Y float64 }{36, 56}))
}
