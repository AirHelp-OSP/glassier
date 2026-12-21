package ui

import (
	"context"
	"strings"
	"testing"

	"glassier/internal/domain"
)

func TestSettingsPageRendersEveryEventWithTheUsersChoice(t *testing.T) {
	var sb strings.Builder
	data := SettingsData{Preferences: domain.NotificationPreferences{domain.NotifyTeamSessionEnded: true}}
	if err := SettingsPage(LayoutData{UserEmail: "alice@example.com", Path: "/settings"}, data).Render(context.Background(), &sb); err != nil {
		t.Fatalf("render: %v", err)
	}
	html := sb.String()

	for _, event := range append(append([]domain.NotificationEvent{}, domain.PersonalNotificationEvents...), domain.TeamNotificationEvents...) {
		if title, _ := notificationLabel(event); title == string(event) {
			t.Errorf("event %s has no label", event)
		}
		if !strings.Contains(html, `value="`+string(event)+`"`) {
			t.Errorf("event %s has no toggle", event)
		}
	}
	if got := strings.Count(html, " checked"); got != 1 {
		t.Errorf("expected only the opted-in event to be checked, got %d", got)
	}
	if !strings.Contains(html, `href="/settings"`) {
		t.Error("sidebar has no link to settings")
	}
}
