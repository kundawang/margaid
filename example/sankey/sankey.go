package main

import (
	"os"

	m "github.com/erkkah/margaid"
)

func main() {
	nodes := []m.SankeyNode{
		{Label: "Capture"},
		{Label: "Demuxer"},
		{Label: "Video decoder"},
		{Label: "Audio decoder"},
		{Label: "Video filter"},
		{Label: "Audio filter"},
		{Label: "Muxer"},
		{Label: "Output"},
	}

	edges := []m.SankeyEdge{
		{From: "Capture", To: "Demuxer", Weight: 100},
		{From: "Demuxer", To: "Video decoder", Weight: 70},
		{From: "Demuxer", To: "Audio decoder", Weight: 30},
		{From: "Video decoder", To: "Video filter", Weight: 65},
		{From: "Audio decoder", To: "Audio filter", Weight: 28},
		{From: "Video filter", To: "Muxer", Weight: 65},
		{From: "Audio filter", To: "Muxer", Weight: 28},
		{From: "Muxer", To: "Output", Weight: 93},
	}

	diagram := m.New(900, 500,
		m.WithTitleFont("sans-serif", 20),
		m.WithLabelFont("sans-serif", 13),
		m.WithColorScheme(200),
	)

	diagram.Title("A/V processing pipeline flow")
	err := diagram.Sankey(nodes, edges,
		m.WithSankeyNodeWidth(16),
		m.WithSankeyNodeGap(18),
	)
	if err != nil {
		panic(err)
	}

	diagram.Render(os.Stdout)
}
