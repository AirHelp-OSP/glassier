package service_test

import (
	"context"
	"fmt"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"glassier/internal/domain"
	"glassier/internal/iam"
	"glassier/internal/service"
	"go.uber.org/zap"
)

// --- Fake Audit Provider ---

type fakeAuditProvider struct {
	result *domain.AuditResult
	err    error
}

func (f *fakeAuditProvider) ListDirectAssignments(_ context.Context, progressFn iam.AuditProgressFunc) (*domain.AuditResult, error) {
	if f.err != nil {
		return nil, f.err
	}
	progressFn(domain.AuditProgress{
		Phase:   "complete",
		Current: 1,
		Total:   1,
		Message: "Done",
		Percent: 100,
	})
	return f.result, nil
}

// --- Blocking Audit Provider (for concurrency tests) ---

type blockingAuditProvider struct {
	result  *domain.AuditResult
	blocker chan struct{}
}

func (b *blockingAuditProvider) ListDirectAssignments(_ context.Context, progressFn iam.AuditProgressFunc) (*domain.AuditResult, error) {
	<-b.blocker
	progressFn(domain.AuditProgress{Phase: "complete", Percent: 100})
	return b.result, nil
}

// --- Fake Scan Repository ---

type fakeScanRepo struct {
	saved  *domain.AuditScanResult
	latest *domain.AuditScanResult
	err    error
}

func (f *fakeScanRepo) SaveResult(_ context.Context, result *domain.AuditScanResult) error {
	f.saved = result
	return f.err
}

func (f *fakeScanRepo) GetLatest(_ context.Context) (*domain.AuditScanResult, error) {
	return f.latest, f.err
}

var _ = Describe("AuditService", func() {
	var (
		svc      *service.AuditService
		provider *fakeAuditProvider
		scanRepo *fakeScanRepo
		policies *domain.PolicyConfig
		ctx      context.Context
	)

	BeforeEach(func() {
		policies = &domain.PolicyConfig{
			Policies: []domain.Policy{
				{
					Name: "admin-access",
					PermissionSets: []domain.PermissionSet{
						{Name: "AdministratorAccess", ARN: "arn:aws:sso:::permissionSet/ssoins-xxx/ps-admin"},
						{Name: "PowerUserAccess", ARN: "arn:aws:sso:::permissionSet/ssoins-xxx/ps-power"},
					},
				},
			},
		}
		provider = &fakeAuditProvider{}
		scanRepo = &fakeScanRepo{}
		logger := zap.NewNop()
		svc = service.NewAuditService(provider, policies, scanRepo, logger)
		ctx = context.Background()
	})

	Describe("RunAudit", func() {
		It("returns results from the audit provider", func() {
			provider.result = &domain.AuditResult{
				Assignments: []domain.DirectAssignment{
					{
						UserID:           "user-1",
						UserDisplayName:  "Alice",
						UserEmail:        "alice@example.com",
						PermissionSetARN: "arn:aws:sso:::permissionSet/ssoins-xxx/ps-other",
						AccountID:        "111111111111",
					},
				},
				TotalUsers: 1,
				ScannedAt:  "2026-02-27T00:00:00Z",
			}

			var progressCalls int
			result, err := svc.RunAudit(ctx, func(p domain.AuditProgress) {
				progressCalls++
			})
			Expect(err).NotTo(HaveOccurred())
			Expect(result).NotTo(BeNil())
			Expect(result.Assignments).To(HaveLen(1))
			Expect(result.TotalUsers).To(Equal(1))
			Expect(progressCalls).To(Equal(1))
		})

		It("enriches permission set names from policies", func() {
			provider.result = &domain.AuditResult{
				Assignments: []domain.DirectAssignment{
					{
						UserID:            "user-1",
						PermissionSetARN:  "arn:aws:sso:::permissionSet/ssoins-xxx/ps-admin",
						PermissionSetName: "",
					},
					{
						UserID:            "user-2",
						PermissionSetARN:  "arn:aws:sso:::permissionSet/ssoins-xxx/ps-power",
						PermissionSetName: "",
					},
					{
						UserID:            "user-3",
						PermissionSetARN:  "arn:aws:sso:::permissionSet/ssoins-xxx/ps-unknown",
						PermissionSetName: "",
					},
				},
				TotalUsers: 3,
			}

			result, err := svc.RunAudit(ctx, func(p domain.AuditProgress) {})
			Expect(err).NotTo(HaveOccurred())
			Expect(result.Assignments[0].PermissionSetName).To(Equal("AdministratorAccess"))
			Expect(result.Assignments[1].PermissionSetName).To(Equal("PowerUserAccess"))
			Expect(result.Assignments[2].PermissionSetName).To(BeEmpty())
		})

		It("returns error when audit provider fails", func() {
			provider.err = fmt.Errorf("AWS API unavailable")

			result, err := svc.RunAudit(ctx, func(p domain.AuditProgress) {})
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("AWS API unavailable"))
			Expect(result).To(BeNil())
		})
	})

	Describe("StartAudit", func() {
		It("runs the audit in the background and persists results", func() {
			provider.result = &domain.AuditResult{
				Assignments: []domain.DirectAssignment{
					{UserID: "user-1", UserDisplayName: "Alice", UserEmail: "alice@example.com",
						PermissionSetARN: "arn:aws:sso:::permissionSet/ssoins-xxx/ps-other", AccountID: "111111111111"},
				},
				TotalUsers: 1,
				ScannedAt:  "2026-02-27T00:00:00Z",
			}

			err := svc.StartAudit(context.Background())
			Expect(err).NotTo(HaveOccurred())

			Eventually(func() bool { return !svc.IsRunning() }, "5s").Should(BeTrue())

			Expect(scanRepo.saved).NotTo(BeNil())
			Expect(scanRepo.saved.TotalUsers).To(Equal(1))
			Expect(scanRepo.saved.Assignments).To(HaveLen(1))
		})

		It("returns ErrAuditInProgress when audit is already running", func() {
			blocker := make(chan struct{})
			slowProvider := &blockingAuditProvider{
				result:  &domain.AuditResult{ScannedAt: "2026-01-01T00:00:00Z"},
				blocker: blocker,
			}
			slowSvc := service.NewAuditService(slowProvider, policies, scanRepo, zap.NewNop())

			err := slowSvc.StartAudit(context.Background())
			Expect(err).NotTo(HaveOccurred())

			err = slowSvc.StartAudit(context.Background())
			Expect(err).To(MatchError(service.ErrAuditInProgress))

			close(blocker)
			Eventually(func() bool { return !slowSvc.IsRunning() }, "5s").Should(BeTrue())
		})
	})

	Describe("IsRunning", func() {
		It("returns false when no audit is running", func() {
			Expect(svc.IsRunning()).To(BeFalse())
		})
	})

	Describe("GetLatestResult", func() {
		It("returns nil when no results exist", func() {
			result, err := svc.GetLatestResult(ctx)
			Expect(err).NotTo(HaveOccurred())
			Expect(result).To(BeNil())
		})

		It("returns the latest result from the repository", func() {
			now := time.Now()
			scanRepo.latest = &domain.AuditScanResult{
				ID:               1,
				ScannedAt:        now,
				TotalUsers:       3,
				TotalAssignments: 5,
			}

			result, err := svc.GetLatestResult(ctx)
			Expect(err).NotTo(HaveOccurred())
			Expect(result).NotTo(BeNil())
			Expect(result.TotalUsers).To(Equal(3))
		})
	})
})
