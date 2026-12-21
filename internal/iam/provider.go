package iam

import (
	"context"
	"errors"
	"time"
)

// ErrAssignmentNotFound is returned when a permission set assignment
// has already been deleted in AWS. Callers should treat this as a
// successful revocation (the assignment is gone).
var ErrAssignmentNotFound = errors.New("permission set assignment not found")

type GrantParams struct {
	UserEmail        string
	PermissionSetARN string
	AccountID        string
	RequestID        string
	Duration         time.Duration
}

type GrantResult struct {
	PermissionSetARN string
	PrincipalID      string
	AccountID        string
}

type RevokeParams struct {
	PermissionSetARN string
	PrincipalID      string
	AccountID        string
}

type Provider interface {
	GrantAccess(ctx context.Context, params GrantParams) (*GrantResult, error)
	RevokeAccess(ctx context.Context, params RevokeParams) error
	IsGroupMember(ctx context.Context, userEmail, groupName string) (bool, error)
	ListGroupMemberEmails(ctx context.Context, groupName string) ([]string, error)
}
