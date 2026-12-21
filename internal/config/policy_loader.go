package config

import (
	"context"
	"errors"
	"fmt"

	"glassier/internal/domain"
	"glassier/internal/iam"
	"glassier/internal/policy"
	"go.uber.org/zap"
)

func LoadPolicies(dir string) (*domain.PolicyConfig, error) {
	pc, err := policy.LoadPolicies(dir)
	if err != nil {
		return nil, err
	}

	if err := validatePolicies(pc); err != nil {
		return nil, err
	}

	return pc, nil
}

// ResolvePolicies resolves account names and permission set names to their
// concrete AWS identifiers (account IDs and permission set ARNs).
//
// Policies that reference an account or permission set missing in AWS
// (iam.ErrAccountNotFound / iam.ErrPermissionSetNotFound) have their Error
// field set with a human-readable reason and are kept in pc. The UI surfaces
// them flagged; request submission paths reject them. This lets the app
// start even when a single policy is out of sync with the live AWS state.
//
// Any other resolver error (throttling, missing IAM permissions, network
// failures) is fatal: it returns immediately so a transient AWS outage
// cannot silently mask the entire policy catalogue as unresolvable.
func ResolvePolicies(ctx context.Context, pc *domain.PolicyConfig, resolver iam.Resolver, logger *zap.Logger) error {
	if pc == nil {
		return fmt.Errorf("policy config is nil")
	}
	if logger == nil {
		logger = zap.NewNop()
	}
	for i := range pc.Policies {
		p := &pc.Policies[i]
		p.Error = ""

		reason, err := resolveOne(ctx, p, resolver)
		if err != nil {
			return err
		}
		if reason != "" {
			logger.Warn("policy could not be resolved against AWS",
				zap.String("policy", p.Name),
				zap.String("reason", reason),
			)
			p.Error = reason
		}
	}
	return nil
}

// resolveOne resolves all account and permission set references in p in place.
// Returns ("", nil) on success, (reason, nil) when a referenced resource is
// missing in AWS (flag the policy), or ("", err) on any other resolver error
// (treat as fatal).
func resolveOne(ctx context.Context, p *domain.Policy, resolver iam.Resolver) (string, error) {
	for j := range p.Accounts {
		a := &p.Accounts[j]
		if a.ID != "" || a.Name == "" {
			continue
		}
		id, err := resolver.ResolveAccountName(ctx, a.Name)
		if err != nil {
			if errors.Is(err, iam.ErrAccountNotFound) {
				return fmt.Sprintf("account %q not found", a.Name), nil
			}
			return "", fmt.Errorf("policy %q: account name %q: %w", p.Name, a.Name, err)
		}
		a.ID = id
	}

	for j := range p.PermissionSets {
		ps := &p.PermissionSets[j]
		arn, err := resolver.ResolvePermissionSetName(ctx, ps.Name)
		if err != nil {
			if errors.Is(err, iam.ErrPermissionSetNotFound) {
				return fmt.Sprintf("permission set %q not found", ps.Name), nil
			}
			return "", fmt.Errorf("policy %q: permission set %q: %w", p.Name, ps.Name, err)
		}
		ps.ARN = arn
	}

	return "", nil
}

func validatePolicies(pc *domain.PolicyConfig) error {
	for _, p := range pc.Policies {
		if p.Group == "" {
			return fmt.Errorf("policy %q: group is required", p.Name)
		}
		if len(p.Accounts) == 0 {
			return fmt.Errorf("policy %q: at least one account is required", p.Name)
		}
		for _, a := range p.Accounts {
			if a.ID == "" && a.Name == "" {
				return fmt.Errorf("policy %q: account must have either id or name", p.Name)
			}
		}
		if len(p.PermissionSets) == 0 {
			return fmt.Errorf("policy %q: at least one permission_set is required", p.Name)
		}
		for _, ps := range p.PermissionSets {
			if ps.Name == "" {
				return fmt.Errorf("policy %q: permission set name is required", p.Name)
			}
		}
		if p.Duration.Default > p.Duration.Max {
			return fmt.Errorf("policy %q: default duration (%s) exceeds max duration (%s)", p.Name, p.Duration.Default, p.Duration.Max)
		}
	}
	return nil
}
