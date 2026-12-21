package v1alpha1

import "time"

// PolicyConfig is the top-level v1alpha1 policy configuration.
type PolicyConfig struct {
	Version  string   `yaml:"version"`
	Policies []Policy `yaml:"policies" jsonschema:"description=List of break glass policies"`
}

type Policy struct {
	Name           string          `yaml:"name" jsonschema:"description=Unique identifier for the policy"`
	Description    string          `yaml:"description" jsonschema:"description=Human-readable description of the policy"`
	Group          string          `yaml:"group" jsonschema:"description=Group this policy belongs to"`
	Accounts       []Account       `yaml:"accounts" jsonschema:"description=AWS accounts this policy applies to,minItems=1"`
	PermissionSets []PermissionSet `yaml:"permission_sets" jsonschema:"description=IAM Identity Center permission sets to grant,minItems=1"`
	Approval       ApprovalConfig  `yaml:"approval" jsonschema:"description=Approval configuration for the policy"`
	Duration       DurationConfig  `yaml:"duration" jsonschema:"description=Duration limits for elevated access"`
}

type Account struct {
	ID   string `yaml:"id,omitempty" jsonschema:"description=AWS account ID"`
	Name string `yaml:"name,omitempty" jsonschema:"description=AWS account name from Organizations"`
}

type PermissionSet struct {
	Name string `yaml:"name" jsonschema:"description=Name of the IAM Identity Center permission set"`
}

type ApprovalConfig struct {
	Self          bool     `yaml:"self" jsonschema:"description=Whether users can approve their own requests"`
	Groups        []string `yaml:"groups" jsonschema:"description=Groups whose members can approve requests"`
	Users         []string `yaml:"users" jsonschema:"description=Individual users (by email) who can approve requests"`
	RequiredCount int      `yaml:"required_count" jsonschema:"description=Number of approvals required,minimum=0"`
}

type DurationConfig struct {
	Default time.Duration `yaml:"default" jsonschema:"description=Default access duration (e.g. 1h or 30m)"`
	Max     time.Duration `yaml:"max" jsonschema:"description=Maximum access duration (e.g. 4h or 2h30m)"`
}
