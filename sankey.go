package margaid

import (
	"fmt"
	"math"
	"sort"

	"github.com/erkkah/margaid/svg"
)

// SankeyNode is one labeled node of a Sankey flow graph.
type SankeyNode struct {
	Label string
}

// SankeyEdge is one weighted, directed edge of a Sankey flow graph.
// Weight has to be non-negative and finite.
type SankeyEdge struct {
	From   string
	To     string
	Weight float64
}

// SankeyOption is the base type for Sankey drawing options
type SankeyOption func(*sankeyConfig)

type sankeyConfig struct {
	nodeWidth float64
	nodeGap   float64
}

// WithSankeyNodeWidth sets the width of Sankey node bars, in pixels.
func WithSankeyNodeWidth(width float64) SankeyOption {
	return func(c *sankeyConfig) {
		c.nodeWidth = math.Max(0, width)
	}
}

// WithSankeyNodeGap sets the vertical gap between Sankey nodes
// in the same layer, in pixels.
func WithSankeyNodeGap(gap float64) SankeyOption {
	return func(c *sankeyConfig) {
		c.nodeGap = math.Max(0, gap)
	}
}

const (
	defaultSankeyNodeWidth = 18
	defaultSankeyNodeGap   = 12
	// Minimum rendered height, keeping zero-flow nodes visible.
	minSankeyNodeHeight = 2
	// Opacity of the flow bands, so overlapping content stays readable.
	sankeyBandAlpha = 0.55
)

type sankeyNode struct {
	label string
	index int

	inFlow  float64
	outFlow float64
	flow    float64

	layer int
	x     float64
	y     float64
	h     float64
}

type sankeyEdge struct {
	from   *sankeyNode
	to     *sankeyNode
	weight float64

	// Vertical band interval [sy0, sy1] at the source node,
	// [ty0, ty1] at the target node.
	sy0, sy1 float64
	ty0, ty1 float64
}

type sankeyLayout struct {
	nodes   []*sankeyNode
	byLabel map[string]*sankeyNode
	layers  [][]*sankeyNode
	edges   []*sankeyEdge

	inEdges  map[int][]int
	outEdges map[int][]int

	scale     float64
	nodeWidth float64
}

// Sankey draws a directed acyclic flow graph as a Sankey diagram.
//
// Nodes are assigned to topological layers, node heights and edge band
// widths are proportional to the represented flow. Incoming and outgoing
// band widths at each node sum up to the node's in-flow and out-flow.
//
// Returns an error for empty node lists, duplicate labels, unknown edge
// endpoints, negative or non-finite weights and cyclic graphs.
// On error an error message is drawn instead of the diagram.
func (m *Margaid) Sankey(nodes []SankeyNode, edges []SankeyEdge, options ...SankeyOption) error {
	config := sankeyConfig{
		nodeWidth: defaultSankeyNodeWidth,
		nodeGap:   defaultSankeyNodeGap,
	}
	for _, o := range options {
		o(&config)
	}

	layout, err := buildSankeyLayout(nodes, edges, m.width, m.height, m.inset, config)
	if err != nil {
		m.error(err.Error())
		return err
	}

	m.drawSankeyBands(layout)
	m.drawSankeyNodes(layout)
	m.drawSankeyLabels(layout)
	return nil
}

// buildSankeyLayout validates the input and computes a fully deterministic
// layer assignment, node ordering and geometry for the graph.
func buildSankeyLayout(inputNodes []SankeyNode, inputEdges []SankeyEdge,
	width, height, inset float64, config sankeyConfig) (*sankeyLayout, error) {

	if len(inputNodes) == 0 {
		return nil, fmt.Errorf("Sankey diagram needs at least one node")
	}

	layout := &sankeyLayout{
		byLabel:   map[string]*sankeyNode{},
		inEdges:   map[int][]int{},
		outEdges:  map[int][]int{},
		nodeWidth: config.nodeWidth,
	}

	for i, n := range inputNodes {
		if _, exists := layout.byLabel[n.Label]; exists {
			return nil, fmt.Errorf("duplicate Sankey node label %q", n.Label)
		}
		node := &sankeyNode{
			label: n.Label,
			index: i,
		}
		layout.byLabel[n.Label] = node
		layout.nodes = append(layout.nodes, node)
	}

	for _, e := range inputEdges {
		if math.IsNaN(e.Weight) || math.IsInf(e.Weight, 0) {
			return nil, fmt.Errorf("Sankey edge %q->%q has non-finite weight", e.From, e.To)
		}
		if e.Weight < 0 {
			return nil, fmt.Errorf("Sankey edge %q->%q has negative weight", e.From, e.To)
		}
		from, ok := layout.byLabel[e.From]
		if !ok {
			return nil, fmt.Errorf("unknown Sankey edge source %q", e.From)
		}
		to, ok := layout.byLabel[e.To]
		if !ok {
			return nil, fmt.Errorf("unknown Sankey edge target %q", e.To)
		}

		edge := &sankeyEdge{
			from:   from,
			to:     to,
			weight: e.Weight,
		}
		edgeIndex := len(layout.edges)
		layout.edges = append(layout.edges, edge)
		layout.outEdges[from.index] = append(layout.outEdges[from.index], edgeIndex)
		layout.inEdges[to.index] = append(layout.inEdges[to.index], edgeIndex)

		from.outFlow += e.Weight
		to.inFlow += e.Weight
	}

	for _, n := range layout.nodes {
		n.flow = math.Max(n.inFlow, n.outFlow)
	}

	layerCount, err := assignLayers(layout)
	if err != nil {
		return nil, err
	}

	orderNodes(layout, layerCount)
	computeGeometry(layout, width, height, inset, config.nodeGap)
	attachBands(layout)

	return layout, nil
}

// assignLayers runs a deterministic Kahn topological sort and assigns
// each node the length of its longest incoming path as layer number.
// It returns the number of layer gaps (highest assigned layer).
func assignLayers(layout *sankeyLayout) (int, error) {
	nodeCount := len(layout.nodes)

	indegree := make([]int, nodeCount)
	adjacency := make([][]int, nodeCount)
	for _, e := range layout.edges {
		indegree[e.to.index]++
		adjacency[e.from.index] = append(adjacency[e.from.index], e.to.index)
	}

	done := make([]bool, nodeCount)
	layer := make([]int, nodeCount)
	processed := 0
	maxLayer := 0

	for processed < nodeCount {
		pick := -1
		// Always pick the lowest-index ready node, for deterministic order.
		for i := 0; i < nodeCount; i++ {
			if !done[i] && indegree[i] == 0 {
				pick = i
				break
			}
		}
		if pick == -1 {
			return 0, fmt.Errorf("Sankey graph contains a cycle")
		}

		done[pick] = true
		processed++

		for _, next := range adjacency[pick] {
			if candidate := layer[pick] + 1; candidate > layer[next] {
				layer[next] = candidate
			}
			if layer[next] > maxLayer {
				maxLayer = layer[next]
			}
			indegree[next]--
		}
	}

	for i, n := range layout.nodes {
		n.layer = layer[i]
	}
	return maxLayer, nil
}

// orderNodes groups nodes into layers and reduces edge crossings using
// stable barycenter sweeps. Ties keep the current order, so the result
// is fully deterministic.
func orderNodes(layout *sankeyLayout, maxLayer int) {
	layout.layers = make([][]*sankeyNode, maxLayer+1)
	for _, n := range layout.nodes {
		layout.layers[n.layer] = append(layout.layers[n.layer], n)
	}

	orderIndex := func(nodes []*sankeyNode) map[int]int {
		order := map[int]int{}
		for i, n := range nodes {
			order[n.index] = i
		}
		return order
	}

	// Forward sweep: order each layer by the average position of its sources.
	for l := 1; l <= maxLayer; l++ {
		prevOrder := orderIndex(layout.layers[l-1])
		current := layout.layers[l]
		scores := make([]float64, len(current))
		for i, n := range current {
			in := layout.inEdges[n.index]
			if len(in) == 0 {
				scores[i] = float64(i)
				continue
			}
			sum := 0.0
			for _, ei := range in {
				sum += float64(prevOrder[layout.edges[ei].from.index])
			}
			scores[i] = sum / float64(len(in))
		}
		sort.SliceStable(current, func(i, j int) bool {
			return scores[i] < scores[j]
		})
		layout.layers[l] = current
	}

	// Backward sweep: order by the average position of targets.
	for l := maxLayer - 1; l >= 0; l-- {
		nextOrder := orderIndex(layout.layers[l+1])
		current := layout.layers[l]
		scores := make([]float64, len(current))
		for i, n := range current {
			out := layout.outEdges[n.index]
			if len(out) == 0 {
				scores[i] = float64(i)
				continue
			}
			sum := 0.0
			for _, ei := range out {
				sum += float64(nextOrder[layout.edges[ei].to.index])
			}
			scores[i] = sum / float64(len(out))
		}
		sort.SliceStable(current, func(i, j int) bool {
			return scores[i] < scores[j]
		})
		layout.layers[l] = current
	}
}

// computeGeometry converts flow values to pixel sizes and positions.
// A single global scale is used, so flow proportions are comparable
// across all layers.
func computeGeometry(layout *sankeyLayout, width, height, inset, nodeGap float64) {
	plotWidth := width - 2*inset
	plotHeight := height - 2*inset
	maxLayer := len(layout.layers) - 1

	// Horizontal placement: first layer at the left inset,
	// last layer ending at the right inset.
	if maxLayer > 0 {
		columnSpacing := (plotWidth - layout.nodeWidth) / float64(maxLayer)
		for _, n := range layout.nodes {
			n.x = inset + float64(n.layer)*columnSpacing
		}
	} else {
		for _, n := range layout.nodes {
			n.x = inset
		}
	}

	// Global vertical scale: the tightest layer determines it,
	// leaving the requested gaps between nodes in every layer.
	// The scale has to be finalized before any node height is
	// computed, otherwise layers processed first would use a
	// different scale than later layers.
	scale := math.Inf(1)
	for _, layer := range layout.layers {
		flowSum := 0.0
		for _, n := range layer {
			flowSum += n.flow
		}
		available := plotHeight - nodeGap*float64(len(layer)-1)
		if flowSum > 0 && available > 0 {
			scale = math.Min(scale, available/flowSum)
		}
	}
	if math.IsInf(scale, 1) || scale <= 0 {
		scale = 0
	}
	layout.scale = scale

	for _, layer := range layout.layers {
		blockHeight := nodeGap * float64(len(layer)-1)
		for _, n := range layer {
			n.h = math.Max(minSankeyNodeHeight, n.flow*scale)
			blockHeight += n.h
		}

		y := inset + (plotHeight-blockHeight)/2
		for _, n := range layer {
			n.y = y
			y += n.h + nodeGap
		}
	}
}

// attachBands assigns non-overlapping vertical intervals to every edge
// at both its endpoints. Edges are ordered by the position of the node
// on the other side, keeping bands contiguous and disjoint at each node.
func attachBands(layout *sankeyLayout) {
	position := map[int]int{}
	for _, layer := range layout.layers {
		for i, n := range layer {
			position[n.index] = i
		}
	}

	for _, n := range layout.nodes {
		out := append([]int(nil), layout.outEdges[n.index]...)
		sort.SliceStable(out, func(i, j int) bool {
			return position[layout.edges[out[i]].to.index] <
				position[layout.edges[out[j]].to.index]
		})
		cursor := n.y
		for _, ei := range out {
			e := layout.edges[ei]
			h := e.weight * layout.scale
			e.sy0 = cursor
			e.sy1 = cursor + h
			cursor += h
		}

		in := append([]int(nil), layout.inEdges[n.index]...)
		sort.SliceStable(in, func(i, j int) bool {
			return position[layout.edges[in[i]].from.index] <
				position[layout.edges[in[j]].from.index]
		})
		cursor = n.y
		for _, ei := range in {
			e := layout.edges[ei]
			h := e.weight * layout.scale
			e.ty0 = cursor
			e.ty1 = cursor + h
			cursor += h
		}
	}
}

func (m *Margaid) drawSankeyBands(layout *sankeyLayout) {
	m.g.Transform().StrokeWidth("0").Stroke("none")

	for _, e := range layout.edges {
		if e.weight <= 0 {
			continue
		}

		color := m.getPlotColorAlpha(e.from.index, sankeyBandAlpha)
		x0 := e.from.x + layout.nodeWidth
		x1 := e.to.x
		mid0 := x0 + (x1-x0)/2
		mid1 := x1 - (x1-x0)/2

		path := fmt.Sprintf(
			"M%e,%e C%e,%e %e,%e %e,%e L%e,%e C%e,%e %e,%e %e,%e Z",
			x0, e.sy0,
			mid0, e.sy0, mid1, e.ty0, x1, e.ty0,
			x1, e.ty1,
			mid1, e.ty1, mid0, e.sy1, x0, e.sy1,
		)
		m.g.Fill(color).Path(path)
	}
}

func (m *Margaid) drawSankeyNodes(layout *sankeyLayout) {
	m.g.Transform().StrokeWidth("1px").Stroke("black")

	for _, n := range layout.nodes {
		id := m.addPlot(n.label)
		color := m.getNodeColor(id)
		m.g.Fill(color).Rect(n.x, n.y, layout.nodeWidth, n.h)
	}
}

func (m *Margaid) drawSankeyLabels(layout *sankeyLayout) {
	m.g.
		Transform().
		Font(m.labelFamily, fmt.Sprintf("%dpx", m.labelSize)).
		FontStyle(svg.StyleNormal, svg.WeightNormal).
		Fill("black")

	for _, n := range layout.nodes {
		if n.label == "" {
			continue
		}
		centerY := n.y + n.h/2
		if n.layer == 0 {
			m.g.Alignment(svg.HAlignEnd, svg.VAlignCentral).
				Text(n.x-textSpacing, centerY, svg.EncodeText(n.label, svg.HAlignEnd))
		} else {
			m.g.Alignment(svg.HAlignStart, svg.VAlignCentral).
				Text(n.x+layout.nodeWidth+textSpacing, centerY, svg.EncodeText(n.label, svg.HAlignStart))
		}
	}
}

// getPlotColorAlpha returns the plot color with the given alpha value.
func (m *Margaid) getPlotColorAlpha(id int, alpha float64) string {
	color := 211*id + m.colorScheme
	hue := color % 360
	saturation := 47 + (id*41)%53
	return fmt.Sprintf("hsla(%d, %d%%, 65%%, %g)", hue, saturation, alpha)
}

// getNodeColor returns a slightly darker, opaque variant of the plot color.
func (m *Margaid) getNodeColor(id int) string {
	color := 211*id + m.colorScheme
	hue := color % 360
	saturation := 47 + (id*41)%53
	return fmt.Sprintf("hsl(%d, %d%%, 55%%)", hue, saturation)
}
