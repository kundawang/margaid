package margaid

import (
	"fmt"
	"math"
	"strings"

	"github.com/erkkah/margaid/brackets"
	"github.com/erkkah/margaid/svg"
)

// Annotation attaches a text label to the data point at (X, Y).
// Labels may contain newlines; long lines are wrapped to fit
// inside the plotting area.
type Annotation struct {
	X     float64
	Y     float64
	Label string
}

const (
	annotationTextPadding  = 4.0
	annotationLeaderGap    = 8.0
	annotationFrameMargin  = 2.0
	annotationLineSpacing  = 1.2
	annotationCharWidth    = 0.6
	annotationWideWidth    = 1.0
	annotationFallbackStep = 6.0
)

type annotationRect struct {
	x, y, w, h float64
}

type annotationPlacement struct {
	annotationRect
	pointX, pointY   float64
	anchorX, anchorY float64
	lines            []string
	lineHeight       float64
}

// Annotate draws labels with leader lines for the given data points.
// Each label box is placed in the first free spot around its point,
// considering the chart frame, the text size and previously placed
// annotations. If no free spot exists, a deterministic fallback
// chooses the position that overlaps existing labels the least.
func (m *Margaid) Annotate(annotations []Annotation, using ...Using) {
	options := getPlotOptions(using)

	placements, err := m.layoutAnnotations(annotations, options)
	if err != nil {
		m.error(err.Error())
		return
	}
	if len(placements) == 0 {
		return
	}

	// Leader lines first, so that label boxes cover their end points.
	m.g.Transform().Marker("").Stroke("black").StrokeWidth("1px").Fill("none")
	for _, placement := range placements {
		m.g.Polyline([]struct{ X, Y float64 }{
			{placement.pointX, placement.pointY},
			{placement.anchorX, placement.anchorY},
		}...)
	}

	for _, placement := range placements {
		m.g.Transform().
			Stroke("black").
			StrokeWidth("1px").
			Fill("white")
		m.g.Rect(placement.x, placement.y, placement.w, placement.h)

		m.g.
			Font(m.labelFamily, fmt.Sprintf("%dpx", m.labelSize)).
			FontStyle(svg.StyleNormal, svg.WeightNormal).
			Alignment(svg.HAlignStart, svg.VAlignTop).
			Stroke("black").
			StrokeWidth("0").
			Fill("black")

		for i, line := range placement.lines {
			m.g.Text(
				placement.x+annotationTextPadding,
				placement.y+annotationTextPadding+float64(i)*placement.lineHeight,
				brackets.XMLEscape(line),
			)
		}
	}

	m.g.Transform()
}

type annotationRecord struct {
	px, py float64
	lines  []string
	width  float64
	height float64
}

type annotationPoint struct{ x, y float64 }

func (m *Margaid) layoutAnnotations(annotations []Annotation, options plotOptions) ([]annotationPlacement, error) {
	frame := m.annotationFrame()

	// Project everything first, so that every label box can avoid
	// covering any annotated point, not just its own.
	records := make([]annotationRecord, 0, len(annotations))
	points := make([]annotationPoint, 0, len(annotations))

	for _, annotation := range annotations {
		px, py, err := m.projectAnnotation(annotation, options)
		if err != nil {
			return nil, err
		}
		points = append(points, annotationPoint{px, py})

		if annotation.Label == "" {
			continue
		}

		lines, width, height := m.measureAnnotation(annotation.Label)
		records = append(records, annotationRecord{
			px:     px,
			py:     py,
			lines:  lines,
			width:  width,
			height: height,
		})
	}

	placed := []annotationRect{}
	placements := make([]annotationPlacement, 0, len(records))

	for _, record := range records {
		rect, ok := pickAnnotationRect(
			annotationCandidates(record.px, record.py, record.width, record.height),
			frame, points, placed,
		)
		if !ok {
			rect, ok = m.findFallbackAnnotationRect(
				record.px, record.py, record.width, record.height,
				frame, points, placed,
			)
		}

		anchorX, anchorY := annotationAnchor(rect, record.px, record.py)
		placements = append(placements, annotationPlacement{
			annotationRect: rect,
			pointX:         record.px,
			pointY:         record.py,
			anchorX:        anchorX,
			anchorY:        anchorY,
			lines:          record.lines,
			lineHeight:     m.annotationLineHeight(),
		})
		placed = append(placed, rect)
	}

	return placements, nil
}

func (m *Margaid) projectAnnotation(annotation Annotation, options plotOptions) (x, y float64, err error) {
	x, err = m.project(annotation.X, options.xAxis)
	if err != nil {
		return
	}
	y, err = m.project(annotation.Y, options.yAxis)
	if err != nil {
		return
	}
	return m.inset + x, m.height - m.inset - y, nil
}

func (m *Margaid) annotationLineHeight() float64 {
	fontSize := float64(m.labelSize)
	if fontSize <= 0 {
		fontSize = 12
	}
	return fontSize * annotationLineSpacing
}

func (m *Margaid) annotationFrame() annotationRect {
	return annotationRect{
		x: m.inset + annotationFrameMargin,
		y: m.inset + annotationFrameMargin,
		w: m.width - 2*m.inset - 2*annotationFrameMargin,
		h: m.height - 2*m.inset - 2*annotationFrameMargin,
	}
}

// measureAnnotation calculates the box size for a label and wraps
// the label to make sure the box fits inside the plotting area.
func (m *Margaid) measureAnnotation(label string) (lines []string, width, height float64) {
	fontSize := float64(m.labelSize)
	if fontSize <= 0 {
		fontSize = 12
	}
	lineHeight := fontSize * annotationLineSpacing

	frame := m.annotationFrame()
	maxTextWidth := frame.w - 2*annotationTextPadding
	if maxTextWidth < fontSize {
		maxTextWidth = fontSize
	}

	for _, rawLine := range strings.Split(label, "\n") {
		lines = append(lines, wrapAnnotationLine(rawLine, maxTextWidth, fontSize)...)
	}
	if len(lines) == 0 {
		lines = []string{""}
	}

	maxLines := int(math.Floor((frame.h - 2*annotationTextPadding) / lineHeight))
	if maxLines < 1 {
		maxLines = 1
	}
	if len(lines) > maxLines {
		lines = lines[:maxLines]
		lines[maxLines-1] = truncateAnnotationLine(lines[maxLines-1], maxTextWidth, fontSize)
	}

	textWidth := 0.0
	for _, line := range lines {
		if lineWidth := annotationTextWidth(line, fontSize); lineWidth > textWidth {
			textWidth = lineWidth
		}
	}

	width = textWidth + 2*annotationTextPadding
	height = float64(len(lines))*lineHeight + 2*annotationTextPadding
	return
}

func annotationTextWidth(line string, fontSize float64) float64 {
	width := 0.0
	for _, r := range line {
		width += annotationRuneWidth(r) * fontSize
	}
	return width
}

// annotationRuneWidth approximates the rendered width of a rune,
// in em units. The SVG output has no way of measuring text, so we
// use a deterministic approximation.
func annotationRuneWidth(r rune) float64 {
	if r == '\t' {
		return 4 * annotationCharWidth
	}
	if isWideAnnotationRune(r) {
		return annotationWideWidth
	}
	return annotationCharWidth
}

func isWideAnnotationRune(r rune) bool {
	return r >= 0x1100 && (r <= 0x115F ||
		r == 0x2329 || r == 0x232A ||
		(r >= 0x2E80 && r <= 0xA4CF && r != 0x303F) ||
		(r >= 0xAC00 && r <= 0xD7A3) ||
		(r >= 0xF900 && r <= 0xFAFF) ||
		(r >= 0xFE10 && r <= 0xFE19) ||
		(r >= 0xFE30 && r <= 0xFE6F) ||
		(r >= 0xFF00 && r <= 0xFF60) ||
		(r >= 0xFFE0 && r <= 0xFFE6) ||
		(r >= 0x1F300 && r <= 0x1FAFF) ||
		(r >= 0x20000 && r <= 0x3FFFD))
}

func wrapAnnotationLine(line string, maxWidth, fontSize float64) []string {
	if annotationTextWidth(line, fontSize) <= maxWidth {
		return []string{line}
	}

	var result []string
	remaining := []rune(line)

	for len(remaining) > 0 {
		width := 0.0
		cut := 0
		lastSpace := -1

		for i, r := range remaining {
			runeWidth := annotationRuneWidth(r) * fontSize
			if i > 0 && width+runeWidth > maxWidth {
				break
			}
			width += runeWidth
			cut = i + 1
			if r == ' ' {
				lastSpace = i
			}
		}

		if cut == 0 {
			cut = 1
		}
		if lastSpace > 0 {
			cut = lastSpace
		}

		result = append(result, strings.TrimRight(string(remaining[:cut]), " "))
		remaining = remaining[cut:]
		for len(remaining) > 0 && remaining[0] == ' ' {
			remaining = remaining[1:]
		}
	}

	if len(result) == 0 {
		return []string{""}
	}
	return result
}

func truncateAnnotationLine(line string, maxWidth, fontSize float64) string {
	const ellipsis = "…"
	runes := []rune(line)
	for len(runes) > 0 && annotationTextWidth(string(runes)+ellipsis, fontSize) > maxWidth {
		runes = runes[:len(runes)-1]
	}
	return string(runes) + ellipsis
}

// annotationCandidates returns the preferred label positions around
// a point, in decreasing order of preference.
func annotationCandidates(px, py, width, height float64) []annotationRect {
	directions := []struct{ x, y float64 }{
		{1, 0},  // right
		{-1, 0}, // left
		{0, -1}, // above
		{0, 1},  // below
		{1, -1}, // above right
		{-1, -1},
		{1, 1},
		{-1, 1},
	}

	candidates := make([]annotationRect, 0, len(directions))
	gap := annotationLeaderGap
	for _, direction := range directions {
		x := px - width/2 + direction.x*(width/2+gap)
		y := py - height/2 + direction.y*(height/2+gap)
		candidates = append(candidates, annotationRect{x, y, width, height})
	}
	return candidates
}

func pickAnnotationRect(candidates []annotationRect, frame annotationRect, points []annotationPoint, placed []annotationRect) (annotationRect, bool) {
	for _, candidate := range candidates {
		if annotationRectIsFree(candidate, frame, points, placed) {
			return candidate, true
		}
	}
	return annotationRect{}, false
}

func annotationRectIsFree(rect, frame annotationRect, points []annotationPoint, placed []annotationRect) bool {
	if rect.x < frame.x || rect.y < frame.y ||
		rect.x+rect.w > frame.x+frame.w ||
		rect.y+rect.h > frame.y+frame.h {
		return false
	}
	for _, point := range points {
		if annotationRectContainsPoint(rect, point.x, point.y) {
			return false
		}
	}
	for _, other := range placed {
		if annotationRectsOverlap(rect, other) {
			return false
		}
	}
	return true
}

func annotationRectContainsPoint(rect annotationRect, x, y float64) bool {
	return x >= rect.x && x <= rect.x+rect.w && y >= rect.y && y <= rect.y+rect.h
}

func annotationRectContainsAnyPoint(rect annotationRect, points []annotationPoint) bool {
	for _, point := range points {
		if annotationRectContainsPoint(rect, point.x, point.y) {
			return true
		}
	}
	return false
}

func annotationRectsOverlap(a, b annotationRect) bool {
	return a.x < b.x+b.w && b.x < a.x+a.w && a.y < b.y+b.h && b.y < a.y+a.h
}

func annotationOverlapArea(a, b annotationRect) float64 {
	overlapX := math.Min(a.x+a.w, b.x+b.w) - math.Max(a.x, b.x)
	overlapY := math.Min(a.y+a.h, b.y+b.h) - math.Max(a.y, b.y)
	if overlapX <= 0 || overlapY <= 0 {
		return 0
	}
	return overlapX * overlapY
}

// findFallbackAnnotationRect is only used when none of the preferred
// positions around the point is free. It first tries positions on
// expanding rings around the point, and then scans the plotting area
// for the position with the least overlap.
func (m *Margaid) findFallbackAnnotationRect(px, py, width, height float64, frame annotationRect, points []annotationPoint, placed []annotationRect) (annotationRect, bool) {
	fontSize := float64(m.labelSize)
	if fontSize <= 0 {
		fontSize = 12
	}
	ringStep := math.Max(14, fontSize*1.4)

	for ring := 1; ring <= 8; ring++ {
		radius := annotationLeaderGap + float64(ring)*ringStep
		for step := 0; step < 16; step++ {
			angle := 2 * math.Pi * float64(step) / 16
			centerX := px + radius*math.Cos(angle)
			centerY := py + radius*math.Sin(angle)
			rect := annotationRect{centerX - width/2, centerY - height/2, width, height}
			if annotationRectIsFree(rect, frame, points, placed) {
				return rect, true
			}
		}
	}

	// Deterministic least-overlap search. This always produces a
	// position inside the frame as long as the box fits there.
	if boxFitsFrame(width, height, frame) {
		var best annotationRect
		bestOverlap := math.Inf(1)
		bestDistance := math.Inf(1)
		found := false

		maxX := frame.x + frame.w - width
		maxY := frame.y + frame.h - height

		for y := frame.y; y <= maxY+1e-9; y += annotationFallbackStep {
			for x := frame.x; x <= maxX+1e-9; x += annotationFallbackStep {
				rect := annotationRect{x, y, width, height}
				if annotationRectContainsAnyPoint(rect, points) {
					continue
				}

				overlap := 0.0
				for _, other := range placed {
					overlap += annotationOverlapArea(rect, other)
				}

				centerX := rect.x + rect.w/2
				centerY := rect.y + rect.h/2
				distance := (centerX-px)*(centerX-px) + (centerY-py)*(centerY-py)

				if !found ||
					overlap < bestOverlap-1e-9 ||
					(math.Abs(overlap-bestOverlap) <= 1e-9 && distance < bestDistance) {
					best = rect
					bestOverlap = overlap
					bestDistance = distance
					found = true
				}
			}
		}

		if found {
			return best, true
		}
	}

	// Last resort: keep the box inside the frame, centered on the
	// point when possible.
	return annotationClampedRect(px, py, width, height, frame), true
}

func boxFitsFrame(width, height float64, frame annotationRect) bool {
	return width <= frame.w && height <= frame.h
}

func annotationClampedRect(px, py, width, height float64, frame annotationRect) annotationRect {
	x := px - width/2
	y := py - height/2

	if width <= frame.w {
		x = math.Min(math.Max(x, frame.x), frame.x+frame.w-width)
	} else {
		x = frame.x
	}
	if height <= frame.h {
		y = math.Min(math.Max(y, frame.y), frame.y+frame.h-height)
	} else {
		y = frame.y
	}
	return annotationRect{x, y, width, height}
}

// annotationAnchor returns the point on the box border that is closest
// to the annotated data point.
func annotationAnchor(rect annotationRect, px, py float64) (x, y float64) {
	insideX := px > rect.x && px < rect.x+rect.w
	insideY := py > rect.y && py < rect.y+rect.h

	if insideX && insideY {
		left := px - rect.x
		right := rect.x + rect.w - px
		top := py - rect.y
		bottom := rect.y + rect.h - py

		switch {
		case left <= right && left <= top && left <= bottom:
			return rect.x, py
		case right <= top && right <= bottom:
			return rect.x + rect.w, py
		case top <= bottom:
			return px, rect.y
		default:
			return px, rect.y + rect.h
		}
	}

	x = math.Min(math.Max(px, rect.x), rect.x+rect.w)
	y = math.Min(math.Max(py, rect.y), rect.y+rect.h)
	return
}
