package iam

import (
	"context"
	"errors"
)

// ErrAccountNotFound and ErrPermissionSetNotFound are returned when the
// referenced AWS resource does not exist. Distinguished from generic API
// errors so callers can soft-fail (e.g. drop the affected policy) instead of
// crashing on configuration drift.
var (
	ErrAccountNotFound       = errors.New("AWS account not found")
	ErrPermissionSetNotFound = errors.New("permission set not found")
)

// Resolver resolves human-friendly identifiers (account names, permission set
// names) to the concrete AWS identifiers (account IDs, permission set ARNs)
// required by the SSO Admin API.  It is called once at startup to enrich the
// loaded policy configuration.
type Resolver interface {
	ResolveAccountName(ctx context.Context, name string) (accountID string, err error)
	ResolvePermissionSetName(ctx context.Context, name string) (arn string, err error)
}
