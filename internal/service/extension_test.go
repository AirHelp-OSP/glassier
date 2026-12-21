package service_test

import (
	"context"
	"fmt"
	"sync"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"glassier/internal/domain"
	"glassier/internal/repository"
	"glassier/internal/service"
	"go.uber.org/zap"
)

type fakeExtensionRepository struct {
	mu            sync.Mutex
	extensions    map[string]*domain.Extension
	sessions      *fakeSessionRepository
	beforeApprove func()
}

func newFakeExtensionRepository(sessions *fakeSessionRepository) *fakeExtensionRepository {
	return &fakeExtensionRepository{extensions: make(map[string]*domain.Extension), sessions: sessions}
}

func (f *fakeExtensionRepository) Create(_ context.Context, ext *domain.Extension) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	stored := *ext
	f.extensions[ext.ID] = &stored
	return nil
}

func (f *fakeExtensionRepository) GetByID(_ context.Context, id string) (*domain.Extension, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	ext, ok := f.extensions[id]
	if !ok {
		return nil, fmt.Errorf("extension %s not found", id)
	}
	out := *ext
	return &out, nil
}

func (f *fakeExtensionRepository) GetPendingByRequestID(_ context.Context, requestID string) (*domain.Extension, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, ext := range f.extensions {
		if ext.RequestID == requestID && ext.Status == domain.ExtensionStatusPending {
			out := *ext
			return &out, nil
		}
	}
	return nil, nil
}

func (f *fakeExtensionRepository) claim(id string, status domain.ExtensionStatus, decidedBy string) error {
	if f.extensions[id].Status != domain.ExtensionStatusPending {
		return repository.ErrExtensionDecided
	}
	f.extensions[id].Status = status
	f.extensions[id].DecidedBy = decidedBy
	return nil
}

func (f *fakeExtensionRepository) Deny(_ context.Context, id string, decidedBy string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.claim(id, domain.ExtensionStatusDenied, decidedBy)
}

func (f *fakeExtensionRepository) Approve(_ context.Context, id string, decidedBy string, expiries map[string]repository.ExpiryChange) error {
	if hook := f.beforeApprove; hook != nil {
		f.beforeApprove = nil
		hook()
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sessions.mu.Lock()
	defer f.sessions.mu.Unlock()
	for sessionID, change := range expiries {
		if sess := f.sessions.sessions[sessionID]; sess == nil || sess.RevokedAt != nil || !sess.ExpiresAt.Equal(change.From) {
			return repository.ErrSessionChanged
		}
	}
	if err := f.claim(id, domain.ExtensionStatusApproved, decidedBy); err != nil {
		return err
	}
	for sessionID, change := range expiries {
		f.sessions.sessions[sessionID].ExpiresAt = change.To
	}
	return nil
}

type extensionNotifier struct {
	service.NoopNotifier
	requested []*domain.Extension
	decided   []*domain.Extension
}

func (n *extensionNotifier) NotifyExtensionRequested(_ context.Context, _ *domain.Request, ext *domain.Extension) {
	n.requested = append(n.requested, ext)
}

func (n *extensionNotifier) NotifyExtensionDecided(_ context.Context, _ *domain.Request, ext *domain.Extension, _ []*domain.Session) {
	n.decided = append(n.decided, ext)
}

var _ = Describe("ExtensionService", func() {
	var (
		svc         *service.ExtensionService
		reqRepo     *fakeRequestRepository
		sessionRepo *fakeSessionRepository
		extRepo     *fakeExtensionRepository
		iamProvider *fakeIAMProvider
		notifier    *extensionNotifier
		policies    *domain.PolicyConfig
		ctx         context.Context
		start       time.Time
	)

	const requester = "alice@example.com"

	activeRequest := func(policyName string, sessionLength time.Duration) {
		start = time.Now().Add(-10 * time.Minute)
		Expect(reqRepo.Create(ctx, &domain.Request{
			ID: "req-1", PolicyName: policyName, RequesterEmail: requester, Status: domain.RequestStatusActive,
		})).To(Succeed())
		for _, id := range []string{"sess-1", "sess-2"} {
			Expect(sessionRepo.Create(ctx, &domain.Session{
				ID: id, RequestID: "req-1", StartsAt: start, ExpiresAt: start.Add(sessionLength),
				AccountID: "123456789012", PermissionSetARN: "arn:aws:sso:::permissionSet/ssoins-xxx/ps-admin",
			})).To(Succeed())
		}
	}

	expiry := func(id string) time.Time {
		s, err := sessionRepo.GetByID(ctx, id)
		Expect(err).NotTo(HaveOccurred())
		return s.ExpiresAt
	}

	BeforeEach(func() {
		ctx = context.Background()
		reqRepo = newFakeRequestRepository()
		sessionRepo = newFakeSessionRepository()
		auditRepo := newFakeAuditLogRepository()
		iamProvider = newFakeIAMProvider()
		notifier = &extensionNotifier{}
		policies = testPolicyConfig()
		policies.Policies = append(policies.Policies, domain.Policy{
			Name:           "self-service",
			Group:          "platform-engineers",
			Accounts:       []domain.Account{{ID: "123456789012"}},
			PermissionSets: []domain.PermissionSet{{Name: "AdministratorAccess", ARN: "arn:aws:sso:::permissionSet/ssoins-xxx/ps-admin"}},
			Approval:       domain.ApprovalConfig{Self: true},
			Duration:       domain.DurationConfig{Default: time.Hour, Max: 2 * time.Hour},
		})
		logger := zap.NewNop()
		sessionSvc := service.NewSessionService(sessionRepo, reqRepo, auditRepo, iamProvider, iamProvider, policies, notifier, logger)
		requestSvc := service.NewRequestService(reqRepo, auditRepo, policies, iamProvider, iamProvider, notifier, logger, sessionSvc)
		extRepo = newFakeExtensionRepository(sessionRepo)
		svc = service.NewExtensionService(extRepo, sessionRepo, reqRepo, auditRepo, policies, requestSvc, notifier, logger)
	})

	It("extends every active session at once for self-approvable policies", func() {
		activeRequest("self-service", time.Hour)

		ext, err := svc.RequestExtension(ctx, "req-1", requester, 30*time.Minute)

		Expect(err).NotTo(HaveOccurred())
		Expect(ext.Status).To(Equal(domain.ExtensionStatusApproved))
		Expect(expiry("sess-1")).To(BeTemporally("==", start.Add(90*time.Minute)))
		Expect(expiry("sess-2")).To(BeTemporally("==", start.Add(90*time.Minute)))
		Expect(notifier.requested).To(BeEmpty())
		Expect(notifier.decided).To(HaveLen(1))
	})

	It("refuses an extension once the requester has left the policy's group", func() {
		activeRequest("self-service", time.Hour)
		iamProvider.isGroupMemberFunc = func(string, string) (bool, error) { return false, nil }

		_, err := svc.RequestExtension(ctx, "req-1", requester, 30*time.Minute)

		Expect(err).To(MatchError(ContainSubstring("not authorized")))
		Expect(expiry("sess-1")).To(BeTemporally("==", start.Add(time.Hour)))
		Expect(svc.GetPendingExtension(ctx, "req-1")).To(BeNil())
		_, err = svc.RemainingExtension(ctx, "req-1")
		Expect(err).To(MatchError(ContainSubstring("not authorized")))
	})

	It("refuses to approve an extension once the requester has left the policy's group", func() {
		activeRequest("admin-access", time.Hour)
		ext, err := svc.RequestExtension(ctx, "req-1", requester, 30*time.Minute)
		Expect(err).NotTo(HaveOccurred())
		iamProvider.isGroupMemberFunc = func(email, _ string) (bool, error) { return email != requester, nil }

		Expect(svc.ApproveExtension(ctx, ext.ID, "manager@example.com")).To(MatchError(ContainSubstring("not authorized")))
		Expect(expiry("sess-1")).To(BeTemporally("==", start.Add(time.Hour)))
	})

	It("refuses to extend a session whose account or permission set left the policy", func() {
		activeRequest("self-service", time.Hour)

		policies.Policies[1].Accounts = []domain.Account{{ID: "999999999999"}}
		_, err := svc.RequestExtension(ctx, "req-1", requester, 30*time.Minute)
		Expect(err).To(MatchError(ContainSubstring(`account "123456789012" is not in policy`)))

		policies.Policies[1].Accounts = []domain.Account{{ID: "123456789012"}}
		policies.Policies[1].PermissionSets = []domain.PermissionSet{{Name: "ReadOnly", ARN: "arn:aws:sso:::permissionSet/ssoins-xxx/ps-ro"}}
		_, err = svc.RequestExtension(ctx, "req-1", requester, 30*time.Minute)
		Expect(err).To(MatchError(ContainSubstring("permission set")))
		Expect(expiry("sess-1")).To(BeTemporally("==", start.Add(time.Hour)))
	})

	It("does not leave a failed automatic extension pending", func() {
		activeRequest("self-service", time.Hour)
		extRepo.beforeApprove = func() {
			sess := sessionRepo.sessions["sess-1"]
			sess.ExpiresAt = sess.ExpiresAt.Add(15 * time.Minute)
		}

		_, err := svc.RequestExtension(ctx, "req-1", requester, 30*time.Minute)
		Expect(err).To(MatchError(repository.ErrSessionChanged))
		Expect(svc.GetPendingExtension(ctx, "req-1")).To(BeNil())

		_, err = svc.RequestExtension(ctx, "req-1", requester, 15*time.Minute)
		Expect(err).NotTo(HaveOccurred())
		Expect(expiry("sess-1")).To(BeTemporally("==", start.Add(90*time.Minute)))
	})

	It("waits for an approver when the policy is not self-approvable", func() {
		activeRequest("admin-access", time.Hour)

		ext, err := svc.RequestExtension(ctx, "req-1", requester, 30*time.Minute)

		Expect(err).NotTo(HaveOccurred())
		Expect(ext.Status).To(Equal(domain.ExtensionStatusPending))
		Expect(expiry("sess-1")).To(BeTemporally("==", start.Add(time.Hour)))
		Expect(notifier.requested).To(HaveLen(1))

		Expect(svc.ApproveExtension(ctx, ext.ID, requester)).To(MatchError(ContainSubstring("cannot approve your own")))
		Expect(svc.ApproveExtension(ctx, ext.ID, "manager@example.com")).To(Succeed())
		Expect(expiry("sess-1")).To(BeTemporally("==", start.Add(90*time.Minute)))
	})

	It("rejects extensions beyond the policy maximum", func() {
		activeRequest("admin-access", 90*time.Minute)

		left, err := svc.RemainingExtension(ctx, "req-1")
		Expect(err).NotTo(HaveOccurred())
		Expect(left).To(Equal(30 * time.Minute))

		_, err = svc.RequestExtension(ctx, "req-1", requester, time.Hour)
		Expect(err).To(MatchError(ContainSubstring("exceeds the 2h0m0s maximum")))
	})

	It("allows only the requester to ask and one pending extension at a time", func() {
		activeRequest("admin-access", time.Hour)

		_, err := svc.RequestExtension(ctx, "req-1", "mallory@example.com", 15*time.Minute)
		Expect(err).To(MatchError(ContainSubstring("only the requester")))

		_, err = svc.RequestExtension(ctx, "req-1", requester, 15*time.Minute)
		Expect(err).NotTo(HaveOccurred())
		_, err = svc.RequestExtension(ctx, "req-1", requester, 15*time.Minute)
		Expect(err).To(MatchError(ContainSubstring("already waiting")))
	})

	It("lets the requester cancel a pending extension", func() {
		activeRequest("admin-access", time.Hour)
		ext, err := svc.RequestExtension(ctx, "req-1", requester, 15*time.Minute)
		Expect(err).NotTo(HaveOccurred())

		Expect(svc.DenyExtension(ctx, ext.ID, requester)).To(Succeed())
		Expect(expiry("sess-1")).To(BeTemporally("==", start.Add(time.Hour)))
		Expect(notifier.decided).To(HaveLen(1))
		Expect(notifier.decided[0].Status).To(Equal(domain.ExtensionStatusDenied))
	})
})
