package service

import (
	"context"

	"glassier/internal/domain"
	"glassier/internal/iam"
	"go.uber.org/zap"
)

type PolicyService struct {
	cache      iam.GroupMembershipCache
	policies   *domain.PolicyConfig
	logger     *zap.Logger
	adminGroup string
}

func NewPolicyService(
	cache iam.GroupMembershipCache,
	policies *domain.PolicyConfig,
	logger *zap.Logger,
	adminGroup string,
) *PolicyService {
	return &PolicyService{
		cache:      cache,
		policies:   policies,
		logger:     logger,
		adminGroup: adminGroup,
	}
}

// GetAuthorizedPolicies returns the policies a user is authorized to see based
// on their group membership. Policies flagged with an Error (a permission set
// or account that does not resolve against AWS) are kept in the result so the
// UI can surface them with a warning and render them unpickable; request
// submission is still rejected for them by RequestService.findPolicy.
func (s *PolicyService) GetAuthorizedPolicies(ctx context.Context, userEmail string) []domain.Policy {
	var authorized []domain.Policy
	for _, p := range s.policies.Policies {
		isMember, err := s.cache.IsGroupMember(ctx, userEmail, p.Group)
		if err != nil {
			s.logger.Warn("failed to check group membership",
				zap.String("user", userEmail),
				zap.String("group", p.Group),
				zap.Error(err),
			)
			continue
		}
		if isMember {
			authorized = append(authorized, p)
		}
	}
	return authorized
}

func (s *PolicyService) GetVisiblePolicies(ctx context.Context, userEmail string) []domain.Policy {
	if s.IsAdmin(ctx, userEmail) {
		policiesCopy := make([]domain.Policy, len(s.policies.Policies))
		copy(policiesCopy, s.policies.Policies)
		return policiesCopy
	}
	return s.GetAuthorizedPolicies(ctx, userEmail)
}

// IsAdmin reports whether the user is a member of the configured admin group.
// Returns false when no admin group is configured.
func (s *PolicyService) IsAdmin(ctx context.Context, userEmail string) bool {
	if s.adminGroup == "" {
		return false
	}
	isAdmin, err := s.cache.IsGroupMember(ctx, userEmail, s.adminGroup)
	if err != nil {
		s.logger.Warn("failed to check admin group membership",
			zap.String("user", userEmail),
			zap.String("group", s.adminGroup),
			zap.Error(err),
		)
		return false
	}
	return isAdmin
}

// GetUserGroups returns the deduplicated list of policy groups the user belongs to.
// This is the user's set of "teams" derived from policy.Group values.
func (s *PolicyService) GetUserGroups(ctx context.Context, userEmail string) []string {
	seen := make(map[string]bool)
	var groups []string
	for _, p := range s.policies.Policies {
		if p.Group == "" || seen[p.Group] {
			continue
		}
		isMember, err := s.cache.IsGroupMember(ctx, userEmail, p.Group)
		if err != nil {
			s.logger.Warn("failed to check group membership",
				zap.String("user", userEmail),
				zap.String("group", p.Group),
				zap.Error(err),
			)
			continue
		}
		seen[p.Group] = true
		if isMember {
			groups = append(groups, p.Group)
		}
	}
	return groups
}
