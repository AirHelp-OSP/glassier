package service_test

import (
	"context"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"glassier/internal/domain"
	"glassier/internal/service"
	"go.uber.org/zap"
)

type fakeGroupMembershipCache struct {
	memberships map[string]bool // key: "email:group"
}

func (f *fakeGroupMembershipCache) IsGroupMember(_ context.Context, email, group string) (bool, error) {
	return f.memberships[email+":"+group], nil
}

var _ = Describe("PolicyService", func() {
	var (
		ctx      context.Context
		cache    *fakeGroupMembershipCache
		policies *domain.PolicyConfig
		svc      *service.PolicyService
	)

	BeforeEach(func() {
		ctx = context.Background()
		cache = &fakeGroupMembershipCache{
			memberships: map[string]bool{
				"alice@example.com:Admin":    true,
				"alice@example.com:Platform": true,
				"bob@example.com:Admin":      true,
			},
		}
		policies = &domain.PolicyConfig{
			Policies: []domain.Policy{
				{Name: "admin-access", Group: "Admin"},
				{Name: "platform-access", Group: "Platform"},
				{Name: "security-access", Group: "Security"},
			},
		}
		svc = service.NewPolicyService(cache, policies, zap.NewNop(), "")
	})

	Describe("GetAuthorizedPolicies", func() {
		It("returns only policies the user is a member of", func() {
			result := svc.GetAuthorizedPolicies(ctx, "alice@example.com")
			Expect(result).To(HaveLen(2))
			Expect(result[0].Name).To(Equal("admin-access"))
			Expect(result[1].Name).To(Equal("platform-access"))
		})

		It("returns subset for user with fewer memberships", func() {
			result := svc.GetAuthorizedPolicies(ctx, "bob@example.com")
			Expect(result).To(HaveLen(1))
			Expect(result[0].Name).To(Equal("admin-access"))
		})

		It("returns empty slice for user with no memberships", func() {
			result := svc.GetAuthorizedPolicies(ctx, "nobody@example.com")
			Expect(result).To(BeEmpty())
		})

		It("includes policies flagged with an Error so the UI can surface them", func() {
			policies.Policies[0].Error = `permission set "data-overpower" not found`
			result := svc.GetAuthorizedPolicies(ctx, "alice@example.com")
			Expect(result).To(HaveLen(2))
			Expect(result[0].Name).To(Equal("admin-access"))
			Expect(result[0].Error).To(Equal(`permission set "data-overpower" not found`))
			Expect(result[1].Name).To(Equal("platform-access"))
		})
	})

	Describe("GetVisiblePolicies", func() {
		Context("when admin group is empty", func() {
			BeforeEach(func() {
				svc = service.NewPolicyService(cache, policies, zap.NewNop(), "")
			})

			It("returns only authorized policies", func() {
				result := svc.GetVisiblePolicies(ctx, "alice@example.com")
				Expect(result).To(HaveLen(2))
				Expect(result[0].Name).To(Equal("admin-access"))
				Expect(result[1].Name).To(Equal("platform-access"))
			})
		})

		Context("when admin group is set", func() {
			BeforeEach(func() {
				cache.memberships["admin@example.com:SuperAdmins"] = true
				svc = service.NewPolicyService(cache, policies, zap.NewNop(), "SuperAdmins")
			})

			It("returns all policies for admin group member", func() {
				result := svc.GetVisiblePolicies(ctx, "admin@example.com")
				Expect(result).To(HaveLen(3))
			})

			It("returns only authorized policies for non-admin", func() {
				result := svc.GetVisiblePolicies(ctx, "bob@example.com")
				Expect(result).To(HaveLen(1))
			})
		})
	})

	Describe("IsAdmin", func() {
		It("returns false when admin group is empty", func() {
			svc = service.NewPolicyService(cache, policies, zap.NewNop(), "")
			Expect(svc.IsAdmin(ctx, "alice@example.com")).To(BeFalse())
		})

		It("returns true for a member of the admin group", func() {
			cache.memberships["admin@example.com:SuperAdmins"] = true
			svc = service.NewPolicyService(cache, policies, zap.NewNop(), "SuperAdmins")
			Expect(svc.IsAdmin(ctx, "admin@example.com")).To(BeTrue())
		})

		It("returns false for a non-member of the admin group", func() {
			svc = service.NewPolicyService(cache, policies, zap.NewNop(), "SuperAdmins")
			Expect(svc.IsAdmin(ctx, "alice@example.com")).To(BeFalse())
		})
	})

	Describe("GetUserGroups", func() {
		It("returns the unique policy groups the user belongs to", func() {
			svc = service.NewPolicyService(cache, policies, zap.NewNop(), "")
			result := svc.GetUserGroups(ctx, "alice@example.com")
			Expect(result).To(ConsistOf("Admin", "Platform"))
		})

		It("deduplicates groups across policies that share the same group", func() {
			policies.Policies = append(policies.Policies, domain.Policy{Name: "admin-access-2", Group: "Admin"})
			svc = service.NewPolicyService(cache, policies, zap.NewNop(), "")
			result := svc.GetUserGroups(ctx, "alice@example.com")
			Expect(result).To(HaveLen(2))
		})

		It("returns empty when the user belongs to no policy groups", func() {
			svc = service.NewPolicyService(cache, policies, zap.NewNop(), "")
			Expect(svc.GetUserGroups(ctx, "nobody@example.com")).To(BeEmpty())
		})
	})
})
