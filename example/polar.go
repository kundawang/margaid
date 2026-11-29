//go:build polar
// +build polar

// example/polar.go
package main

import (
	"math"
	"os"

	m "github.com/erkkah/margaid"
)

func main() {
	// A direction-finding track: angles in degrees, radii in range units.
	// The sequence crosses the 0/360 degree boundary between the
	// first two samples.
	track := m.NewSeries(m.Titled("track"))
	track.Add(
		m.MakeValue(350, 2),
		m.MakeValue(10, 2),
		m.MakeValue(90, 2),
		m.MakeValue(160, 1.4),
		m.MakeValue(220, 1.0),
	)

	// A second series with a gap: the out-of-range sample breaks
	// the curve instead of being clamped to the edge.
	gapped := m.NewSeries(m.Titled("gapped"))
	gapped.Add(
		m.MakeValue(200, 1.5),
		m.MakeValue(230, 4.5), // outside [0, 2], dropped and breaks the curve
		m.MakeValue(260, 1.0),
		m.MakeValue(math.NaN(), 1), // non-finite, dropped and breaks the curve
		m.MakeValue(300, 0.8),
	)

	diagram := m.New(600, 600, m.WithInset(70), m.WithColorScheme(90))

	const minRadius = 0
	const maxRadius = 2
	diagram.Polar(track, minRadius, maxRadius)
	diagram.Polar(gapped, minRadius, maxRadius)
	diagram.PolarAxis(diagram.ValueTicker('f', 1, 1), true, "Direction finding")
	diagram.Legend(m.RightTop)
	diagram.Title("Polar track")

	diagram.Render(os.Stdout)
}
