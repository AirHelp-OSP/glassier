package ui

import (
	"strings"
	"testing"
)

func TestSparkLinePathFlatZeroSeriesSitsOnBottom(t *testing.T) {
	path := sparkLinePath([]int{0, 0, 0, 0})
	if strings.Count(path, ",34.00") != 10 {
		t.Errorf("expected every point and control point at y=34, got %q", path)
	}
}

func TestSparkLinePathStaysWithinBounds(t *testing.T) {
	pts := sparkPoints([]int{0, 5, 0, 1, 9, 9, 0})
	for _, p := range pts {
		if p.y < sparkPad || p.y > sparkHeight-sparkPad {
			t.Errorf("point %v outside padded viewBox", p)
		}
	}
	if pts[4].y != sparkPad {
		t.Errorf("series max should touch the top padding, got y=%v", pts[4].y)
	}
}

func TestSparkGradientIDsAreUniquePerCard(t *testing.T) {
	a := sparkGradientID("My pending")
	b := sparkGradientID("Team pending")
	if a == b {
		t.Fatalf("gradient ids collide: %q", a)
	}
	if a != "spark-grad-my-pending" {
		t.Errorf("unexpected id %q", a)
	}
}

func TestStatCardsRenderTheirOwnSeries(t *testing.T) {
	var sb strings.Builder
	sparks := UserSparks{
		MyPending:          []int{0, 0, 0},
		MyActiveSessions:   []int{0, 1, 0},
		TeamPending:        []int{3, 2, 1},
		TeamActiveSessions: []int{1, 2, 3},
	}
	if err := UserDashboardStatsPartialWithSpark(UserDashboardStats{}, sparks, 0).Render(t.Context(), &sb); err != nil {
		t.Fatalf("render: %v", err)
	}
	html := sb.String()
	for _, s := range [][]int{sparks.MyPending, sparks.MyActiveSessions, sparks.TeamPending, sparks.TeamActiveSessions} {
		if !strings.Contains(html, sparkLinePath(s)) {
			t.Errorf("missing path for series %v", s)
		}
	}
}
