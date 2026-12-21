package domain

import (
	"fmt"
	"time"
)

type DurationConfig struct {
	Default time.Duration
	Max     time.Duration
}

type ApprovalConfig struct {
	Self          bool
	Groups        []string
	Users         []string
	RequiredCount int
}

type Account struct {
	ID   string
	Name string
}

type PermissionSet struct {
	Name string
	ARN  string
}

type Policy struct {
	Name           string
	Description    string
	Group          string
	Accounts       []Account
	PermissionSets []PermissionSet
	Approval       ApprovalConfig
	Duration       DurationConfig
	// Error is set when the policy failed to resolve against AWS at startup
	// (e.g. a referenced permission set or account does not exist). Such
	// policies are kept in PolicyConfig so the UI can display them flagged,
	// but request submission paths must reject them.
	Error string
}

type PolicyConfig struct {
	Policies []Policy
}

// BrokenPolicies returns the subset of policies that failed to resolve at
// startup. Use it for metrics and admin views; do not feed the result into
// request submission paths.
func (c *PolicyConfig) BrokenPolicies() []Policy {
	if c == nil {
		return nil
	}
	var out []Policy
	for _, p := range c.Policies {
		if p.Error != "" {
			out = append(out, p)
		}
	}
	return out
}

func (c *PolicyConfig) AccountDisplayName(id string) string {
	if c != nil {
		for _, p := range c.Policies {
			for _, a := range p.Accounts {
				if a.ID == id && a.Name != "" {
					return a.Name
				}
			}
		}
	}
	return fmt.Sprintf("Unknown account (%s)", id)
}

func (c *PolicyConfig) PermissionSetDisplayName(arn string) string {
	if c != nil {
		for _, p := range c.Policies {
			for _, ps := range p.PermissionSets {
				if ps.ARN == arn && ps.Name != "" {
					return ps.Name
				}
			}
		}
	}
	return fmt.Sprintf("Unknown permission set (%s)", arn)
}

func (c *PolicyConfig) AccountNameByID() map[string]string {
	m := make(map[string]string)
	if c == nil {
		return m
	}
	for _, p := range c.Policies {
		for _, a := range p.Accounts {
			if a.Name != "" {
				m[a.ID] = a.Name
			}
		}
	}
	return m
}

func (c *PolicyConfig) PermissionSetNameByARN() map[string]string {
	m := make(map[string]string)
	if c == nil {
		return m
	}
	for _, p := range c.Policies {
		for _, ps := range p.PermissionSets {
			if ps.Name != "" {
				m[ps.ARN] = ps.Name
			}
		}
	}
	return m
}

// DurationPresets returns common durations up to maxDuration, always ending
// with maxDuration itself.
func DurationPresets(maxDuration time.Duration) []time.Duration {
	var result []time.Duration
	for _, d := range []time.Duration{
		15 * time.Minute,
		30 * time.Minute,
		1 * time.Hour,
		2 * time.Hour,
		4 * time.Hour,
		8 * time.Hour,
		12 * time.Hour,
		24 * time.Hour,
	} {
		if d < maxDuration {
			result = append(result, d)
		}
	}
	return append(result, maxDuration)
}
