package ui

import (
	"context"
	"strings"
	"testing"
)

func TestPagerLeadsBackFromPastTheLastPage(t *testing.T) {
	var sb strings.Builder
	data := RequestsListData{Page: 5, Pages: 2, StatusFilter: "active"}
	if err := RequestsListPageWith(LayoutData{}, data).Render(context.Background(), &sb); err != nil {
		t.Fatalf("render: %v", err)
	}
	html := sb.String()
	if !strings.Contains(html, `href="?page=2&amp;status=active"`) {
		t.Errorf("expected Previous to link to the last page, got:\n%s", html)
	}
	if strings.Contains(html, ">Next<") {
		t.Error("expected no Next link past the last page")
	}
}
