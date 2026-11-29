package svg

import (
	"strings"
	"testing"
)

// drawSample draws a fixed set of primitives into an SVG.
func drawSample(b *SVG) {
	b.Fill("red").StrokeWidth("2px").Transform(Translation(1, 2))
	b.Circle(10, 10, 2)
	b.Circle(20, 20, 2)
}

// TestAttributeOrderIsStable checks that attributes render in sorted
// order, so equal images produce byte-identical SVG.
func TestAttributeOrderIsStable(t *testing.T) {
	b := New(100, 100)
	b.Rect(1, 2, 3, 4)
	rendered := b.Render()
	if !strings.Contains(rendered, `<svg height="100" preserveAspectRatio="xMidYMid meet" viewbox="0 0 100 100" width="100" xmlns="http://www.w3.org/2000/svg">`) {
		t.Fatalf("attributes are not sorted: %s", rendered)
	}
	if !strings.Contains(rendered, `<rect height="4" vector-effect="non-scaling-stroke" width="3" x="1" y="2"/>`) {
		t.Fatalf("rect attributes are not sorted: %s", rendered)
	}
}

// TestEqualDrawingsAreIdentical checks that two separately constructed
// canvases with equal drawing calls produce byte-identical SVG.
func TestEqualDrawingsAreIdentical(t *testing.T) {
	first := New(100, 100)
	drawSample(first)
	second := New(100, 100)
	drawSample(second)

	if first.Render() != second.Render() {
		t.Fatal("equal drawings should produce identical SVG")
	}
}

// TestRenderResetsStyle checks that the style set during one render
// round does not leak into the next.
func TestRenderResetsStyle(t *testing.T) {
	b := New(100, 100)
	drawSample(b)
	b.Render()

	b.Circle(30, 30, 2)
	next := b.Render()
	if strings.Contains(next, `fill="red"`) || strings.Contains(next, "translate") {
		t.Fatalf("style leaked between renders: %s", next)
	}
}
