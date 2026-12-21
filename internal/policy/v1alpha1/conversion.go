package v1alpha1

import "glassier/internal/domain"

// Convert transforms v1alpha1 PolicyConfig into the internal domain representation.
func Convert(pc *PolicyConfig) *domain.PolicyConfig {
	policies := make([]domain.Policy, len(pc.Policies))
	for i, p := range pc.Policies {
		accounts := make([]domain.Account, len(p.Accounts))
		for j, a := range p.Accounts {
			accounts[j] = domain.Account{ID: a.ID, Name: a.Name}
		}

		permSets := make([]domain.PermissionSet, len(p.PermissionSets))
		for j, ps := range p.PermissionSets {
			permSets[j] = domain.PermissionSet{Name: ps.Name}
		}

		policies[i] = domain.Policy{
			Name:           p.Name,
			Description:    p.Description,
			Group:          p.Group,
			Accounts:       accounts,
			PermissionSets: permSets,
			Approval: domain.ApprovalConfig{
				Self:          p.Approval.Self,
				Groups:        p.Approval.Groups,
				Users:         p.Approval.Users,
				RequiredCount: p.Approval.RequiredCount,
			},
			Duration: domain.DurationConfig{
				Default: p.Duration.Default,
				Max:     p.Duration.Max,
			},
		}
	}
	return &domain.PolicyConfig{Policies: policies}
}
