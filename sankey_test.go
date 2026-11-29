package margaid

import (
	"bytes"
	"encoding/xml"
	"io"
	"math"
	"testing"

	"github.com/erkkah/margaid/xt"
)

func defaultSankeyConfig() sankeyConfig {
	return sankeyConfig{
		nodeWidth: defaultSankeyNodeWidth,
		nodeGap:   defaultSankeyNodeGap,
	}
}

func approx(a, b float64) bool {
	return math.Abs(a-b) < 1e-9
}

// TestSankeyFixedGraph verifies the canonical graph
// A→B=2, A→C=1, B→D=2, C→D=1:
// layer assignment, width proportions and flow conservation.
func TestSankeyFixedGraph(t *testing.T) {
	x := xt.X(t)

	nodes := []SankeyNode{
		{Label: "A"}, {Label: "B"}, {Label: "C"}, {Label: "D"},
	}
	edges := []SankeyEdge{
		{From: "A", To: "B", Weight: 2},
		{From: "A", To: "C", Weight: 1},
		{From: "B", To: "D", Weight: 2},
		{From: "C", To: "D", Weight: 1},
	}

	layout, err := buildSankeyLayout(nodes, edges, 800, 600, 64, defaultSankeyConfig())
	x.Nil(err)

	byLabel := layout.byLabel

	// Layer assignment: A in layer 0, B/C in layer 1, D in layer 2.
	x.Equal(byLabel["A"].layer, 0)
	x.Equal(byLabel["B"].layer, 1)
	x.Equal(byLabel["C"].layer, 1)
	x.Equal(byLabel["D"].layer, 2)
	x.Equal(len(layout.layers), 3)

	// Flows.
	x.Equal(byLabel["A"].flow, 3.0)
	x.Equal(byLabel["B"].flow, 2.0)
	x.Equal(byLabel["C"].flow, 1.0)
	x.Equal(byLabel["D"].flow, 3.0)

	// Width proportions: A and D carry the full flow, B twice the flow of C.
	x.True(approx(byLabel["A"].h, byLabel["D"].h))
	x.True(approx(byLabel["B"].h, 2*byLabel["C"].h))
	x.True(byLabel["A"].h > byLabel["B"].h)

	// Band widths are proportional to weights.
	for _, e := range layout.edges {
		expected := e.weight * layout.scale
		x.True(approx(e.sy1-e.sy0, expected))
		x.True(approx(e.ty1-e.ty0, expected))
	}

	// Flow conservation at each node: bands at each side cover
	// exactly the corresponding flow, stacked without overlap.
	for _, n := range layout.nodes {
		inSpan, outSpan := 0.0, 0.0
		for _, ei := range layout.inEdges[n.index] {
			inSpan += layout.edges[ei].ty1 - layout.edges[ei].ty0
		}
		for _, ei := range layout.outEdges[n.index] {
			outSpan += layout.edges[ei].sy1 - layout.edges[ei].sy0
		}
		x.True(approx(inSpan, n.inFlow*layout.scale))
		x.True(approx(outSpan, n.outFlow*layout.scale))
	}
}

// TestSankeyDisjointBands checks that flow bands attached to the same
// node never overlap.
func TestSankeyDisjointBands(t *testing.T) {
	x := xt.X(t)

	nodes := []SankeyNode{{"A"}, {"B"}, {"C"}, {"D"}, {"E"}}
	edges := []SankeyEdge{
		{"A", "B", 3}, {"A", "C", 1},
		{"B", "D", 2}, {"B", "E", 1}, {"C", "E", 1},
	}

	layout, err := buildSankeyLayout(nodes, edges, 800, 600, 64, defaultSankeyConfig())
	x.Nil(err)

	disjoint := func(intervals [][2]float64) bool {
		for i := 0; i < len(intervals); i++ {
			for j := i + 1; j < len(intervals); j++ {
				lo := math.Max(intervals[i][0], intervals[j][0])
				hi := math.Min(intervals[i][1], intervals[j][1])
				if hi-lo > 1e-9 {
					return false
				}
			}
		}
		return true
	}

	for _, n := range layout.nodes {
		var sourceIntervals, targetIntervals [][2]float64
		for _, ei := range layout.outEdges[n.index] {
			e := layout.edges[ei]
			sourceIntervals = append(sourceIntervals, [2]float64{e.sy0, e.sy1})
		}
		for _, ei := range layout.inEdges[n.index] {
			e := layout.edges[ei]
			targetIntervals = append(targetIntervals, [2]float64{e.ty0, e.ty1})
		}
		x.True(disjoint(sourceIntervals), "outgoing bands overlap at "+n.label)
		x.True(disjoint(targetIntervals), "incoming bands overlap at "+n.label)
	}
}

// TestSankeyZeroFlowAndDisconnected checks zero-weight edges and
// disconnected nodes produce a well-defined, complete layout.
func TestSankeyZeroFlowAndDisconnected(t *testing.T) {
	x := xt.X(t)

	nodes := []SankeyNode{{"A"}, {"B"}, {"C"}}
	edges := []SankeyEdge{
		{"A", "B", 0},
	}

	layout, err := buildSankeyLayout(nodes, edges, 800, 600, 64, defaultSankeyConfig())
	x.Nil(err)

	x.Equal(len(layout.nodes), 3)

	// Zero-weight edge gets a zero-height band interval.
	only := layout.edges[0]
	x.True(approx(only.sy1-only.sy0, 0))
	x.True(approx(only.ty1-only.ty0, 0))

	// Flows are all zero, nodes still get the minimum visible height.
	for _, n := range layout.nodes {
		x.Equal(n.flow, 0.0)
		x.True(n.h >= minSankeyNodeHeight)
	}

	// The disconnected node C ends up in its own layer after B.
	x.Equal(layout.byLabel["A"].layer, 0)
	x.Equal(layout.byLabel["B"].layer, 1)
	x.Equal(layout.byLabel["C"].layer, 0)
}

// TestSankeyImbalancedNode checks a node where in-flow != out-flow:
// the node still spans its maximum flow and bands stay attached.
func TestSankeyImbalancedNode(t *testing.T) {
	x := xt.X(t)

	nodes := []SankeyNode{{"A"}, {"B"}, {"C"}}
	edges := []SankeyEdge{
		{"A", "B", 5},
		{"B", "C", 2},
	}

	layout, err := buildSankeyLayout(nodes, edges, 800, 600, 64, defaultSankeyConfig())
	x.Nil(err)

	b := layout.byLabel["B"]
	x.Equal(b.inFlow, 5.0)
	x.Equal(b.outFlow, 2.0)
	x.Equal(b.flow, 5.0)

	// Incoming band spans the full node, outgoing band only 2/5 of it.
	inEdge := layout.edges[0]
	outEdge := layout.edges[1]
	x.True(approx(inEdge.ty1-inEdge.ty0, b.h))
	x.True(approx(outEdge.sy1-outEdge.sy0, 2.0*layout.scale))
	x.True(approx(outEdge.sy0, b.y))
}

// TestSankeyIllegalInputs covers unknown endpoints, bad weights,
// empty input and cyclic graphs.
func TestSankeyIllegalInputs(t *testing.T) {
	x := xt.X(t)

	base := []SankeyNode{{"A"}, {"B"}}

	_, err := buildSankeyLayout(nil, nil, 800, 600, 64, defaultSankeyConfig())
	x.NotNil(err)

	_, err = buildSankeyLayout(base, []SankeyEdge{{"X", "A", 1}}, 800, 600, 64, defaultSankeyConfig())
	x.NotNil(err)

	_, err = buildSankeyLayout(base, []SankeyEdge{{"A", "X", 1}}, 800, 600, 64, defaultSankeyConfig())
	x.NotNil(err)

	_, err = buildSankeyLayout(base, []SankeyEdge{{"A", "B", -1}}, 800, 600, 64, defaultSankeyConfig())
	x.NotNil(err)

	_, err = buildSankeyLayout(base, []SankeyEdge{{"A", "B", math.NaN()}}, 800, 600, 64, defaultSankeyConfig())
	x.NotNil(err)

	dup := []SankeyNode{{"A"}, {"A"}}
	_, err = buildSankeyLayout(dup, nil, 800, 600, 64, defaultSankeyConfig())
	x.NotNil(err)

	cycle := []SankeyEdge{{"A", "B", 1}, {"B", "A", 1}}
	_, err = buildSankeyLayout(base, cycle, 800, 600, 64, defaultSankeyConfig())
	x.NotNil(err)
}

// TestSankeyDeterministic checks that two layouts of the same input
// are identical, independent of map iteration.
func TestSankeyDeterministic(t *testing.T) {
	x := xt.X(t)

	nodes := []SankeyNode{{"A"}, {"B"}, {"C"}, {"D"}}
	edges := []SankeyEdge{
		{"A", "B", 2}, {"A", "C", 1}, {"B", "D", 2}, {"C", "D", 1},
	}

	first, err := buildSankeyLayout(nodes, edges, 800, 600, 64, defaultSankeyConfig())
	x.Nil(err)
	second, err := buildSankeyLayout(nodes, edges, 800, 600, 64, defaultSankeyConfig())
	x.Nil(err)

	for i := range first.nodes {
		x.True(approx(first.nodes[i].x, second.nodes[i].x))
		x.True(approx(first.nodes[i].y, second.nodes[i].y))
		x.True(approx(first.nodes[i].h, second.nodes[i].h))
	}
	for i := range first.edges {
		a, b := first.edges[i], second.edges[i]
		x.True(approx(a.sy0, b.sy0) && approx(a.ty0, b.ty0))
	}
}

// TestSankeyRender draws the full diagram and checks that it renders
// well-formed XML containing all labels and flow paths, and that
// Sankey returns the layout error for bad input.
func TestSankeyRender(t *testing.T) {
	x := xt.X(t)

	m := New(800, 600)
	nodes := []SankeyNode{{"A"}, {"B"}, {"C"}, {"D"}}
	edges := []SankeyEdge{
		{"A", "B", 2}, {"A", "C", 1}, {"B", "D", 2}, {"C", "D", 1},
	}

	err := m.Sankey(nodes, edges)
	x.Nil(err)

	var out bytes.Buffer
	x.Nil(m.Render(&out))

	decoder := xml.NewDecoder(bytes.NewReader(out.Bytes()))
	for {
		_, err := decoder.Token()
		if err == io.EOF {
			break
		}
		x.Nil(err)
	}

	for _, label := range []string{"A", "B", "C", "D"} {
		x.Assert(bytes.Contains(out.Bytes(), []byte(">"+label+"<")), "missing label "+label)
	}
	x.Assert(bytes.Contains(out.Bytes(), []byte("<path")), "missing flow paths")

	bad := New(800, 600)
	err = bad.Sankey(nodes, []SankeyEdge{{"A", "Z", 1}})
	x.NotNil(err)
}
