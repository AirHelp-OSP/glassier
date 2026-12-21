package ui

import (
	"context"
	"strings"
	"testing"

	"glassier/internal/domain"
)

// Render checks for policies that fail to resolve against AWS at startup: a
// policy flagged with an Error must render a warning and be unpickable, while a
// healthy policy stays fully requestable.

func TestBrokenPolicyDetailRendersWarningAndDisablesRequest(t *testing.T) {
	broken := domain.Policy{
		Name:           "broken-demo",
		Group:          "Admin",
		Accounts:       []domain.Account{{Name: "production"}},
		PermissionSets: []domain.PermissionSet{{Name: "missing-permission-set"}},
		Error:          `permission set "missing-permission-set" not found`,
	}
	var sb strings.Builder
	if err := PolicyDetailPartial(broken).Render(context.Background(), &sb); err != nil {
		t.Fatalf("render: %v", err)
	}
	html := sb.String()

	for _, want := range []string{
		"policy-warn-icon",   // warning icon wrapper
		"policy-warn-banner", // warning banner
		"not found",          // the reason text
		"Unavailable — see warning",
	} {
		if !strings.Contains(html, want) {
			t.Errorf("broken policy detail missing %q\n---\n%s", want, html)
		}
	}
	if strings.Contains(html, "/requests/new?policy=broken-demo") {
		t.Errorf("broken policy detail must NOT link to the request form:\n%s", html)
	}
}

func TestHealthyPolicyDetailStaysRequestable(t *testing.T) {
	good := domain.Policy{
		Name:           "admin",
		Group:          "Admin",
		Accounts:       []domain.Account{{Name: "production", ID: "111111111111"}},
		PermissionSets: []domain.PermissionSet{{Name: "AdminBreakGlass", ARN: "arn:aws:sso:::ps/x"}},
	}
	var sb strings.Builder
	if err := PolicyDetailPartial(good).Render(context.Background(), &sb); err != nil {
		t.Fatalf("render: %v", err)
	}
	html := sb.String()
	if !strings.Contains(html, "/requests/new?policy=admin") {
		t.Errorf("healthy policy detail must link to the request form:\n%s", html)
	}
	if strings.Contains(html, "policy-warn-icon") || strings.Contains(html, "policy-warn-banner") {
		t.Errorf("healthy policy detail must not show a warning:\n%s", html)
	}
}

func TestBrokenPolicyPickIsDisabledInRequestForm(t *testing.T) {
	broken := domain.Policy{
		Name:           "broken-demo",
		Group:          "Admin",
		Accounts:       []domain.Account{{Name: "production"}},
		PermissionSets: []domain.PermissionSet{{Name: "missing-permission-set"}},
		Error:          `permission set "missing-permission-set" not found`,
	}
	data := RequestFormData{Policies: []domain.Policy{broken}}
	var sb strings.Builder
	if err := RequestFormPageWith(LayoutData{Title: "New Request"}, data).Render(context.Background(), &sb); err != nil {
		t.Fatalf("render: %v", err)
	}
	html := sb.String()

	for _, want := range []string{
		"policy-pick-disabled", // greyed label
		"disabled",             // disabled radio
		"policy-warn-icon",     // warning icon wrapper
		"Unavailable:",         // reason surfaced in pp-desc
	} {
		if !strings.Contains(html, want) {
			t.Errorf("broken policy pick missing %q\n---\n%s", want, html)
		}
	}
	// The disabled radio must not carry the hx-get that loads the pickable options.
	if strings.Contains(html, "/partials/policy-options?policy_name=broken-demo") {
		t.Errorf("broken policy radio must not trigger the options partial:\n%s", html)
	}
}
