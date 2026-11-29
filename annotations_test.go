package margaid

import (
	"math"
	"regexp"
	"strings"
	"testing"

	"github.com/erkkah/margaid/brackets"
	"github.com/erkkah/margaid/xt"
)

func annotationFixture() *Margaid {
	return New(800, 600,
		WithRange(XAxis, 0, 100),
		WithRange(YAxis, 0, 100),
		WithInset(64),
	)
}

func layoutAnnotations(t *testing.T, annotations []Annotation) (*Margaid, []annotationPlacement) {
	x := xt.X(t)
	m := annotationFixture()
	placements, err := m.layoutAnnotations(annotations, getPlotOptions(nil))
	x.Nil(err)
	return m, placements
}

func TestAnnotateAdjacentPointsDoNotOverlap(t *testing.T) {
	x := xt.X(t)

	m, placements := layoutAnnotations(t, []Annotation{
		{X: 50, Y: 50, Label: "first"},
		{X: 52, Y: 51, Label: "second"},
	})
	x.Equal(len(placements), 2)

	frame := m.annotationFrame()
	first := placements[0]
	second := placements[1]

	x.False(annotationRectsOverlap(first.annotationRect, second.annotationRect),
		"adjacent annotation boxes must not overlap")
	for _, p := range placements {
		x.True(annotationRectInside(p.annotationRect, frame), "box must stay inside the frame")
	}
}

func TestAnnotateLeaderPointsAtOrigin(t *testing.T) {
	x := xt.X(t)

	annotations := []Annotation{
		{X: 50, Y: 50, Label: "first"},
		{X: 52, Y: 51, Label: "second"},
	}
	m, placements := layoutAnnotations(t, annotations)

	for i, annotation := range annotations {
		placement := placements[i]
		px, py, err := m.projectAnnotation(annotation, getPlotOptions(nil))
		x.Nil(err)
		x.Equal(placement.pointX, px)
		x.Equal(placement.pointY, py)
		x.True(annotationPointOnRect(placement.annotationRect, placement.anchorX, placement.anchorY),
			"leader must end on the label box border")
	}
}

func TestAnnotateRightEdgePointStaysInsideFrame(t *testing.T) {
	x := xt.X(t)

	m, placements := layoutAnnotations(t, []Annotation{
		{X: 100, Y: 50, Label: "on the right edge"},
	})
	frame := m.annotationFrame()
	placement := placements[0]

	// The point projects onto the right chart boundary.
	px, _, err := m.projectAnnotation(Annotation{X: 100, Y: 50}, getPlotOptions(nil))
	x.Nil(err)
	x.Equal(placement.pointX, px)

	x.True(annotationRectInside(placement.annotationRect, frame),
		"right edge annotation must stay inside the frame")
	x.True(placement.annotationRect.x+placement.annotationRect.w <= frame.x+frame.w,
		"box must not cross the right boundary")
	x.True(annotationPointOnRect(placement.annotationRect, placement.anchorX, placement.anchorY),
		"leader must end on the label box border")
}

func TestAnnotateLongTextWrapsInsideFrame(t *testing.T) {
	x := xt.X(t)

	long := strings.Repeat("long annotation text ", 12)
	m, placements := layoutAnnotations(t, []Annotation{{X: 50, Y: 50, Label: long}})
	frame := m.annotationFrame()
	placement := placements[0]

	x.True(len(placement.lines) > 1, "long text should wrap into several lines")
	x.True(annotationRectInside(placement.annotationRect, frame),
		"wrapped annotation must stay inside the frame")
	for _, line := range placement.lines {
		x.True(!strings.HasPrefix(line, " "), "wrapped lines must not keep leading spaces")
	}
}

func TestAnnotateRepeatedLabelsBothPlaced(t *testing.T) {
	x := xt.X(t)

	_, placements := layoutAnnotations(t, []Annotation{
		{X: 30, Y: 30, Label: "same"},
		{X: 70, Y: 70, Label: "same"},
	})
	x.Equal(len(placements), 2)
	x.False(annotationRectsOverlap(placements[0].annotationRect, placements[1].annotationRect),
		"repeated labels must still get separate boxes")
}

func TestAnnotateNoFreePositionFallsBack(t *testing.T) {
	x := xt.X(t)

	m, placements := layoutAnnotations(t, manyAnnotations(40))
	x.Equal(len(placements), 40)

	frame := m.annotationFrame()
	for _, placement := range placements {
		x.True(annotationRectInside(placement.annotationRect, frame),
			"fallback annotation must stay inside the frame")
		x.True(annotationPointOnRect(placement.annotationRect, placement.anchorX, placement.anchorY),
			"fallback leader must end on the label box border")
	}
}

func TestAnnotateIsDeterministic(t *testing.T) {
	_, first := layoutAnnotations(t, manyAnnotations(20))
	_, second := layoutAnnotations(t, manyAnnotations(20))

	for i := range first {
		if first[i].annotationRect != second[i].annotationRect {
			t.Fatalf("placement %d differs between runs: %+v != %+v",
				i, first[i].annotationRect, second[i].annotationRect)
		}
	}
}

func TestAnnotateEscapesTextAndKeepsPlotRendering(t *testing.T) {
	x := xt.X(t)

	render := func(annotate bool) string {
		m := New(800, 600,
			WithRange(XAxis, 0, 100),
			WithRange(YAxis, 0, 100),
		)
		series := NewSeries()
		series.Add(MakeValue(10, 10), MakeValue(90, 90))
		m.Line(series)
		if annotate {
			m.Annotate([]Annotation{{X: 10, Y: 10, Label: `<hint & "quotes">`}})
		}
		return m.g.Render()
	}

	baseline := render(false)
	rendered := render(true)

	x.True(strings.Contains(rendered, brackets.XMLEscape(`<hint & "quotes">`)),
		"annotation text must be XML escaped")
	x.True(strings.Contains(rendered, "<path"), "leader line must be rendered")
	x.Equal(seriesPathData(baseline), seriesPathData(rendered),
		"the original plot path must be unchanged")
}

func TestAnnotateRenderedOutputIsStable(t *testing.T) {
	x := xt.X(t)

	render := func() string {
		m := New(800, 600,
			WithRange(XAxis, 0, 100),
			WithRange(YAxis, 0, 100),
		)
		series := NewSeries()
		series.Add(MakeValue(10, 30), MakeValue(20, 32), MakeValue(90, 80))
		m.Line(series)
		m.Annotate([]Annotation{
			{X: 10, Y: 30, Label: "start"},
			{X: 20, Y: 32, Label: "neighbor"},
			{X: 90, Y: 80, Label: "right edge"},
		})
		return m.g.Render()
	}

	first := render()
	for i := 0; i < 10; i++ {
		x.Equal(first, render(), "rendered SVG must be byte-identical between runs")
	}
}

func TestAnnotateEmptyLabelIgnored(t *testing.T) {
	x := xt.X(t)

	_, placements := layoutAnnotations(t, []Annotation{{X: 50, Y: 50, Label: ""}})
	x.Equal(len(placements), 0)
}

func TestAnnotateOversizedTextStaysInsideFrame(t *testing.T) {
	x := xt.X(t)

	// A single very long word cannot wrap, so the box would be wider
	// than the frame unless the text is truncated. Either way the box
	// must stay inside the frame.
	m, placements := layoutAnnotations(t, []Annotation{
		{X: 50, Y: 50, Label: strings.Repeat("x", 5000)},
	})
	frame := m.annotationFrame()
	x.Equal(len(placements), 1)
	x.True(annotationRectInside(placements[0].annotationRect, frame),
		"oversized annotation must still stay inside the frame")
}

func manyAnnotations(count int) []Annotation {
	annotations := make([]Annotation, 0, count)
	for i := 0; i < count; i++ {
		angle := 2 * math.Pi * float64(i) / float64(count)
		annotations = append(annotations, Annotation{
			X:     50 + 5*math.Cos(angle),
			Y:     50 + 5*math.Sin(angle),
			Label: "label",
		})
	}
	return annotations
}

func annotationRectInside(rect, frame annotationRect) bool {
	const epsilon = 1e-6
	return rect.x >= frame.x-epsilon &&
		rect.y >= frame.y-epsilon &&
		rect.x+rect.w <= frame.x+frame.w+epsilon &&
		rect.y+rect.h <= frame.y+frame.h+epsilon
}

func annotationPointOnRect(rect annotationRect, x, y float64) bool {
	const epsilon = 1e-6
	onVertical := (math.Abs(x-rect.x) <= epsilon || math.Abs(x-(rect.x+rect.w)) <= epsilon) &&
		y >= rect.y-epsilon && y <= rect.y+rect.h+epsilon
	onHorizontal := (math.Abs(y-rect.y) <= epsilon || math.Abs(y-(rect.y+rect.h)) <= epsilon) &&
		x >= rect.x-epsilon && x <= rect.x+rect.w+epsilon
	return onVertical || onHorizontal
}

// Attributes are stored in a map, so their order in the output is not
// stable. Match the path data regardless of attribute order.
var pathDataPattern = regexp.MustCompile(`<path[^>]*\bd="([^"]*)"`)

// seriesPathData returns the first path in the rendered SVG, which is
// the path drawn by Line.
func seriesPathData(rendered string) string {
	match := pathDataPattern.FindStringSubmatch(rendered)
	if match == nil {
		return ""
	}
	return match[1]
}
