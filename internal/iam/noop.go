package iam

import (
	"context"
	"fmt"
	"strings"
)

// missingPrefix lets policy YAML files exercise the unresolved-policy path
// in local development (where the noop resolver normally passes any name
// through). Any account or permission set name starting with this prefix
// behaves as if it did not exist in AWS.
const missingPrefix = "missing-"

type NoopProvider struct{}

func NewNoopProvider() Provider {
	return &NoopProvider{}
}

func (p *NoopProvider) GrantAccess(_ context.Context, params GrantParams) (*GrantResult, error) {
	return &GrantResult{
		PermissionSetARN: params.PermissionSetARN,
		PrincipalID:      fmt.Sprintf("noop-principal-%s", params.RequestID),
		AccountID:        params.AccountID,
	}, nil
}

func (p *NoopProvider) RevokeAccess(_ context.Context, _ RevokeParams) error {
	return nil
}

func (p *NoopProvider) IsGroupMember(_ context.Context, _, _ string) (bool, error) {
	return true, nil
}

func (p *NoopProvider) ListGroupMemberEmails(_ context.Context, _ string) ([]string, error) {
	return nil, nil
}

// NoopResolver is a Resolver that passes names through as IDs and generates
// synthetic ARNs from permission set names.  Used in development when AWS
// credentials are not available.
type NoopResolver struct{}

func NewNoopResolver() Resolver {
	return &NoopResolver{}
}

func (r *NoopResolver) ResolveAccountName(_ context.Context, name string) (string, error) {
	if strings.HasPrefix(name, missingPrefix) {
		return "", fmt.Errorf("%w: %q", ErrAccountNotFound, name)
	}
	return name, nil
}

func (r *NoopResolver) ResolvePermissionSetName(_ context.Context, name string) (string, error) {
	if strings.HasPrefix(name, missingPrefix) {
		return "", fmt.Errorf("%w: %q", ErrPermissionSetNotFound, name)
	}
	return fmt.Sprintf("arn:aws:sso:::permissionSet/ssoins-noop/ps-%s", name), nil
}
