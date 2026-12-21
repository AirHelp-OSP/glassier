package config_test

import (
	"context"
	"errors"
	"fmt"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"glassier/internal/config"
	"glassier/internal/domain"
	"glassier/internal/iam"
	"go.uber.org/zap"
)

// stubResolver is a programmable iam.Resolver for testing ResolvePolicies.
// Names absent from the maps trigger the corresponding NotFound sentinel.
// A name mapped to an error in errs[*] triggers that error path.
type stubResolver struct {
	accounts       map[string]string // name -> id
	permissionSets map[string]string // name -> arn
	accountErr     map[string]error  // name -> generic API error
	psErr          map[string]error  // name -> generic API error
}

func (r *stubResolver) ResolveAccountName(_ context.Context, name string) (string, error) {
	if err, ok := r.accountErr[name]; ok {
		return "", err
	}
	id, ok := r.accounts[name]
	if !ok {
		return "", fmt.Errorf("%w: %q", iam.ErrAccountNotFound, name)
	}
	return id, nil
}

func (r *stubResolver) ResolvePermissionSetName(_ context.Context, name string) (string, error) {
	if err, ok := r.psErr[name]; ok {
		return "", err
	}
	arn, ok := r.permissionSets[name]
	if !ok {
		return "", fmt.Errorf("%w: %q", iam.ErrPermissionSetNotFound, name)
	}
	return arn, nil
}

var _ = Describe("ResolvePolicies", func() {
	var (
		ctx    context.Context
		logger *zap.Logger
	)

	BeforeEach(func() {
		ctx = context.Background()
		logger = zap.NewNop()
	})

	policyWithPS := func(name, psName string) domain.Policy {
		return domain.Policy{
			Name:           name,
			Group:          "g",
			Accounts:       []domain.Account{{ID: "111111111111"}},
			PermissionSets: []domain.PermissionSet{{Name: psName}},
		}
	}

	It("resolves names to ids and arns when everything exists", func() {
		pc := &domain.PolicyConfig{
			Policies: []domain.Policy{
				{
					Name:           "p1",
					Group:          "g",
					Accounts:       []domain.Account{{Name: "prod"}},
					PermissionSets: []domain.PermissionSet{{Name: "admin"}},
				},
			},
		}
		resolver := &stubResolver{
			accounts:       map[string]string{"prod": "999999999999"},
			permissionSets: map[string]string{"admin": "arn:aws:sso:::ps/admin"},
		}

		err := config.ResolvePolicies(ctx, pc, resolver, logger)
		Expect(err).NotTo(HaveOccurred())
		Expect(pc.BrokenPolicies()).To(BeEmpty())
		Expect(pc.Policies).To(HaveLen(1))
		Expect(pc.Policies[0].Error).To(BeEmpty())
		Expect(pc.Policies[0].Accounts[0].ID).To(Equal("999999999999"))
		Expect(pc.Policies[0].PermissionSets[0].ARN).To(Equal("arn:aws:sso:::ps/admin"))
	})

	It("flags a policy whose permission set does not exist and keeps the others working", func() {
		pc := &domain.PolicyConfig{
			Policies: []domain.Policy{
				policyWithPS("good", "exists"),
				policyWithPS("orphan", "missing"),
				policyWithPS("also-good", "exists"),
			},
		}
		resolver := &stubResolver{
			permissionSets: map[string]string{"exists": "arn:aws:sso:::ps/exists"},
		}

		err := config.ResolvePolicies(ctx, pc, resolver, logger)
		Expect(err).NotTo(HaveOccurred())

		Expect(pc.Policies).To(HaveLen(3))
		Expect(pc.Policies[0].Error).To(BeEmpty())
		Expect(pc.Policies[1].Error).To(ContainSubstring(`permission set "missing"`))
		Expect(pc.Policies[2].Error).To(BeEmpty())

		broken := pc.BrokenPolicies()
		Expect(broken).To(HaveLen(1))
		Expect(broken[0].Name).To(Equal("orphan"))
	})

	It("flags a policy whose account name does not exist", func() {
		pc := &domain.PolicyConfig{
			Policies: []domain.Policy{
				{
					Name:           "missing-account",
					Group:          "g",
					Accounts:       []domain.Account{{Name: "ghost"}},
					PermissionSets: []domain.PermissionSet{{Name: "exists"}},
				},
			},
		}
		resolver := &stubResolver{
			permissionSets: map[string]string{"exists": "arn:aws:sso:::ps/exists"},
		}

		err := config.ResolvePolicies(ctx, pc, resolver, logger)
		Expect(err).NotTo(HaveOccurred())
		Expect(pc.Policies).To(HaveLen(1))
		Expect(pc.Policies[0].Error).To(ContainSubstring(`account "ghost"`))
	})

	It("treats a non-not-found resolver error as fatal", func() {
		apiErr := errors.New("AccessDenied: missing IAM permission")
		pc := &domain.PolicyConfig{
			Policies: []domain.Policy{
				policyWithPS("p1", "boom"),
			},
		}
		resolver := &stubResolver{
			psErr: map[string]error{"boom": apiErr},
		}

		err := config.ResolvePolicies(ctx, pc, resolver, logger)
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("AccessDenied"))
		Expect(pc.Policies[0].Error).To(BeEmpty())
	})

	It("does not re-resolve accounts that already have an id", func() {
		pc := &domain.PolicyConfig{
			Policies: []domain.Policy{
				{
					Name:           "preset",
					Group:          "g",
					Accounts:       []domain.Account{{ID: "111111111111", Name: "prod"}},
					PermissionSets: []domain.PermissionSet{{Name: "exists"}},
				},
			},
		}
		// "prod" intentionally absent from resolver.accounts — if the code
		// tried to resolve it the policy would be flagged broken.
		resolver := &stubResolver{
			permissionSets: map[string]string{"exists": "arn:aws:sso:::ps/exists"},
		}

		err := config.ResolvePolicies(ctx, pc, resolver, logger)
		Expect(err).NotTo(HaveOccurred())
		Expect(pc.Policies[0].Error).To(BeEmpty())
		Expect(pc.Policies[0].Accounts[0].ID).To(Equal("111111111111"))
	})
})
