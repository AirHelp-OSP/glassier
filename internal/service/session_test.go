package service_test

import (
	"context"
	"fmt"
	"sync"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"glassier/internal/domain"
	"glassier/internal/iam"
	"glassier/internal/service"
	"go.uber.org/zap"
)

// --- Fake IAM Provider ---

type fakeIAMProvider struct {
	mu                  sync.Mutex
	grantedAccess       []iam.GrantResult
	revokedParams       []iam.RevokeParams
	grantErr            error
	revokeErr           error
	isGroupMemberResult *bool // nil means default to true
	isGroupMemberErr    error
	isGroupMemberFunc   func(userEmail, groupName string) (bool, error) // takes precedence when set
}

func newFakeIAMProvider() *fakeIAMProvider {
	return &fakeIAMProvider{}
}

func (f *fakeIAMProvider) GrantAccess(_ context.Context, params iam.GrantParams) (*iam.GrantResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.grantErr != nil {
		return nil, f.grantErr
	}
	result := iam.GrantResult{
		PermissionSetARN: params.PermissionSetARN,
		PrincipalID:      fmt.Sprintf("principal-%s-%s", params.RequestID, params.AccountID),
		AccountID:        params.AccountID,
	}
	f.grantedAccess = append(f.grantedAccess, result)
	return &result, nil
}

func (f *fakeIAMProvider) RevokeAccess(_ context.Context, params iam.RevokeParams) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.revokeErr != nil {
		return f.revokeErr
	}
	f.revokedParams = append(f.revokedParams, params)
	return nil
}

func (f *fakeIAMProvider) ListGroupMemberEmails(context.Context, string) ([]string, error) {
	return nil, nil
}

func (f *fakeIAMProvider) IsGroupMember(_ context.Context, userEmail, groupName string) (bool, error) {
	f.mu.Lock()
	fn := f.isGroupMemberFunc
	err := f.isGroupMemberErr
	var result *bool
	if f.isGroupMemberResult != nil {
		v := *f.isGroupMemberResult
		result = &v
	}
	f.mu.Unlock()

	if fn != nil {
		return fn(userEmail, groupName)
	}
	if err != nil {
		return false, err
	}
	if result != nil {
		return *result, nil
	}
	// Default to true
	return true, nil
}

// --- Fake Session Repository ---

type fakeSessionRepository struct {
	mu       sync.Mutex
	sessions map[string]*domain.Session
}

func newFakeSessionRepository() *fakeSessionRepository {
	return &fakeSessionRepository{
		sessions: make(map[string]*domain.Session),
	}
}

func (f *fakeSessionRepository) Create(_ context.Context, session *domain.Session) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, exists := f.sessions[session.ID]; exists {
		return fmt.Errorf("session %s already exists", session.ID)
	}
	stored := *session
	f.sessions[session.ID] = &stored
	return nil
}

func (f *fakeSessionRepository) GetByID(_ context.Context, id string) (*domain.Session, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	session, ok := f.sessions[id]
	if !ok {
		return nil, fmt.Errorf("session %s not found", id)
	}
	copy := *session
	return &copy, nil
}

func (f *fakeSessionRepository) GetByRequestID(_ context.Context, requestID string) ([]domain.Session, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var result []domain.Session
	for _, session := range f.sessions {
		if session.RequestID == requestID {
			result = append(result, *session)
		}
	}
	if len(result) == 0 {
		return nil, fmt.Errorf("no sessions found for request %s", requestID)
	}
	return result, nil
}

func (f *fakeSessionRepository) ListActive(_ context.Context) ([]domain.Session, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var result []domain.Session
	for _, session := range f.sessions {
		if session.RevokedAt == nil && session.ExpiresAt.After(time.Now()) {
			result = append(result, *session)
		}
	}
	return result, nil
}

func (f *fakeSessionRepository) ListActiveSince(_ context.Context, since time.Time) ([]domain.Session, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var result []domain.Session
	for _, session := range f.sessions {
		if session.ExpiresAt.After(since) && (session.RevokedAt == nil || session.RevokedAt.After(since)) {
			result = append(result, *session)
		}
	}
	return result, nil
}

func (f *fakeSessionRepository) ListExpired(_ context.Context) ([]domain.Session, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var result []domain.Session
	for _, session := range f.sessions {
		if session.RevokedAt == nil && session.ExpiresAt.Before(time.Now()) {
			result = append(result, *session)
		}
	}
	return result, nil
}

func (f *fakeSessionRepository) MarkRevoked(_ context.Context, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	session, ok := f.sessions[id]
	if !ok {
		return fmt.Errorf("session %s not found", id)
	}
	now := time.Now()
	session.RevokedAt = &now
	return nil
}

func (f *fakeSessionRepository) MarkExpiryWarned(_ context.Context, ids []string, expiresAt time.Time) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	marked := false
	for _, id := range ids {
		if s := f.sessions[id]; s.RevokedAt == nil && s.ExpiresAt.Equal(expiresAt) {
			s.ExpiryWarnedFor = &expiresAt
			marked = true
		}
	}
	return marked, nil
}

type endedNotifier struct {
	service.NoopNotifier
	ended          []string
	expiring       []string
	activatedState []domain.RequestStatus
}

func (n *endedNotifier) NotifySessionActivated(_ context.Context, req *domain.Request, _ []*domain.Session, _ string) {
	n.activatedState = append(n.activatedState, req.Status)
}

func (n *endedNotifier) NotifySessionExpiring(_ context.Context, req *domain.Request, _ time.Time) {
	n.expiring = append(n.expiring, req.ID)
}

func (n *endedNotifier) NotifySessionEnded(_ context.Context, req *domain.Request, _ string) {
	n.ended = append(n.ended, req.ID)
}

// --- Tests ---

var _ = Describe("SessionService", func() {
	var (
		svc         *service.SessionService
		sessionRepo *fakeSessionRepository
		reqRepo     *fakeRequestRepository
		auditRepo   *fakeAuditLogRepository
		iamProvider *fakeIAMProvider
		notifier    *endedNotifier
		ctx         context.Context
	)

	BeforeEach(func() {
		notifier = &endedNotifier{}
		sessionRepo = newFakeSessionRepository()
		reqRepo = newFakeRequestRepository()
		auditRepo = newFakeAuditLogRepository()
		iamProvider = newFakeIAMProvider()
		logger := zap.NewNop()
		policies := &domain.PolicyConfig{
			Policies: []domain.Policy{
				{
					Name:        "admin-access",
					Description: "Admin access policy",
					Group:       "platform-engineers",
					Accounts:    []domain.Account{{ID: "123456789012"}},
					PermissionSets: []domain.PermissionSet{
						{Name: "AdministratorAccess", ARN: "arn:aws:sso:::permissionSet/ssoins-xxx/ps-admin"},
					},
					Approval: domain.ApprovalConfig{
						Groups: []string{"platform-eng-leads"},
					},
				},
			},
		}
		svc = service.NewSessionService(sessionRepo, reqRepo, auditRepo, iamProvider, iamProvider, policies, notifier, logger)
		ctx = context.Background()
	})

	// Helper to create a pending request in the repo
	createPendingRequest := func() *domain.Request {
		now := time.Now()
		req := &domain.Request{
			ID:                "req-123",
			PolicyName:        "admin-access",
			PermissionSetARN:  "arn:aws:sso:::permissionSet/ssoins-xxx/ps-admin",
			PermissionSetName: "AdministratorAccess",
			AccountIDs:        []string{"123456789012"},
			RequesterSlack:    "alice",
			RequesterEmail:    "alice@example.com",
			RequestedDuration: 1 * time.Hour,
			Status:            domain.RequestStatusPending,
			Reason:            "debug prod issue",
			CreatedAt:         now,
			UpdatedAt:         now,
		}
		err := reqRepo.Create(ctx, req)
		Expect(err).NotTo(HaveOccurred())
		return req
	}

	Describe("ActivateRequest", func() {
		It("creates sessions, calls IAM provider, transitions request to active, and creates audit logs", func() {
			req := createPendingRequest()

			sessions, err := svc.ActivateRequest(ctx, req.ID, "alice@example.com", nil)
			Expect(err).NotTo(HaveOccurred())
			Expect(sessions).To(HaveLen(1))

			session := sessions[0]

			// Verify session fields
			Expect(session.ID).NotTo(BeEmpty())
			Expect(session.RequestID).To(Equal(req.ID))
			Expect(session.PermissionSetARN).To(Equal("arn:aws:sso:::permissionSet/ssoins-xxx/ps-admin"))
			Expect(session.AccountID).To(Equal("123456789012"))
			Expect(session.PrincipalID).NotTo(BeEmpty())
			Expect(session.StartsAt).NotTo(BeZero())
			Expect(session.ExpiresAt).NotTo(BeZero())
			Expect(session.ExpiresAt).To(BeTemporally(">", session.StartsAt))
			Expect(session.RevokedAt).To(BeNil())

			// Verify IAM provider was called
			Expect(iamProvider.grantedAccess).To(HaveLen(1))
			Expect(notifier.activatedState).To(Equal([]domain.RequestStatus{domain.RequestStatusActive}))

			// Verify request status changed to active
			updatedReq, err := reqRepo.GetByID(ctx, req.ID)
			Expect(err).NotTo(HaveOccurred())
			Expect(updatedReq.Status).To(Equal(domain.RequestStatusActive))

			// Verify audit log entries (session_started + role_created)
			logs, err := auditRepo.ListByRequestID(ctx, req.ID)
			Expect(err).NotTo(HaveOccurred())
			Expect(logs).To(HaveLen(2))

			actions := []domain.AuditAction{}
			for _, l := range logs {
				actions = append(actions, l.Action)
			}
			Expect(actions).To(ContainElement(domain.AuditActionSessionStarted))
			Expect(actions).To(ContainElement(domain.AuditActionRoleCreated))
		})

	})

	Describe("session ended notification", func() {
		It("fires only once the last session of the request is revoked", func() {
			now := time.Now()
			req := &domain.Request{
				ID: "req-multi", PolicyName: "admin-access", PermissionSetARN: "arn:aws:sso:::permissionSet/ssoins-xxx/ps-admin",
				AccountIDs: []string{"123456789012", "210987654321"}, RequesterEmail: "alice@example.com",
				RequestedDuration: time.Hour, Status: domain.RequestStatusPending, CreatedAt: now, UpdatedAt: now,
			}
			Expect(reqRepo.Create(ctx, req)).To(Succeed())

			sessions, err := svc.ActivateRequest(ctx, req.ID, "alice@example.com", nil)
			Expect(err).NotTo(HaveOccurred())
			Expect(sessions).To(HaveLen(2))

			Expect(svc.RevokeSession(ctx, sessions[0].ID, "system")).To(Succeed())
			Expect(notifier.ended).To(BeEmpty())

			Expect(svc.RevokeSession(ctx, sessions[1].ID, "system")).To(Succeed())
			Expect(notifier.ended).To(Equal([]string{req.ID}))
		})

		It("fires once when all sessions are revoked together", func() {
			req := createPendingRequest()
			_, err := svc.ActivateRequest(ctx, req.ID, "alice@example.com", nil)
			Expect(err).NotTo(HaveOccurred())

			Expect(svc.RevokeRequestSessions(ctx, req.ID, "system", nil)).To(Succeed())
			Expect(notifier.ended).To(Equal([]string{req.ID}))
		})
	})

	Describe("RevokeSession", func() {
		It("calls IAM provider, marks session revoked, updates request status, and creates audit logs", func() {
			req := createPendingRequest()

			sessions, err := svc.ActivateRequest(ctx, req.ID, "alice@example.com", nil)
			Expect(err).NotTo(HaveOccurred())
			Expect(sessions).To(HaveLen(1))
			session := sessions[0]

			err = svc.RevokeSession(ctx, session.ID, "charlie")
			Expect(err).NotTo(HaveOccurred())

			// Verify session is revoked
			revokedSession, err := sessionRepo.GetByID(ctx, session.ID)
			Expect(err).NotTo(HaveOccurred())
			Expect(revokedSession.RevokedAt).NotTo(BeNil())

			// Verify IAM provider was called to revoke with correct params
			Expect(iamProvider.revokedParams).To(HaveLen(1))
			Expect(iamProvider.revokedParams[0].PermissionSetARN).To(Equal(session.PermissionSetARN))
			Expect(iamProvider.revokedParams[0].PrincipalID).To(Equal(session.PrincipalID))
			Expect(iamProvider.revokedParams[0].AccountID).To(Equal(session.AccountID))

			// Verify request status changed to revoked
			updatedReq, err := reqRepo.GetByID(ctx, req.ID)
			Expect(err).NotTo(HaveOccurred())
			Expect(updatedReq.Status).To(Equal(domain.RequestStatusRevoked))

			// Verify audit log entries include session_revoked and role_revoked
			logs, err := auditRepo.ListByRequestID(ctx, req.ID)
			Expect(err).NotTo(HaveOccurred())

			actions := []domain.AuditAction{}
			for _, l := range logs {
				actions = append(actions, l.Action)
			}
			Expect(actions).To(ContainElement(domain.AuditActionSessionRevoked))
			Expect(actions).To(ContainElement(domain.AuditActionRoleRevoked))
		})

		It("allows the requester to revoke their own session", func() {
			req := createPendingRequest()

			sessions, err := svc.ActivateRequest(ctx, req.ID, "alice@example.com", nil)
			Expect(err).NotTo(HaveOccurred())
			session := sessions[0]

			// Requester is alice@example.com — should be allowed regardless of group membership
			result := false
			iamProvider.isGroupMemberResult = &result

			err = svc.RevokeSession(ctx, session.ID, "alice@example.com")
			Expect(err).NotTo(HaveOccurred())

			revokedSession, err := sessionRepo.GetByID(ctx, session.ID)
			Expect(err).NotTo(HaveOccurred())
			Expect(revokedSession.RevokedAt).NotTo(BeNil())
		})

		It("denies revocation for unauthorized user", func() {
			req := createPendingRequest()

			sessions, err := svc.ActivateRequest(ctx, req.ID, "alice@example.com", nil)
			Expect(err).NotTo(HaveOccurred())
			session := sessions[0]

			// Not the requester and not in any approver group
			result := false
			iamProvider.isGroupMemberResult = &result

			err = svc.RevokeSession(ctx, session.ID, "mallory@example.com")
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("not allowed to revoke this session"))

			// Verify session was NOT revoked
			s, err := sessionRepo.GetByID(ctx, session.ID)
			Expect(err).NotTo(HaveOccurred())
			Expect(s.RevokedAt).To(BeNil())
		})

		It("marks session as revoked when IAM assignment is already deleted", func() {
			req := createPendingRequest()

			sessions, err := svc.ActivateRequest(ctx, req.ID, "alice@example.com", nil)
			Expect(err).NotTo(HaveOccurred())
			session := sessions[0]

			// Simulate IAM returning ErrAssignmentNotFound (assignment already deleted)
			func() {
				iamProvider.mu.Lock()
				defer iamProvider.mu.Unlock()
				iamProvider.revokeErr = iam.ErrAssignmentNotFound
			}()

			err = svc.RevokeSession(ctx, session.ID, "system")
			Expect(err).NotTo(HaveOccurred())

			// Verify session is revoked
			revokedSession, err := sessionRepo.GetByID(ctx, session.ID)
			Expect(err).NotTo(HaveOccurred())
			Expect(revokedSession.RevokedAt).NotTo(BeNil())

			// Verify request status changed to revoked
			updatedReq, err := reqRepo.GetByID(ctx, req.ID)
			Expect(err).NotTo(HaveOccurred())
			Expect(updatedReq.Status).To(Equal(domain.RequestStatusRevoked))

			// Verify audit log contains the "already removed" detail
			logs, err := auditRepo.ListByRequestID(ctx, req.ID)
			Expect(err).NotTo(HaveOccurred())
			var found bool
			for _, l := range logs {
				if l.Action == domain.AuditActionRoleRevoked {
					Expect(l.Details).To(ContainSubstring("was already removed"))
					Expect(l.Details).To(ContainSubstring("assignment not found in AWS"))
					found = true
				}
			}
			Expect(found).To(BeTrue())
		})

		It("returns error for already-revoked session", func() {
			req := createPendingRequest()

			sessions, err := svc.ActivateRequest(ctx, req.ID, "alice@example.com", nil)
			Expect(err).NotTo(HaveOccurred())
			session := sessions[0]

			err = svc.RevokeSession(ctx, session.ID, "charlie")
			Expect(err).NotTo(HaveOccurred())

			// Try to revoke again
			err = svc.RevokeSession(ctx, session.ID, "charlie")
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("has already been revoked"))
		})
	})

	Describe("CleanupExpired", func() {
		It("finds expired un-revoked sessions and revokes each one", func() {
			req := createPendingRequest()

			sessions, err := svc.ActivateRequest(ctx, req.ID, "alice@example.com", nil)
			Expect(err).NotTo(HaveOccurred())
			session := sessions[0]

			// Manually set the session to be expired (ExpiresAt in the past)
			func() {
				sessionRepo.mu.Lock()
				defer sessionRepo.mu.Unlock()
				s := sessionRepo.sessions[session.ID]
				s.ExpiresAt = time.Now().Add(-1 * time.Minute)
			}()

			err = svc.CleanupExpired(ctx)
			Expect(err).NotTo(HaveOccurred())

			// Verify the session was revoked
			revokedSession, err := sessionRepo.GetByID(ctx, session.ID)
			Expect(err).NotTo(HaveOccurred())
			Expect(revokedSession.RevokedAt).NotTo(BeNil())

			// Verify IAM permission set assignment was revoked
			Expect(iamProvider.revokedParams).To(HaveLen(1))
		})
	})

	Describe("WarnExpiring", func() {
		setExpiry := func(id string, in time.Duration) {
			sessionRepo.mu.Lock()
			defer sessionRepo.mu.Unlock()
			sessionRepo.sessions[id].StartsAt = time.Now().Add(-time.Hour)
			sessionRepo.sessions[id].ExpiresAt = time.Now().Add(in)
		}

		It("warns once when a session enters its last 15 minutes", func() {
			req := createPendingRequest()
			sessions, err := svc.ActivateRequest(ctx, req.ID, "alice@example.com", nil)
			Expect(err).NotTo(HaveOccurred())

			Expect(svc.WarnExpiring(ctx)).To(Succeed())
			Expect(notifier.expiring).To(BeEmpty())

			setExpiry(sessions[0].ID, 14*time.Minute)
			Expect(svc.WarnExpiring(ctx)).To(Succeed())
			Expect(svc.WarnExpiring(ctx)).To(Succeed())
			Expect(notifier.expiring).To(Equal([]string{req.ID}))
		})

		It("warns again after the session is extended", func() {
			req := createPendingRequest()
			sessions, err := svc.ActivateRequest(ctx, req.ID, "alice@example.com", nil)
			Expect(err).NotTo(HaveOccurred())
			setExpiry(sessions[0].ID, 14*time.Minute)
			Expect(svc.WarnExpiring(ctx)).To(Succeed())

			setExpiry(sessions[0].ID, 44*time.Minute)
			Expect(svc.WarnExpiring(ctx)).To(Succeed())
			Expect(notifier.expiring).To(HaveLen(1))

			setExpiry(sessions[0].ID, 10*time.Minute)
			Expect(svc.WarnExpiring(ctx)).To(Succeed())
			Expect(svc.WarnExpiring(ctx)).To(Succeed())
			Expect(notifier.expiring).To(HaveLen(2))
		})

		It("warns about the new expiry after an extension too short to leave the last 15 minutes", func() {
			req := createPendingRequest()
			sessions, err := svc.ActivateRequest(ctx, req.ID, "alice@example.com", nil)
			Expect(err).NotTo(HaveOccurred())
			setExpiry(sessions[0].ID, 5*time.Minute)
			Expect(svc.WarnExpiring(ctx)).To(Succeed())

			setExpiry(sessions[0].ID, 10*time.Minute)
			Expect(svc.WarnExpiring(ctx)).To(Succeed())
			Expect(notifier.expiring).To(HaveLen(2))
		})

		It("skips a session that never lasts longer than the warning", func() {
			req := createPendingRequest()
			sessions, err := svc.ActivateRequest(ctx, req.ID, "alice@example.com", nil)
			Expect(err).NotTo(HaveOccurred())
			sessionRepo.mu.Lock()
			sessionRepo.sessions[sessions[0].ID].ExpiresAt = sessions[0].StartsAt.Add(15 * time.Minute)
			sessionRepo.mu.Unlock()

			Expect(svc.WarnExpiring(ctx)).To(Succeed())
			Expect(notifier.expiring).To(BeEmpty())
		})
	})

	Describe("GetSession", func() {
		It("returns session by ID", func() {
			req := createPendingRequest()

			sessions, err := svc.ActivateRequest(ctx, req.ID, "alice@example.com", nil)
			Expect(err).NotTo(HaveOccurred())
			created := sessions[0]

			got, err := svc.GetSession(ctx, created.ID)
			Expect(err).NotTo(HaveOccurred())
			Expect(got.ID).To(Equal(created.ID))
			Expect(got.RequestID).To(Equal(req.ID))
		})

		It("returns error for non-existent session", func() {
			got, err := svc.GetSession(ctx, "non-existent")
			Expect(err).To(HaveOccurred())
			Expect(got).To(BeNil())
		})
	})

	Describe("GetSessionsByRequestID", func() {
		It("returns sessions for a request", func() {
			req := createPendingRequest()

			created, err := svc.ActivateRequest(ctx, req.ID, "alice@example.com", nil)
			Expect(err).NotTo(HaveOccurred())

			got, err := svc.GetSessionsByRequestID(ctx, req.ID)
			Expect(err).NotTo(HaveOccurred())
			Expect(got).To(HaveLen(1))
			Expect(got[0].ID).To(Equal(created[0].ID))
			Expect(got[0].RequestID).To(Equal(req.ID))
		})

		It("returns error for request with no session", func() {
			got, err := svc.GetSessionsByRequestID(ctx, "no-session-request")
			Expect(err).To(HaveOccurred())
			Expect(got).To(BeNil())
		})
	})

	Describe("RevokeRequestSessions", func() {
		It("revokes all active sessions for a request and updates request status", func() {
			req := createPendingRequest()
			req.AccountIDs = []string{"123456789012", "987654321098"}
			reqRepo.mu.Lock()
			reqRepo.requests[req.ID].AccountIDs = req.AccountIDs
			reqRepo.mu.Unlock()

			sessions, err := svc.ActivateRequest(ctx, req.ID, "alice@example.com", nil)
			Expect(err).NotTo(HaveOccurred())
			Expect(sessions).To(HaveLen(2))

			var progress []int
			progressFn := func(current, total int, accountID string) {
				progress = append(progress, current)
			}

			err = svc.RevokeRequestSessions(ctx, req.ID, "charlie", progressFn)
			Expect(err).NotTo(HaveOccurred())

			// Verify all sessions are revoked
			for _, s := range sessions {
				got, err := sessionRepo.GetByID(ctx, s.ID)
				Expect(err).NotTo(HaveOccurred())
				Expect(got.RevokedAt).NotTo(BeNil())
			}

			// Verify IAM provider was called for each session
			Expect(iamProvider.revokedParams).To(HaveLen(2))

			// Verify request status changed to revoked
			updatedReq, err := reqRepo.GetByID(ctx, req.ID)
			Expect(err).NotTo(HaveOccurred())
			Expect(updatedReq.Status).To(Equal(domain.RequestStatusRevoked))

			// Verify progress was reported
			Expect(progress).To(Equal([]int{1, 2}))
		})

		It("returns error and does not update request status when IAM revoke fails for one account", func() {
			req := createPendingRequest()
			req.AccountIDs = []string{"123456789012", "987654321098"}
			reqRepo.mu.Lock()
			reqRepo.requests[req.ID].AccountIDs = req.AccountIDs
			reqRepo.mu.Unlock()

			sessions, err := svc.ActivateRequest(ctx, req.ID, "alice@example.com", nil)
			Expect(err).NotTo(HaveOccurred())
			Expect(sessions).To(HaveLen(2))

			// Make all IAM revoke calls fail
			iamProvider.mu.Lock()
			iamProvider.revokeErr = fmt.Errorf("IAM revoke failure")
			iamProvider.mu.Unlock()

			err = svc.RevokeRequestSessions(ctx, req.ID, "charlie", nil)
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("some sessions failed to revoke"))

			// Verify request status was NOT changed to revoked (still active)
			updatedReq, err := reqRepo.GetByID(ctx, req.ID)
			Expect(err).NotTo(HaveOccurred())
			Expect(updatedReq.Status).To(Equal(domain.RequestStatusActive))
		})
	})
})
