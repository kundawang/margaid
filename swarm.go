package margaid

import (
	"math"
	"sort"

	"github.com/erkkah/margaid/svg"
)

const (
	// defaultSwarmRadius is the default dot radius, in pixels.
	defaultSwarmRadius = 3.0
	// minSwarmRadius keeps the number of vertical levels bounded
	// when callers ask for extremely small dots.
	minSwarmRadius = 0.25
	// maxSwarmLevels bounds the search for a free vertical spot.
	maxSwarmLevels = 1024
	// swarmEpsilon shields level checks from floating point noise.
	swarmEpsilon = 1e-6
)

// swarmDot is one laid out dot, in the local coordinates of the
// plotting area (before the inset translation and Y flip).
type swarmDot struct {
	x float64
	y float64
}

// Swarm draws a series as a swarm (beeswarm) of dots.
//
// Each sample keeps its true projection on the selected X axis, so the
// horizontal position of a dot always matches the value it represents.
// Dots are only moved along the direction perpendicular to the baseline
// selected with UsingBaseline (vertical for the usual horizontal
// baseline), stacking above and below it to keep dots of the same
// series from covering each other.
//
// The Y part of each Value is not projected: a swarm sample is one
// observation of its X value, placed relative to the baseline, which
// defaults to Y = 0. Samples with a non-finite X, or with an X that
// cannot be projected (such as a value <= 0 on a logarithmic axis), are
// skipped. An axis range <= 0 on a logarithmic axis is a configuration
// error and is reported like in the other plots.
//
// The layout is deterministic: samples are placed in series order, each
// at the first free level, alternating upwards and downwards around the
// baseline. A level is free when the dot is fully inside the plotting
// area and does not overlap any dot already placed at that level; since
// neighbouring levels are exactly one dot diameter apart, dots on
// different levels never overlap. The swarm is kept inside the plotting
// area, so a baseline close to an edge shifts the stack inward rather
// than drawing outside the frame. When the area cannot hold another
// level, the position overlapping the fewest existing dots is used as a
// deterministic fallback.
//
// Dots get the series color, contribute a legend entry through their
// title and respect the inset and padding of the diagram. All axis
// selections, including the secondary axes, work like in the other plot
// types.
func (m *Margaid) Swarm(series *Series, using ...Using) {
	options := getPlotOptions(using)

	radius := options.swarmRadius
	if !isFinite(radius) || radius <= 0 {
		radius = defaultSwarmRadius
	}
	if radius < minSwarmRadius {
		radius = minSwarmRadius
	}

	for _, axis := range []Axis{options.xAxis, options.yAxis} {
		if m.projections[axis] == Log {
			axisRange := m.ranges[axis]
			if axisRange.min <= 0 || axisRange.max <= 0 {
				m.error("Cannot have axis range <= 0 on log scale")
				return
			}
		}
	}

	baseline := 0.0
	if options.hasBaseline {
		baseline = options.baseline
	}

	baseY, err := m.project(baseline, options.yAxis)
	if err != nil {
		m.error(err.Error())
		return
	}
	if !isFinite(baseY) {
		// A zero width axis range cannot be projected. Nothing sensible
		// can be drawn, so leave the canvas untouched.
		return
	}

	dots := m.layoutSwarm(series, options.xAxis, baseY, radius)
	if len(dots) == 0 {
		return
	}

	id := m.addPlot(series.title)
	color := m.getPlotColor(id)

	m.g.
		Stroke("none").
		Fill(color).
		Transform(
			svg.Translation(m.inset, m.height-m.inset),
			svg.Scaling(1, -1),
		)

	for _, dot := range dots {
		m.g.Circle(dot.x, dot.y, radius)
	}

	m.g.Transform()
}

// layoutSwarm projects the series and assigns each sample a vertical
// level around the baseline. Dots are always appended in series order.
func (m *Margaid) layoutSwarm(series *Series, xAxis Axis, baseY, radius float64) []swarmDot {
	layout := newSwarmLayout(m.height-2*m.inset, baseY, radius)

	dots := make([]swarmDot, 0, series.Size())

	values := series.Values()
	for values.Next() {
		value := values.Get()
		if !isFinite(value.X) {
			continue
		}

		x, err := m.project(value.X, xAxis)
		if err != nil || !isFinite(x) {
			continue
		}

		dots = append(dots, layout.place(x))
	}

	return dots
}

// swarmLayout assigns vertical levels around a baseline. Only the
// horizontal positions of dots on the same level need to be compared,
// since neighbouring levels are one dot diameter apart.
type swarmLayout struct {
	anchor  float64
	step    float64
	radius  float64
	minDist float64
	height  float64
	fits    bool
	levels  []int
	// occupied maps a level to its sorted dot X positions.
	occupied map[int][]float64
}

func newSwarmLayout(plotHeight, baseY, radius float64) *swarmLayout {
	step := 2 * radius

	anchor := baseY
	if anchor < radius {
		anchor = radius
	}
	if anchor > plotHeight-radius {
		anchor = plotHeight - radius
	}

	fits := plotHeight >= 2*radius
	if !fits {
		// Not even one dot fits: center the anchor and accept that the
		// dot overflows the area, since there is nowhere better to put it.
		anchor = plotHeight / 2
	}

	return &swarmLayout{
		anchor:   anchor,
		step:     step,
		radius:   radius,
		minDist:  2*radius - swarmEpsilon,
		height:   plotHeight,
		fits:     fits,
		levels:   swarmLevels(plotHeight, step),
		occupied: map[int][]float64{},
	}
}

// place finds the first free vertical level for a dot at x and records
// it. Levels are tried as 0, +1, -1, +2, -2, ... so the stacking order
// is stable. If no level is free, the level overlapping the fewest
// existing dots (and overflowing the least) is chosen instead.
func (l *swarmLayout) place(x float64) swarmDot {
	var best swarmDot
	bestOverlaps := -1
	bestOverflow := math.Inf(1)
	bestLevel := 0

	for _, level := range l.levels {
		y := l.anchor + float64(level)*l.step
		overflow := l.overflow(y)
		overlaps := l.overlaps(level, x)

		if overlaps == 0 && overflow == 0 {
			l.occupy(level, x)
			return swarmDot{x: x, y: y}
		}

		// Strict comparisons keep the first candidate on a tie, which
		// is the smallest level, upwards before downwards.
		if bestOverlaps < 0 || overlaps < bestOverlaps ||
			(overlaps == bestOverlaps && overflow < bestOverflow) {
			best = swarmDot{x: x, y: y}
			bestOverlaps = overlaps
			bestOverflow = overflow
			bestLevel = level
		}
	}

	// No free level: use the best one, pulled inside the area. With
	// less room than dots some overlap is unavoidable, but nothing is
	// ever drawn outside the frame (unless not even one dot fits).
	if l.fits {
		if best.y-l.radius < 0 {
			best.y = l.radius
		}
		if best.y+l.radius > l.height {
			best.y = l.height - l.radius
		}
	}

	l.occupy(bestLevel, x)
	return best
}

// overflow returns how far a dot center extends outside the area.
func (l *swarmLayout) overflow(y float64) float64 {
	overflow := 0.0
	if y-l.radius < 0 {
		overflow += l.radius - y
	}
	if y+l.radius > l.height {
		overflow += y + l.radius - l.height
	}
	return overflow
}

// overlaps counts the dots already placed at the level that are closer
// than one diameter to x. Positions are kept sorted, so both bounds are
// found with a binary search.
func (l *swarmLayout) overlaps(level int, x float64) int {
	positions := l.occupied[level]
	lo := sort.Search(len(positions), func(i int) bool {
		return positions[i] > x-l.minDist
	})
	hi := sort.Search(len(positions), func(i int) bool {
		return positions[i] >= x+l.minDist
	})
	return hi - lo
}

func (l *swarmLayout) occupy(level int, x float64) {
	positions := l.occupied[level]
	index := sort.SearchFloat64s(positions, x)
	positions = append(positions, 0)
	copy(positions[index+1:], positions[index:])
	positions[index] = x
	l.occupied[level] = positions
}

// swarmLevels returns the vertical levels to try, nearest to the
// baseline first, alternating upwards and downwards. The level count is
// bounded both by the plotting area and by maxSwarmLevels.
func swarmLevels(plotHeight, step float64) []int {
	maxLevel := int(math.Ceil(plotHeight/step)) + 1
	if maxLevel > maxSwarmLevels {
		maxLevel = maxSwarmLevels
	}
	if maxLevel < 0 {
		maxLevel = 0
	}

	levels := make([]int, 0, 2*maxLevel+1)
	levels = append(levels, 0)
	for level := 1; level <= maxLevel; level++ {
		levels = append(levels, level, -level)
	}
	return levels
}

// isFinite reports whether v is neither NaN nor +/-Inf.
func isFinite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}
