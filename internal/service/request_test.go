package service_test

import (
	"context"
	"fmt"
	"sort"
	"sync"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"glassier/internal/domain"
	"glassier/internal/repository"
	"glassier/internal/service"
	"go.uber.org/zap"
)

// --- Fake RequestRepository ---

type fakeRequestRepository struct {
	mu       sync.Mutex
	requests map[string]*domain.Request
}

func newFakeRequestRepository() *fakeRequestRepository {
	return &fakeRequestRepository{
		requests: make(map[string]*domain.Request),
	}
}

func (f *fakeRequestRepository) Create(_ context.Context, req *domain.Request) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, exists := f.requests[req.ID]; exists {
		return fmt.Errorf("request %s already exists", req.ID)
	}
	stored := *req
	f.requests[req.ID] = &stored
	return nil
}

func (f *fakeRequestRepository) GetByID(_ context.Context, id string) (*domain.Request, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	req, ok := f.requests[id]
	if !ok {
		return nil, fmt.Errorf("request %s not found", id)
	}
	copy := *req
	return &copy, nil
}

func (f *fakeRequestRepository) UpdateStatus(_ context.Context, id string, status domain.RequestStatus) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	req, ok := f.requests[id]
	if !ok {
		return fmt.Errorf("request %s not found", id)
	}
	req.Status = status
	req.UpdatedAt = time.Now()
	return nil
}

func (f *fakeRequestRepository) ListByStatus(_ context.Context, status domain.RequestStatus) ([]domain.Request, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var result []domain.Request
	for _, req := range f.requests {
		if req.Status == status {
			result = append(result, *req)
		}
	}
	return result, nil
}

func (f *fakeRequestRepository) ListAll(_ context.Context) ([]domain.Request, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var result []domain.Request
	for _, req := range f.requests {
		result = append(result, *req)
	}
	return result, nil
}

func (f *fakeRequestRepository) ListByRequesterEmail(_ context.Context, email string) ([]domain.Request, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var result []domain.Request
	for _, req := range f.requests {
		if req.RequesterEmail == email {
			result = append(result, *req)
		}
	}
	return result, nil
}

func (f *fakeRequestRepository) ListPage(_ context.Context, filter repository.RequestFilter, limit, offset int) ([]domain.Request, int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	policies := make(map[string]bool, len(filter.PolicyNames))
	for _, p := range filter.PolicyNames {
		policies[p] = true
	}
	scoped := filter.RequesterEmail != "" || len(filter.PolicyNames) > 0
	var matched []domain.Request
	for _, req := range f.requests {
		if scoped && req.RequesterEmail != filter.RequesterEmail && !policies[req.PolicyName] {
			continue
		}
		if filter.Status != "" && string(req.Status) != filter.Status {
			continue
		}
		matched = append(matched, *req)
	}
	sort.Slice(matched, func(i, j int) bool { return matched[i].CreatedAt.After(matched[j].CreatedAt) })
	end := min(offset+limit, len(matched))
	if offset >= len(matched) {
		return nil, len(matched), nil
	}
	return matched[offset:end], len(matched), nil
}

// --- Fake AuditLogRepository ---

type fakeAuditLogRepository struct {
	mu   sync.Mutex
	logs []domain.AuditLog
}

func newFakeAuditLogRepository() *fakeAuditLogRepository {
	return &fakeAuditLogRepository{}
}

func (f *fakeAuditLogRepository) Create(_ context.Context, log *domain.AuditLog) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.logs = append(f.logs, *log)
	return nil
}

func (f *fakeAuditLogRepository) ListByRequestID(_ context.Context, requestID string) ([]domain.AuditLog, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var result []domain.AuditLog
	for _, l := range f.logs {
		if l.RequestID == requestID {
			result = append(result, l)
		}
	}
	return result, nil
}

func (f *fakeAuditLogRepository) ListAll(_ context.Context) ([]domain.AuditLog, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	result := make([]domain.AuditLog, len(f.logs))
	copy(result, f.logs)
	return result, nil
}

// --- Test Policy Config ---

func testPolicyConfig() *domain.PolicyConfig {
	return &domain.PolicyConfig{
		Policies: []domain.Policy{
			{
				Name:        "admin-access",
				Description: "Full admin access",
				Group:       "platform-engineers",
				Accounts:    []domain.Account{{ID: "123456789012"}},
				PermissionSets: []domain.PermissionSet{
					{Name: "AdministratorAccess", ARN: "arn:aws:sso:::permissionSet/ssoins-xxx/ps-admin"},
					{Name: "PowerUserAccess", ARN: "arn:aws:sso:::permissionSet/ssoins-xxx/ps-power"},
				},
				Approval: domain.ApprovalConfig{
					RequiredCount: 1,
					Groups:        []string{"managers"},
				},
				Duration: domain.DurationConfig{
					Default: 30 * time.Minute,
					Max:     2 * time.Hour,
				},
			},
		},
	}
}

var _ = Describe("RequestService", func() {
	var (
		svc         *service.RequestService
		reqRepo     *fakeRequestRepository
		auditRepo   *fakeAuditLogRepository
		iamProvider *fakeIAMProvider
		policies    *domain.PolicyConfig
		ctx         context.Context
	)

	BeforeEach(func() {
		reqRepo = newFakeRequestRepository()
		auditRepo = newFakeAuditLogRepository()
		iamProvider = newFakeIAMProvider()
		policies = testPolicyConfig()
		logger := zap.NewNop()
		sessionRepo := newFakeSessionRepository()
		sessionSvc := service.NewSessionService(sessionRepo, reqRepo, auditRepo, iamProvider, iamProvider, policies, &service.NoopNotifier{}, logger)
		svc = service.NewRequestService(reqRepo, auditRepo, policies, iamProvider, iamProvider, &service.NoopNotifier{}, logger, sessionSvc)
		ctx = context.Background()
	})

	Describe("CreateRequest", func() {
		It("creates a request with valid policy, permission set, and authorized requester", func() {
			req, err := svc.CreateRequest(ctx, "admin-access", "AdministratorAccess", []string{"123456789012"}, "alice", "alice@example.com", 1*time.Hour, "debug prod issue")
			Expect(err).NotTo(HaveOccurred())
			Expect(req).NotTo(BeNil())
			Expect(req.ID).NotTo(BeEmpty())
			Expect(req.PolicyName).To(Equal("admin-access"))
			Expect(req.PermissionSetARN).To(Equal("arn:aws:sso:::permissionSet/ssoins-xxx/ps-admin"))
			Expect(req.PermissionSetName).To(Equal("AdministratorAccess"))
			Expect(req.RequesterSlack).To(Equal("alice"))
			Expect(req.RequesterEmail).To(Equal("alice@example.com"))
			Expect(req.RequestedDuration).To(Equal(1 * time.Hour))
			Expect(req.Status).To(Equal(domain.RequestStatusPending))
			Expect(req.Reason).To(Equal("debug prod issue"))

			// Verify audit log entry was created
			logs, err := auditRepo.ListByRequestID(ctx, req.ID)
			Expect(err).NotTo(HaveOccurred())
			Expect(logs).To(HaveLen(1))
			Expect(logs[0].Action).To(Equal(domain.AuditActionRequestCreated))
			Expect(logs[0].Actor).To(Equal("alice"))
		})

		It("returns error for unknown policy", func() {
			req, err := svc.CreateRequest(ctx, "nonexistent-policy", "AdministratorAccess", []string{"123456789012"}, "alice", "alice@example.com", 1*time.Hour, "reason")
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("policy"))
			Expect(req).To(BeNil())
		})

		It("rejects a request against a policy flagged with an Error", func() {
			policies.Policies[0].Error = `permission set "data-overpower" not found`
			req, err := svc.CreateRequest(ctx, "admin-access", "AdministratorAccess", []string{"123456789012"}, "alice", "alice@example.com", 1*time.Hour, "reason")
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("unavailable"))
			Expect(err.Error()).To(ContainSubstring("data-overpower"))
			Expect(req).To(BeNil())
		})

		It("returns error for invalid permission set name", func() {
			req, err := svc.CreateRequest(ctx, "admin-access", "NonexistentAccess", []string{"123456789012"}, "alice", "alice@example.com", 1*time.Hour, "reason")
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("permission set"))
			Expect(req).To(BeNil())
		})

		It("returns error for unauthorized requester", func() {
			notMember := false
			iamProvider.isGroupMemberResult = &notMember
			req, err := svc.CreateRequest(ctx, "admin-access", "AdministratorAccess", []string{"123456789012"}, "charlie", "charlie@example.com", 1*time.Hour, "reason")
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("not authorized to use"))
			Expect(req).To(BeNil())
		})

		It("returns error when duration exceeds policy max", func() {
			req, err := svc.CreateRequest(ctx, "admin-access", "AdministratorAccess", []string{"123456789012"}, "alice", "alice@example.com", 3*time.Hour, "reason")
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("duration"))
			Expect(req).To(BeNil())
		})

		It("uses policy default duration when zero duration is provided", func() {
			req, err := svc.CreateRequest(ctx, "admin-access", "AdministratorAccess", []string{"123456789012"}, "alice", "alice@example.com", 0, "reason")
			Expect(err).NotTo(HaveOccurred())
			Expect(req).NotTo(BeNil())
			Expect(req.RequestedDuration).To(Equal(30 * time.Minute))
		})
	})

	Describe("ApproveRequest", func() {
		It("transitions pending request to approved when approver is in approver group", func() {
			req, err := svc.CreateRequest(ctx, "admin-access", "AdministratorAccess", []string{"123456789012"}, "alice", "alice@example.com", 1*time.Hour, "reason")
			Expect(err).NotTo(HaveOccurred())

			err = svc.ApproveRequest(ctx, req.ID, "charlie@example.com")
			Expect(err).NotTo(HaveOccurred())

			got, err := svc.GetRequest(ctx, req.ID)
			Expect(err).NotTo(HaveOccurred())
			Expect(got.Status).To(Equal(domain.RequestStatusActive))

			// Verify audit log entries (request_created + request_approved + role_created + session_started)
			logs, err := auditRepo.ListByRequestID(ctx, req.ID)
			Expect(err).NotTo(HaveOccurred())
			Expect(logs).To(HaveLen(4))
			Expect(logs[1].Action).To(Equal(domain.AuditActionRequestApproved))
			Expect(logs[1].Actor).To(Equal("charlie@example.com"))
		})

		It("returns error on non-pending request", func() {
			req, err := svc.CreateRequest(ctx, "admin-access", "AdministratorAccess", []string{"123456789012"}, "alice", "alice@example.com", 1*time.Hour, "reason")
			Expect(err).NotTo(HaveOccurred())

			err = svc.ApproveRequest(ctx, req.ID, "charlie@example.com")
			Expect(err).NotTo(HaveOccurred())

			// Try to approve again - should fail since it's now active
			err = svc.ApproveRequest(ctx, req.ID, "charlie@example.com")
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("can no longer be modified"))
		})

		It("rejects self-approval when policy disallows it", func() {
			req, err := svc.CreateRequest(ctx, "admin-access", "AdministratorAccess", []string{"123456789012"}, "alice", "alice@example.com", 1*time.Hour, "reason")
			Expect(err).NotTo(HaveOccurred())

			err = svc.ApproveRequest(ctx, req.ID, "alice@example.com")
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("cannot approve your own request"))

			// Verify request was NOT approved
			got, err := svc.GetRequest(ctx, req.ID)
			Expect(err).NotTo(HaveOccurred())
			Expect(got.Status).To(Equal(domain.RequestStatusPending))
		})

		It("allows self-approval when policy permits it", func() {
			policies.Policies[0].Approval.Self = true
			req, err := svc.CreateRequest(ctx, "admin-access", "AdministratorAccess", []string{"123456789012"}, "alice", "alice@example.com", 1*time.Hour, "reason")
			Expect(err).NotTo(HaveOccurred())

			err = svc.ApproveRequest(ctx, req.ID, "alice@example.com")
			Expect(err).NotTo(HaveOccurred())

			got, err := svc.GetRequest(ctx, req.ID)
			Expect(err).NotTo(HaveOccurred())
			Expect(got.Status).To(Equal(domain.RequestStatusActive))
		})

		It("rejects approval from user not in approver group", func() {
			iamProvider.isGroupMemberFunc = func(userEmail, groupName string) (bool, error) {
				// Allow requester's group check but deny approver's group check
				if groupName == "platform-engineers" {
					return true, nil
				}
				return false, nil
			}

			req, err := svc.CreateRequest(ctx, "admin-access", "AdministratorAccess", []string{"123456789012"}, "alice", "alice@example.com", 1*time.Hour, "reason")
			Expect(err).NotTo(HaveOccurred())

			err = svc.ApproveRequest(ctx, req.ID, "mallory@example.com")
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("not allowed to approve or deny"))

			// Verify request was NOT approved
			got, err := svc.GetRequest(ctx, req.ID)
			Expect(err).NotTo(HaveOccurred())
			Expect(got.Status).To(Equal(domain.RequestStatusPending))
		})

		It("rejects approval when no approver groups are configured", func() {
			policies.Policies[0].Approval.Groups = nil

			req, err := svc.CreateRequest(ctx, "admin-access", "AdministratorAccess", []string{"123456789012"}, "alice", "alice@example.com", 1*time.Hour, "reason")
			Expect(err).NotTo(HaveOccurred())

			err = svc.ApproveRequest(ctx, req.ID, "charlie@example.com")
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("not allowed to approve or deny"))
		})

		It("allows self-approval even when no approver groups are configured", func() {
			policies.Policies[0].Approval.Self = true
			policies.Policies[0].Approval.Groups = nil

			req, err := svc.CreateRequest(ctx, "admin-access", "AdministratorAccess", []string{"123456789012"}, "alice", "alice@example.com", 1*time.Hour, "reason")
			Expect(err).NotTo(HaveOccurred())

			err = svc.ApproveRequest(ctx, req.ID, "alice@example.com")
			Expect(err).NotTo(HaveOccurred())

			got, err := svc.GetRequest(ctx, req.ID)
			Expect(err).NotTo(HaveOccurred())
			Expect(got.Status).To(Equal(domain.RequestStatusActive))
		})

		It("allows approval when approver is in the users list", func() {
			policies.Policies[0].Approval.Users = []string{"bob@example.com"}

			req, err := svc.CreateRequest(ctx, "admin-access", "AdministratorAccess", []string{"123456789012"}, "alice", "alice@example.com", 1*time.Hour, "reason")
			Expect(err).NotTo(HaveOccurred())

			err = svc.ApproveRequest(ctx, req.ID, "bob@example.com")
			Expect(err).NotTo(HaveOccurred())

			got, err := svc.GetRequest(ctx, req.ID)
			Expect(err).NotTo(HaveOccurred())
			Expect(got.Status).To(Equal(domain.RequestStatusActive))
		})

		It("allows approval by users list even with no groups configured", func() {
			policies.Policies[0].Approval.Groups = nil
			policies.Policies[0].Approval.Users = []string{"bob@example.com"}

			req, err := svc.CreateRequest(ctx, "admin-access", "AdministratorAccess", []string{"123456789012"}, "alice", "alice@example.com", 1*time.Hour, "reason")
			Expect(err).NotTo(HaveOccurred())

			err = svc.ApproveRequest(ctx, req.ID, "bob@example.com")
			Expect(err).NotTo(HaveOccurred())

			got, err := svc.GetRequest(ctx, req.ID)
			Expect(err).NotTo(HaveOccurred())
			Expect(got.Status).To(Equal(domain.RequestStatusActive))
		})

		It("allows approval by users list with case-insensitive email match", func() {
			policies.Policies[0].Approval.Users = []string{"Bob@Example.Com"}

			req, err := svc.CreateRequest(ctx, "admin-access", "AdministratorAccess", []string{"123456789012"}, "alice", "alice@example.com", 1*time.Hour, "reason")
			Expect(err).NotTo(HaveOccurred())

			err = svc.ApproveRequest(ctx, req.ID, "bob@example.com")
			Expect(err).NotTo(HaveOccurred())

			got, err := svc.GetRequest(ctx, req.ID)
			Expect(err).NotTo(HaveOccurred())
			Expect(got.Status).To(Equal(domain.RequestStatusActive))
		})

		It("returns error and keeps request pending when IAM provisioning fails", func() {
			iamProvider.grantErr = fmt.Errorf("IAM provisioning failure")

			req, err := svc.CreateRequest(ctx, "admin-access", "AdministratorAccess", []string{"123456789012"}, "alice", "alice@example.com", 1*time.Hour, "reason")
			Expect(err).NotTo(HaveOccurred())

			err = svc.ApproveRequest(ctx, req.ID, "charlie@example.com")
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("failed to grant access"))

			got, err := svc.GetRequest(ctx, req.ID)
			Expect(err).NotTo(HaveOccurred())
			Expect(got.Status).To(Equal(domain.RequestStatusPending))
		})

		It("rejects approval when user is in neither users list nor groups", func() {
			policies.Policies[0].Approval.Users = []string{"bob@example.com"}
			iamProvider.isGroupMemberFunc = func(userEmail, groupName string) (bool, error) {
				if groupName == "platform-engineers" {
					return true, nil
				}
				return false, nil
			}

			req, err := svc.CreateRequest(ctx, "admin-access", "AdministratorAccess", []string{"123456789012"}, "alice", "alice@example.com", 1*time.Hour, "reason")
			Expect(err).NotTo(HaveOccurred())

			err = svc.ApproveRequest(ctx, req.ID, "mallory@example.com")
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("not allowed to approve or deny"))
		})
	})

	Describe("DenyRequest", func() {
		It("transitions pending request to denied when actor is in approver group", func() {
			req, err := svc.CreateRequest(ctx, "admin-access", "AdministratorAccess", []string{"123456789012"}, "alice", "alice@example.com", 1*time.Hour, "reason")
			Expect(err).NotTo(HaveOccurred())

			err = svc.DenyRequest(ctx, req.ID, "charlie@example.com", "not justified")
			Expect(err).NotTo(HaveOccurred())

			got, err := svc.GetRequest(ctx, req.ID)
			Expect(err).NotTo(HaveOccurred())
			Expect(got.Status).To(Equal(domain.RequestStatusDenied))

			// Verify audit log entry uses email
			logs, err := auditRepo.ListByRequestID(ctx, req.ID)
			Expect(err).NotTo(HaveOccurred())
			Expect(logs).To(HaveLen(2)) // request_created + request_denied
			Expect(logs[1].Action).To(Equal(domain.AuditActionRequestDenied))
			Expect(logs[1].Actor).To(Equal("charlie@example.com"))
		})

		It("returns error on non-pending request", func() {
			req, err := svc.CreateRequest(ctx, "admin-access", "AdministratorAccess", []string{"123456789012"}, "alice", "alice@example.com", 1*time.Hour, "reason")
			Expect(err).NotTo(HaveOccurred())

			err = svc.DenyRequest(ctx, req.ID, "charlie@example.com", "reason")
			Expect(err).NotTo(HaveOccurred())

			// Try to deny again - should fail since it's now denied
			err = svc.DenyRequest(ctx, req.ID, "charlie@example.com", "reason")
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("can no longer be modified"))
		})

		It("allows the requester to deny (cancel) their own request", func() {
			req, err := svc.CreateRequest(ctx, "admin-access", "AdministratorAccess", []string{"123456789012"}, "alice", "alice@example.com", 1*time.Hour, "reason")
			Expect(err).NotTo(HaveOccurred())

			// Even with group membership denied, requester can cancel their own request
			notMember := false
			iamProvider.isGroupMemberResult = &notMember

			err = svc.DenyRequest(ctx, req.ID, "alice@example.com", "changed my mind")
			Expect(err).NotTo(HaveOccurred())

			got, err := svc.GetRequest(ctx, req.ID)
			Expect(err).NotTo(HaveOccurred())
			Expect(got.Status).To(Equal(domain.RequestStatusDenied))
		})

		It("rejects denial from unauthorized user", func() {
			iamProvider.isGroupMemberFunc = func(userEmail, groupName string) (bool, error) {
				if groupName == "platform-engineers" {
					return true, nil
				}
				return false, nil
			}

			req, err := svc.CreateRequest(ctx, "admin-access", "AdministratorAccess", []string{"123456789012"}, "alice", "alice@example.com", 1*time.Hour, "reason")
			Expect(err).NotTo(HaveOccurred())

			err = svc.DenyRequest(ctx, req.ID, "mallory@example.com", "I want to deny this")
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("not allowed to approve or deny"))

			// Verify request was NOT denied
			got, err := svc.GetRequest(ctx, req.ID)
			Expect(err).NotTo(HaveOccurred())
			Expect(got.Status).To(Equal(domain.RequestStatusPending))
		})

		It("rejects denial from non-requester when no approver groups are configured", func() {
			policies.Policies[0].Approval.Groups = nil

			req, err := svc.CreateRequest(ctx, "admin-access", "AdministratorAccess", []string{"123456789012"}, "alice", "alice@example.com", 1*time.Hour, "reason")
			Expect(err).NotTo(HaveOccurred())

			err = svc.DenyRequest(ctx, req.ID, "charlie@example.com", "nope")
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("not allowed to approve or deny"))
		})

		It("allows self-denial even when no approver groups are configured", func() {
			policies.Policies[0].Approval.Groups = nil

			req, err := svc.CreateRequest(ctx, "admin-access", "AdministratorAccess", []string{"123456789012"}, "alice", "alice@example.com", 1*time.Hour, "reason")
			Expect(err).NotTo(HaveOccurred())

			err = svc.DenyRequest(ctx, req.ID, "alice@example.com", "changed my mind")
			Expect(err).NotTo(HaveOccurred())

			got, err := svc.GetRequest(ctx, req.ID)
			Expect(err).NotTo(HaveOccurred())
			Expect(got.Status).To(Equal(domain.RequestStatusDenied))
		})

		It("allows denial when actor is in the users list", func() {
			policies.Policies[0].Approval.Users = []string{"bob@example.com"}

			req, err := svc.CreateRequest(ctx, "admin-access", "AdministratorAccess", []string{"123456789012"}, "alice", "alice@example.com", 1*time.Hour, "reason")
			Expect(err).NotTo(HaveOccurred())

			err = svc.DenyRequest(ctx, req.ID, "bob@example.com", "not justified")
			Expect(err).NotTo(HaveOccurred())

			got, err := svc.GetRequest(ctx, req.ID)
			Expect(err).NotTo(HaveOccurred())
			Expect(got.Status).To(Equal(domain.RequestStatusDenied))
		})
	})

	Describe("GetRequest", func() {
		It("returns request by ID", func() {
			created, err := svc.CreateRequest(ctx, "admin-access", "AdministratorAccess", []string{"123456789012"}, "alice", "alice@example.com", 1*time.Hour, "reason")
			Expect(err).NotTo(HaveOccurred())

			got, err := svc.GetRequest(ctx, created.ID)
			Expect(err).NotTo(HaveOccurred())
			Expect(got.ID).To(Equal(created.ID))
			Expect(got.PolicyName).To(Equal("admin-access"))
		})

		It("returns error for non-existent request", func() {
			got, err := svc.GetRequest(ctx, "non-existent-id")
			Expect(err).To(HaveOccurred())
			Expect(got).To(BeNil())
		})
	})

	Describe("ListRequests", func() {
		It("returns all requests", func() {
			_, err := svc.CreateRequest(ctx, "admin-access", "AdministratorAccess", []string{"123456789012"}, "alice", "alice@example.com", 1*time.Hour, "reason 1")
			Expect(err).NotTo(HaveOccurred())

			_, err = svc.CreateRequest(ctx, "admin-access", "PowerUserAccess", []string{"123456789012"}, "bob", "bob@example.com", 30*time.Minute, "reason 2")
			Expect(err).NotTo(HaveOccurred())

			all, err := svc.ListRequests(ctx)
			Expect(err).NotTo(HaveOccurred())
			Expect(all).To(HaveLen(2))
		})

		It("returns empty list when no requests exist", func() {
			all, err := svc.ListRequests(ctx)
			Expect(err).NotTo(HaveOccurred())
			Expect(all).To(BeEmpty())
		})
	})

	Describe("ListRequestsByGroups", func() {
		BeforeEach(func() {
			policies.Policies = append(policies.Policies, domain.Policy{
				Name:     "security-access",
				Group:    "security-team",
				Accounts: []domain.Account{{ID: "123456789012"}},
				PermissionSets: []domain.PermissionSet{
					{Name: "ReadOnly", ARN: "arn:aws:sso:::permissionSet/ssoins-xxx/ps-ro"},
				},
				Duration: domain.DurationConfig{Default: 30 * time.Minute, Max: 2 * time.Hour},
			})

			_, err := svc.CreateRequest(ctx, "admin-access", "AdministratorAccess", []string{"123456789012"}, "alice", "alice@example.com", time.Hour, "r1")
			Expect(err).NotTo(HaveOccurred())
			_, err = svc.CreateRequest(ctx, "security-access", "ReadOnly", []string{"123456789012"}, "carol", "carol@example.com", time.Hour, "r2")
			Expect(err).NotTo(HaveOccurred())
		})

		It("returns only requests whose policy group is in the given set", func() {
			got, err := svc.ListRequestsByGroups(ctx, []string{"platform-engineers"})
			Expect(err).NotTo(HaveOccurred())
			Expect(got).To(HaveLen(1))
			Expect(got[0].PolicyName).To(Equal("admin-access"))
		})

		It("returns requests across multiple groups", func() {
			got, err := svc.ListRequestsByGroups(ctx, []string{"platform-engineers", "security-team"})
			Expect(err).NotTo(HaveOccurred())
			Expect(got).To(HaveLen(2))
		})

		It("returns empty slice when groups is empty", func() {
			got, err := svc.ListRequestsByGroups(ctx, nil)
			Expect(err).NotTo(HaveOccurred())
			Expect(got).To(BeEmpty())
		})
	})

	Describe("ListUserRequestsPage", func() {
		BeforeEach(func() {
			policies.Policies = append(policies.Policies, domain.Policy{
				Name:     "security-access",
				Group:    "security-team",
				Accounts: []domain.Account{{ID: "123456789012"}},
				PermissionSets: []domain.PermissionSet{
					{Name: "ReadOnly", ARN: "arn:aws:sso:::permissionSet/ssoins-xxx/ps-ro"},
				},
				Duration: domain.DurationConfig{Default: 30 * time.Minute, Max: 2 * time.Hour},
			})
			for i := range 3 {
				_, err := svc.CreateRequest(ctx, "admin-access", "AdministratorAccess", []string{"123456789012"}, "alice", "alice@example.com", time.Hour, fmt.Sprintf("r%d", i))
				Expect(err).NotTo(HaveOccurred())
			}
			_, err := svc.CreateRequest(ctx, "security-access", "ReadOnly", []string{"123456789012"}, "carol", "carol@example.com", time.Hour, "sec")
			Expect(err).NotTo(HaveOccurred())
		})

		It("returns own requests plus those of the user's group policies, one page at a time", func() {
			page, err := svc.ListUserRequestsPage(ctx, "carol@example.com", []string{"platform-engineers"}, "", "", 2, 3)
			Expect(err).NotTo(HaveOccurred())
			Expect(page.Total).To(Equal(4))
			Expect(page.Pages()).To(Equal(2))
			Expect(page.Requests).To(HaveLen(1))
		})

		It("excludes policies outside the user's groups", func() {
			page, err := svc.ListUserRequestsPage(ctx, "dave@example.com", []string{"security-team"}, "", "", 1, 50)
			Expect(err).NotTo(HaveOccurred())
			Expect(page.Total).To(Equal(1))
			Expect(page.Requests[0].PolicyName).To(Equal("security-access"))
		})

		It("returns nothing when the user has no email and no groups", func() {
			page, err := svc.ListUserRequestsPage(ctx, "", nil, "", "", 1, 50)
			Expect(err).NotTo(HaveOccurred())
			Expect(page.Total).To(BeZero())
		})

		It("clamps page and page size", func() {
			page, err := svc.ListRequestsPage(ctx, "", "", 0, 10000)
			Expect(err).NotTo(HaveOccurred())
			Expect(page.Page).To(Equal(1))
			Expect(page.PerPage).To(Equal(200))
		})
	})

	Describe("ListRequestsByRequester", func() {
		BeforeEach(func() {
			_, err := svc.CreateRequest(ctx, "admin-access", "AdministratorAccess", []string{"123456789012"}, "alice", "alice@example.com", time.Hour, "r1")
			Expect(err).NotTo(HaveOccurred())
			_, err = svc.CreateRequest(ctx, "admin-access", "PowerUserAccess", []string{"123456789012"}, "bob", "bob@example.com", time.Hour, "r2")
			Expect(err).NotTo(HaveOccurred())
		})

		It("returns only the requests submitted by the given user", func() {
			got, err := svc.ListRequestsByRequester(ctx, "alice@example.com")
			Expect(err).NotTo(HaveOccurred())
			Expect(got).To(HaveLen(1))
			Expect(got[0].RequesterEmail).To(Equal("alice@example.com"))
		})
	})
})
