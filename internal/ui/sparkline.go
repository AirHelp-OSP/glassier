package ui

import (
	"fmt"
	"strings"
)

const (
	sparkWidth  = 100.0
	sparkHeight = 36.0
	sparkPad    = 2.0
)

type sparkPoint struct{ x, y float64 }

// sparkPoints scales values onto the sparkline viewBox with zero pinned to the
// bottom edge, so an all-zero series is a flat line instead of a stretched shape.
func sparkPoints(values []int) []sparkPoint {
	maxV := 0
	for _, v := range values {
		maxV = max(maxV, v)
	}
	stepX := sparkWidth / float64(len(values)-1)
	pts := make([]sparkPoint, len(values))
	for i, v := range values {
		y := sparkHeight - sparkPad
		if maxV > 0 {
			y -= float64(v) / float64(maxV) * (sparkHeight - 2*sparkPad)
		}
		pts[i] = sparkPoint{x: float64(i) * stepX, y: y}
	}
	return pts
}

// sparkLinePath returns a smooth SVG path through values using monotone cubic
// interpolation (Fritsch–Carlson), which never overshoots between points, so
// the curve cannot dip below zero or above the series max.
func sparkLinePath(values []int) string {
	if len(values) < 2 {
		return ""
	}
	pts := sparkPoints(values)
	n := len(pts)

	slopes := make([]float64, n-1)
	for i := range slopes {
		slopes[i] = (pts[i+1].y - pts[i].y) / (pts[i+1].x - pts[i].x)
	}
	tangents := make([]float64, n)
	tangents[0], tangents[n-1] = slopes[0], slopes[n-2]
	for i := 1; i < n-1; i++ {
		if slopes[i-1]*slopes[i] <= 0 {
			continue
		}
		tangents[i] = 2 / (1/slopes[i-1] + 1/slopes[i])
	}

	var b strings.Builder
	fmt.Fprintf(&b, "M%.2f,%.2f", pts[0].x, pts[0].y)
	for i := 0; i < n-1; i++ {
		dx := (pts[i+1].x - pts[i].x) / 3
		fmt.Fprintf(&b, " C%.2f,%.2f %.2f,%.2f %.2f,%.2f",
			pts[i].x+dx, pts[i].y+tangents[i]*dx,
			pts[i+1].x-dx, pts[i+1].y-tangents[i+1]*dx,
			pts[i+1].x, pts[i+1].y)
	}
	return b.String()
}

// sparkAreaPath closes the line path along the bottom edge for the gradient fill.
func sparkAreaPath(values []int) string {
	line := sparkLinePath(values)
	if line == "" {
		return ""
	}
	return fmt.Sprintf("%s L%.2f,%.2f L0,%.2f Z", line, sparkWidth, sparkHeight, sparkHeight)
}

// sparkGradientID derives a per-card gradient id; SVG ids are document-global,
// so cards sharing one id would all paint with the first card's gradient.
func sparkGradientID(label string) string {
	var b strings.Builder
	b.WriteString("spark-grad-")
	for _, r := range strings.ToLower(label) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		} else {
			b.WriteRune('-')
		}
	}
	return b.String()
}
