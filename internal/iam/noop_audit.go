package iam

import (
	"context"
	"fmt"
	"time"

	"glassier/internal/domain"
)

type noopAuditProvider struct{}

func NewNoopAuditProvider() AuditProvider {
	return &noopAuditProvider{}
}

func (p *noopAuditProvider) ListDirectAssignments(ctx context.Context, progressFn AuditProgressFunc) (*domain.AuditResult, error) {
	fakeAssignments := []domain.DirectAssignment{
		{
			UserID: "noop-001", UserDisplayName: "Alice Admin",
			UserEmail:         "alice@example.com",
			PermissionSetARN:  "arn:aws:sso:::permissionSet/ssoins-xxx/ps-admin",
			PermissionSetName: "AdministratorAccess", AccountID: "111111111111",
		},
		{
			UserID: "noop-002", UserDisplayName: "Bob Developer",
			UserEmail:         "bob@example.com",
			PermissionSetARN:  "arn:aws:sso:::permissionSet/ssoins-xxx/ps-power",
			PermissionSetName: "PowerUserAccess", AccountID: "111111111111",
		},
		{
			UserID: "noop-003", UserDisplayName: "Charlie Ops",
			UserEmail:         "charlie@example.com",
			PermissionSetARN:  "arn:aws:sso:::permissionSet/ssoins-xxx/ps-readonly",
			PermissionSetName: "ReadOnlyAccess", AccountID: "222222222222",
		},
		{
			UserID: "noop-001", UserDisplayName: "Alice Admin",
			UserEmail:         "alice@example.com",
			PermissionSetARN:  "arn:aws:sso:::permissionSet/ssoins-xxx/ps-power",
			PermissionSetName: "PowerUserAccess", AccountID: "222222222222",
		},
		{
			UserID: "noop-004", UserDisplayName: "Diana Security",
			UserEmail:         "diana@example.com",
			PermissionSetARN:  "arn:aws:sso:::permissionSet/ssoins-xxx/ps-admin",
			PermissionSetName: "AdministratorAccess", AccountID: "333333333333",
		},
	}

	total := 5
	for i := 1; i <= total; i++ {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(500 * time.Millisecond):
		}
		progressFn(domain.AuditProgress{
			Phase:   "scanning",
			Current: i,
			Total:   total,
			Message: fmt.Sprintf("Scanning permission set %d of %d...", i, total),
			Percent: i * 100 / total,
		})
	}

	return &domain.AuditResult{
		Assignments: fakeAssignments,
		TotalUsers:  4,
		ScannedAt:   time.Now().Format(time.RFC3339),
	}, nil
}
