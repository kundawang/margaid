//go:build swarm
// +build swarm

package main

import (
	"math/rand"
	"os"

	m "github.com/erkkah/margaid"
)

func main() {
	// Several observations per group, sharing the same X value. The Y
	// values are ignored by the swarm: every dot keeps its true X
	// projection and is spread vertically around the baseline instead.
	groupA := m.NewSeries(m.Titled("Group A"))
	groupA.Add(
		m.MakeValue(1, 0),
		m.MakeValue(1, 0),
		m.MakeValue(1, 0),
		m.MakeValue(1, 0),
		m.MakeValue(1, 0),
	)

	groupB := m.NewSeries(m.Titled("Group B"))
	groupB.Add(
		m.MakeValue(2, 0),
		m.MakeValue(2, 0),
		m.MakeValue(2, 0),
	)

	groupC := m.NewSeries(m.Titled("Group C"))
	groupC.Add(
		m.MakeValue(3, 0),
		m.MakeValue(3, 0),
		m.MakeValue(3, 0),
		m.MakeValue(3, 0),
	)

	// A cloud of near-duplicate samples: the swarm separates them
	// vertically while keeping each X projection intact.
	cloud := m.NewSeries(m.Titled("Cloud"))
	rng := rand.New(rand.NewSource(1))
	for i := 0; i < 60; i++ {
		cloud.Add(m.MakeValue(3.5+rng.Float64()*0.4, 0))
	}

	diagram := m.New(800, 600, m.WithInset(70), m.WithPadding(2))

	diagram.Swarm(groupA, m.UsingBaseline(50), m.UsingDotRadius(5))
	diagram.Swarm(groupB, m.UsingBaseline(50), m.UsingDotRadius(5))
	diagram.Swarm(groupC, m.UsingBaseline(50), m.UsingDotRadius(5))
	diagram.Swarm(cloud, m.UsingBaseline(50))

	diagram.Axis(groupA, m.XAxis, diagram.ValueTicker('f', 0, 1), false, "Groups")
	diagram.Axis(groupA, m.YAxis, diagram.ValueTicker('f', 0, 50), false, "")
	diagram.Legend(m.RightTop)
	diagram.Frame()
	diagram.Title("Swarm plot")

	diagram.Render(os.Stdout)
}
