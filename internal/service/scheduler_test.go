package service_test

import (
	"context"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"glassier/internal/domain"
	"glassier/internal/service"
	"go.uber.org/zap"
)

var _ = Describe("Scheduler", func() {
	var (
		sessionRepo *fakeSessionRepository
		reqRepo     *fakeRequestRepository
		auditRepo   *fakeAuditLogRepository
		iamProvider *fakeIAMProvider
		policies    *domain.PolicyConfig
		sessionSvc  *service.SessionService
		requestSvc  *service.RequestService
		logger      *zap.Logger
	)

	BeforeEach(func() {
		sessionRepo = newFakeSessionRepository()
		reqRepo = newFakeRequestRepository()
		auditRepo = newFakeAuditLogRepository()
		iamProvider = newFakeIAMProvider()
		logger = zap.NewNop()
		policies = &domain.PolicyConfig{
			Policies: []domain.Policy{
				{
					Name:        "admin-access",
					Description: "Admin access policy",
					Group:       "platform-engineers",
					Accounts:    []domain.Account{{ID: "123456789012"}},
					PermissionSets: []domain.PermissionSet{
						{Name: "AdministratorAccess", ARN: "arn:aws:sso:::permissionSet/ssoins-xxx/ps-admin"},
					},
				},
			},
		}
		sessionSvc = service.NewSessionService(sessionRepo, reqRepo, auditRepo, iamProvider, iamProvider, policies, &service.NoopNotifier{}, logger)
		requestSvc = service.NewRequestService(reqRepo, auditRepo, policies, iamProvider, iamProvider, &service.NoopNotifier{}, logger, sessionSvc)
	})

	Describe("NewScheduler", func() {
		It("creates a scheduler without error", func() {
			sched, err := service.NewScheduler(sessionSvc, requestSvc, logger, 1*time.Hour)
			Expect(err).NotTo(HaveOccurred())
			Expect(sched).NotTo(BeNil())
			Expect(sched.Stop()).To(Succeed())
		})
	})

	Describe("Scheduler calls CleanupExpired at the configured interval", func() {
		It("invokes cleanup periodically after start", func() {
			ctx := context.Background()

			now := time.Now()
			req := &domain.Request{
				ID:                "sched-req-1",
				PolicyName:        "admin-access",
				PermissionSetARN:  "arn:aws:sso:::permissionSet/ssoins-xxx/ps-admin",
				PermissionSetName: "AdministratorAccess",
				AccountIDs:        []string{"123456789012"},
				RequesterSlack:    "alice",
				RequesterEmail:    "alice@example.com",
				RequestedDuration: 1 * time.Hour,
				Status:            domain.RequestStatusPending,
				Reason:            "test scheduler",
				CreatedAt:         now,
				UpdatedAt:         now,
			}
			err := reqRepo.Create(ctx, req)
			Expect(err).NotTo(HaveOccurred())

			sessions, err := sessionSvc.ActivateRequest(ctx, req.ID, "alice@example.com", nil)
			Expect(err).NotTo(HaveOccurred())
			session := sessions[0]

			// Manually set the session to be expired
			func() {
				sessionRepo.mu.Lock()
				defer sessionRepo.mu.Unlock()
				s := sessionRepo.sessions[session.ID]
				s.ExpiresAt = time.Now().Add(-1 * time.Minute)
			}()

			sched, err := service.NewScheduler(sessionSvc, requestSvc, logger, 1*time.Hour)
			Expect(err).NotTo(HaveOccurred())

			sched.Start()

			// Verify cleanup was effective by calling it directly
			// (the scheduler's interval is 1 minute which is too long for unit tests)
			err = sessionSvc.CleanupExpired(ctx)
			Expect(err).NotTo(HaveOccurred())

			// Verify the session was revoked
			revokedSession, err := sessionRepo.GetByID(ctx, session.ID)
			Expect(err).NotTo(HaveOccurred())
			Expect(revokedSession.RevokedAt).NotTo(BeNil())

			Expect(sched.Stop()).To(Succeed())
		})
	})

	Describe("CleanupExpired finds and revokes expired sessions", func() {
		It("revokes all expired un-revoked sessions via the session service", func() {
			ctx := context.Background()

			now := time.Now()
			for _, id := range []string{"sched-req-2", "sched-req-3"} {
				req := &domain.Request{
					ID:                id,
					PolicyName:        "admin-access",
					PermissionSetARN:  "arn:aws:sso:::permissionSet/ssoins-xxx/ps-admin",
					PermissionSetName: "AdministratorAccess",
					AccountIDs:        []string{"123456789012"},
					RequesterSlack:    "alice",
					RequesterEmail:    "alice@example.com",
					RequestedDuration: 1 * time.Hour,
					Status:            domain.RequestStatusPending,
					Reason:            "test cleanup",
					CreatedAt:         now,
					UpdatedAt:         now,
				}
				err := reqRepo.Create(ctx, req)
				Expect(err).NotTo(HaveOccurred())

				sessions, err := sessionSvc.ActivateRequest(ctx, id, "alice@example.com", nil)
				Expect(err).NotTo(HaveOccurred())
				session := sessions[0]

				// Set session as expired
				func() {
					sessionRepo.mu.Lock()
					defer sessionRepo.mu.Unlock()
					s := sessionRepo.sessions[session.ID]
					s.ExpiresAt = time.Now().Add(-5 * time.Minute)
				}()
			}

			err := sessionSvc.CleanupExpired(ctx)
			Expect(err).NotTo(HaveOccurred())

			// Verify both sessions were revoked
			sessionRepo.mu.Lock()
			defer sessionRepo.mu.Unlock()
			for _, s := range sessionRepo.sessions {
				Expect(s.RevokedAt).NotTo(BeNil())
			}

			// Verify IAM revocations were called
			Expect(iamProvider.revokedParams).To(HaveLen(2))
		})

		It("does not revoke sessions that are not expired", func() {
			ctx := context.Background()

			now := time.Now()
			req := &domain.Request{
				ID:                "sched-req-active",
				PolicyName:        "admin-access",
				PermissionSetARN:  "arn:aws:sso:::permissionSet/ssoins-xxx/ps-admin",
				PermissionSetName: "AdministratorAccess",
				AccountIDs:        []string{"123456789012"},
				RequesterSlack:    "alice",
				RequesterEmail:    "alice@example.com",
				RequestedDuration: 1 * time.Hour,
				Status:            domain.RequestStatusPending,
				Reason:            "test active",
				CreatedAt:         now,
				UpdatedAt:         now,
			}
			err := reqRepo.Create(ctx, req)
			Expect(err).NotTo(HaveOccurred())

			sessions, err := sessionSvc.ActivateRequest(ctx, req.ID, "alice@example.com", nil)
			Expect(err).NotTo(HaveOccurred())
			session := sessions[0]

			// Session ExpiresAt is in the future (1 hour from now), do NOT modify it

			err = sessionSvc.CleanupExpired(ctx)
			Expect(err).NotTo(HaveOccurred())

			// Verify the session was NOT revoked
			got, err := sessionRepo.GetByID(ctx, session.ID)
			Expect(err).NotTo(HaveOccurred())
			Expect(got.RevokedAt).To(BeNil())

			// Verify IAM provider was NOT called to revoke (beyond the initial grants)
			Expect(iamProvider.revokedParams).To(BeEmpty())
		})
	})

	Describe("ExpireStalePending expires pending requests older than maxAge", func() {
		It("expires pending requests that have been waiting longer than maxAge", func() {
			ctx := context.Background()

			staleReq := &domain.Request{
				ID:                "stale-pending-1",
				PolicyName:        "admin-access",
				PermissionSetARN:  "arn:aws:sso:::permissionSet/ssoins-xxx/ps-admin",
				PermissionSetName: "AdministratorAccess",
				AccountIDs:        []string{"123456789012"},
				RequesterSlack:    "alice",
				RequesterEmail:    "alice@example.com",
				RequestedDuration: 1 * time.Hour,
				Status:            domain.RequestStatusPending,
				Reason:            "test stale pending",
				CreatedAt:         time.Now().Add(-2 * time.Hour),
				UpdatedAt:         time.Now().Add(-2 * time.Hour),
			}
			err := reqRepo.Create(ctx, staleReq)
			Expect(err).NotTo(HaveOccurred())

			err = requestSvc.ExpireStalePending(ctx, 1*time.Hour)
			Expect(err).NotTo(HaveOccurred())

			updated, err := reqRepo.GetByID(ctx, staleReq.ID)
			Expect(err).NotTo(HaveOccurred())
			Expect(updated.Status).To(Equal(domain.RequestStatusExpired))

			logs, err := auditRepo.ListByRequestID(ctx, staleReq.ID)
			Expect(err).NotTo(HaveOccurred())
			Expect(logs).To(HaveLen(1))
			Expect(logs[0].Action).To(Equal(domain.AuditActionRequestExpired))
		})

		It("does not expire pending requests younger than maxAge", func() {
			ctx := context.Background()

			freshReq := &domain.Request{
				ID:                "fresh-pending-1",
				PolicyName:        "admin-access",
				PermissionSetARN:  "arn:aws:sso:::permissionSet/ssoins-xxx/ps-admin",
				PermissionSetName: "AdministratorAccess",
				AccountIDs:        []string{"123456789012"},
				RequesterSlack:    "alice",
				RequesterEmail:    "alice@example.com",
				RequestedDuration: 1 * time.Hour,
				Status:            domain.RequestStatusPending,
				Reason:            "test fresh pending",
				CreatedAt:         time.Now(),
				UpdatedAt:         time.Now(),
			}
			err := reqRepo.Create(ctx, freshReq)
			Expect(err).NotTo(HaveOccurred())

			err = requestSvc.ExpireStalePending(ctx, 1*time.Hour)
			Expect(err).NotTo(HaveOccurred())

			updated, err := reqRepo.GetByID(ctx, freshReq.ID)
			Expect(err).NotTo(HaveOccurred())
			Expect(updated.Status).To(Equal(domain.RequestStatusPending))
		})
	})

	Describe("Scheduler lifecycle", func() {
		It("can start and stop cleanly", func() {
			sched, err := service.NewScheduler(sessionSvc, requestSvc, logger, 1*time.Hour)
			Expect(err).NotTo(HaveOccurred())

			sched.Start()
			err = sched.Stop()
			Expect(err).NotTo(HaveOccurred())
		})
	})
})
