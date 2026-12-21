package iam

import (
	"context"

	"glassier/internal/domain"
)

// AuditProgressFunc is a callback invoked during audit scanning to report progress.
type AuditProgressFunc func(progress domain.AuditProgress)

// AuditProvider defines operations for auditing SSO account assignments.
type AuditProvider interface {
	// ListDirectAssignments scans all permission sets across all accounts
	// and returns assignments where PrincipalType is USER (direct, not via group).
	// The progressFn callback is invoked periodically with progress updates.
	ListDirectAssignments(ctx context.Context, progressFn AuditProgressFunc) (*domain.AuditResult, error)
}
