package domain_test

import (
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"glassier/internal/domain"
)

var _ = Describe("PolicyConfig display helpers", func() {
	var cfg *domain.PolicyConfig

	BeforeEach(func() {
		cfg = &domain.PolicyConfig{
			Policies: []domain.Policy{
				{
					Name: "admin",
					Accounts: []domain.Account{
						{ID: "111111111111", Name: "production"},
						{ID: "222222222222", Name: "Test1"},
						{ID: "333333333333", Name: ""},
					},
					PermissionSets: []domain.PermissionSet{
						{Name: "AdminBreakGlass", ARN: "arn:aws:sso:::permissionSet/ssoins-x/ps-admin"},
					},
				},
				{
					Name: "readonly",
					Accounts: []domain.Account{
						{ID: "111111111111", Name: "production"},
					},
					PermissionSets: []domain.PermissionSet{
						{Name: "ReadOnly", ARN: "arn:aws:sso:::permissionSet/ssoins-x/ps-ro"},
					},
				},
			},
		}
	})

	Describe("AccountDisplayName", func() {
		It("returns the friendly name for a known account ID", func() {
			Expect(cfg.AccountDisplayName("111111111111")).To(Equal("production"))
			Expect(cfg.AccountDisplayName("222222222222")).To(Equal("Test1"))
		})

		It("falls back to 'Unknown account (<id>)' when the ID is missing", func() {
			Expect(cfg.AccountDisplayName("999999999999")).To(Equal("Unknown account (999999999999)"))
		})

		It("falls back when the matching entry has an empty name", func() {
			Expect(cfg.AccountDisplayName("333333333333")).To(Equal("Unknown account (333333333333)"))
		})

		It("is safe to call on a nil PolicyConfig", func() {
			var nilCfg *domain.PolicyConfig
			Expect(nilCfg.AccountDisplayName("111111111111")).To(Equal("Unknown account (111111111111)"))
		})
	})

	Describe("PermissionSetDisplayName", func() {
		It("returns the friendly name for a known ARN", func() {
			Expect(cfg.PermissionSetDisplayName("arn:aws:sso:::permissionSet/ssoins-x/ps-admin")).To(Equal("AdminBreakGlass"))
			Expect(cfg.PermissionSetDisplayName("arn:aws:sso:::permissionSet/ssoins-x/ps-ro")).To(Equal("ReadOnly"))
		})

		It("falls back to 'Unknown permission set (<arn>)' when the ARN is missing", func() {
			arn := "arn:aws:sso:::permissionSet/ssoins-x/ps-missing"
			Expect(cfg.PermissionSetDisplayName(arn)).To(Equal("Unknown permission set (" + arn + ")"))
		})

		It("is safe to call on a nil PolicyConfig", func() {
			var nilCfg *domain.PolicyConfig
			arn := "arn:aws:sso:::permissionSet/ssoins-x/ps-admin"
			Expect(nilCfg.PermissionSetDisplayName(arn)).To(Equal("Unknown permission set (" + arn + ")"))
		})
	})

	Describe("AccountNameByID", func() {
		It("builds a map of account IDs to names across all policies", func() {
			m := cfg.AccountNameByID()
			Expect(m).To(HaveKeyWithValue("111111111111", "production"))
			Expect(m).To(HaveKeyWithValue("222222222222", "Test1"))
		})

		It("returns an empty map for a nil PolicyConfig", func() {
			var nilCfg *domain.PolicyConfig
			Expect(nilCfg.AccountNameByID()).To(BeEmpty())
		})
	})

	Describe("PermissionSetNameByARN", func() {
		It("builds a map of ARNs to names across all policies", func() {
			m := cfg.PermissionSetNameByARN()
			Expect(m).To(HaveKeyWithValue("arn:aws:sso:::permissionSet/ssoins-x/ps-admin", "AdminBreakGlass"))
			Expect(m).To(HaveKeyWithValue("arn:aws:sso:::permissionSet/ssoins-x/ps-ro", "ReadOnly"))
		})

		It("returns an empty map for a nil PolicyConfig", func() {
			var nilCfg *domain.PolicyConfig
			Expect(nilCfg.PermissionSetNameByARN()).To(BeEmpty())
		})
	})
})
