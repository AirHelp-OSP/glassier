package service

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/getsentry/sentry-go"
	"github.com/google/uuid"
	"glassier/internal/domain"
	"glassier/internal/iam"
	"glassier/internal/repository"
	"go.uber.org/zap"
)

type RequestService struct {
	requests   repository.RequestRepository
	audit      repository.AuditLogRepository
	policies   *domain.PolicyConfig
	provider   iam.Provider
	cache      iam.GroupMembershipCache
	notifier   Notifier
	logger     *zap.Logger
	sessionSvc *SessionService
}

func NewRequestService(
	requests repository.RequestRepository,
	audit repository.AuditLogRepository,
	policies *domain.PolicyConfig,
	provider iam.Provider,
	cache iam.GroupMembershipCache,
	notifier Notifier,
	logger *zap.Logger,
	sessionSvc *SessionService,
) *RequestService {
	return &RequestService{
		requests:   requests,
		audit:      audit,
		policies:   policies,
		provider:   provider,
		cache:      cache,
		notifier:   notifier,
		logger:     logger,
		sessionSvc: sessionSvc,
	}
}

// CreateRequest creates a new break glass request after validating the policy,
// permission set, accounts, requester authorization, and duration constraints.
func (s *RequestService) CreateRequest(
	ctx context.Context,
	policyName string,
	permissionSetName string,
	accountIDs []string,
	requesterSlack string,
	requesterEmail string,
	duration time.Duration,
	reason string,
) (*domain.Request, error) {
	// Find policy by name
	policy, err := s.findPolicy(policyName)
	if err != nil {
		return nil, err
	}

	// Validate the selected permission set exists in the policy
	ps, err := s.findPermissionSet(policy, permissionSetName)
	if err != nil {
		return nil, err
	}

	// Validate selected accounts exist in the policy
	if len(accountIDs) == 0 {
		return nil, fmt.Errorf("at least one account must be selected")
	}
	if err := s.validateAccountIDs(policy, accountIDs); err != nil {
		return nil, err
	}

	if err := s.checkRequesterMembership(ctx, policy, requesterEmail); err != nil {
		return nil, err
	}

	// Validate duration
	if duration == 0 {
		duration = policy.Duration.Default
	}
	if duration > policy.Duration.Max {
		return nil, fmt.Errorf("requested duration (%s) exceeds the maximum of %s for policy %q", duration, policy.Duration.Max, policyName)
	}

	now := time.Now()
	req := &domain.Request{
		ID:                uuid.New().String(),
		PolicyName:        policyName,
		PermissionSetARN:  ps.ARN,
		PermissionSetName: ps.Name,
		AccountIDs:        accountIDs,
		RequesterSlack:    requesterSlack,
		RequesterEmail:    requesterEmail,
		RequestedDuration: duration,
		Status:            domain.RequestStatusPending,
		Reason:            reason,
		CreatedAt:         now,
		UpdatedAt:         now,
	}

	if err := s.requests.Create(ctx, req); err != nil {
		sentry.CaptureException(err)
		return nil, fmt.Errorf("failed to create request: %w", err)
	}

	// Create audit log entry
	auditLog := &domain.AuditLog{
		ID:        uuid.New().String(),
		RequestID: req.ID,
		Action:    domain.AuditActionRequestCreated,
		Actor:     requesterSlack,
		Details:   fmt.Sprintf("Request created for policy %q, permission set %q with duration %s", policyName, ps.Name, duration),
		CreatedAt: now,
	}
	if err := s.audit.Create(ctx, auditLog); err != nil {
		sentry.CaptureException(err)
		s.logger.Error("failed to create audit log", zap.Error(err))
	}

	s.logger.Info("request created",
		zap.String("request_id", req.ID),
		zap.String("policy", policyName),
		zap.String("permission_set", ps.Name),
		zap.String("requester_email", requesterEmail),
	)

	s.notifier.NotifyRequestCreated(ctx, req)

	return req, nil
}

// ApproveRequest transitions a pending request to approved after verifying the
// approver is authorized per the policy's approval configuration.
func (s *RequestService) ApproveRequest(ctx context.Context, requestID string, approverEmail string) error {
	req, err := s.requests.GetByID(ctx, requestID)
	if err != nil {
		sentry.CaptureException(err)
		return fmt.Errorf("failed to get request: %w", err)
	}

	if req.Status != domain.RequestStatusPending {
		return fmt.Errorf("this request can no longer be modified (current status: %s)", req.Status)
	}

	if err := s.AuthorizeApproval(ctx, req, approverEmail); err != nil {
		return err
	}

	// Create audit log entry for approval
	auditLog := &domain.AuditLog{
		ID:        uuid.New().String(),
		RequestID: requestID,
		Action:    domain.AuditActionRequestApproved,
		Actor:     approverEmail,
		Details:   fmt.Sprintf("Request approved by %s", approverEmail),
		CreatedAt: time.Now(),
	}
	if err := s.audit.Create(ctx, auditLog); err != nil {
		sentry.CaptureException(err)
		s.logger.Error("failed to create audit log", zap.Error(err))
	}

	// Activate the request (provisions IAM access and transitions to Active)
	if _, err := s.sessionSvc.ActivateRequest(ctx, requestID, approverEmail, nil); err != nil {
		return err
	}

	s.logger.Info("request approved and activated",
		zap.String("request_id", requestID),
		zap.String("approver", approverEmail),
	)

	// Slack notification for the active state is emitted by SessionService.ActivateRequest
	// via NotifySessionActivated, which carries the richer payload (accounts, expires-at)
	// needed to update the single message in place.

	return nil
}

// ApproveRequestWithProgress is like ApproveRequest but passes a progress callback
// to the session activation for SSE streaming.
func (s *RequestService) ApproveRequestWithProgress(ctx context.Context, requestID string, approverEmail string, progressFn ProgressFunc) error {
	req, err := s.requests.GetByID(ctx, requestID)
	if err != nil {
		sentry.CaptureException(err)
		return fmt.Errorf("failed to get request: %w", err)
	}

	if req.Status != domain.RequestStatusPending {
		return fmt.Errorf("this request can no longer be modified (current status: %s)", req.Status)
	}

	if err := s.AuthorizeApproval(ctx, req, approverEmail); err != nil {
		return err
	}

	auditLog := &domain.AuditLog{
		ID:        uuid.New().String(),
		RequestID: requestID,
		Action:    domain.AuditActionRequestApproved,
		Actor:     approverEmail,
		Details:   fmt.Sprintf("Request approved by %s", approverEmail),
		CreatedAt: time.Now(),
	}
	if err := s.audit.Create(ctx, auditLog); err != nil {
		sentry.CaptureException(err)
		s.logger.Error("failed to create audit log", zap.Error(err))
	}

	if _, err := s.sessionSvc.ActivateRequest(ctx, requestID, approverEmail, progressFn); err != nil {
		return err
	}

	s.logger.Info("request approved and activated",
		zap.String("request_id", requestID),
		zap.String("approver", approverEmail),
	)

	// Slack notification for the active state is emitted by SessionService.ActivateRequest
	// via NotifySessionActivated, which carries the richer payload (accounts, expires-at)
	// needed to update the single message in place.

	return nil
}

// DenyRequest transitions a pending request to denied after verifying the
// actor is authorized. The requester can always deny (cancel) their own request.
func (s *RequestService) DenyRequest(ctx context.Context, requestID string, actorEmail string, reason string) error {
	req, err := s.requests.GetByID(ctx, requestID)
	if err != nil {
		sentry.CaptureException(err)
		return fmt.Errorf("failed to get request: %w", err)
	}

	if req.Status != domain.RequestStatusPending {
		return fmt.Errorf("this request can no longer be modified (current status: %s)", req.Status)
	}

	if err := s.authorizeDenial(ctx, req, actorEmail); err != nil {
		return err
	}

	if err := s.requests.UpdateStatus(ctx, requestID, domain.RequestStatusDenied); err != nil {
		sentry.CaptureException(err)
		return fmt.Errorf("failed to update request status: %w", err)
	}

	// Create audit log entry
	auditLog := &domain.AuditLog{
		ID:        uuid.New().String(),
		RequestID: requestID,
		Action:    domain.AuditActionRequestDenied,
		Actor:     actorEmail,
		Details:   fmt.Sprintf("Request denied by %s: %s", actorEmail, reason),
		CreatedAt: time.Now(),
	}
	if err := s.audit.Create(ctx, auditLog); err != nil {
		sentry.CaptureException(err)
		s.logger.Error("failed to create audit log", zap.Error(err))
	}

	s.logger.Info("request denied",
		zap.String("request_id", requestID),
		zap.String("actor", actorEmail),
		zap.String("reason", reason),
	)

	req.Status = domain.RequestStatusDenied
	s.notifier.NotifyRequestDecided(ctx, req)

	return nil
}

// GetRequest returns a request by its ID.
func (s *RequestService) GetRequest(ctx context.Context, id string) (*domain.Request, error) {
	return s.requests.GetByID(ctx, id)
}

// ListRequests returns all requests.
func (s *RequestService) ListRequests(ctx context.Context) ([]domain.Request, error) {
	return s.requests.ListAll(ctx)
}

// RequestPage is one page of a request listing.
type RequestPage struct {
	Requests []domain.Request
	Total    int
	Page     int
	PerPage  int
}

// Pages returns the number of pages, at least 1.
func (p RequestPage) Pages() int {
	return max(1, (p.Total+p.PerPage-1)/p.PerPage)
}

const maxPerPage = 200

// ListRequestsPage returns one page of all requests matching status and query.
func (s *RequestService) ListRequestsPage(ctx context.Context, status, query string, page, perPage int) (RequestPage, error) {
	return s.listPage(ctx, repository.RequestFilter{Status: status, Query: query}, page, perPage)
}

// ListUserRequestsPage returns one page of the requests a user can see: their
// own plus those for policies of the given groups.
func (s *RequestService) ListUserRequestsPage(ctx context.Context, email string, groups []string, status, query string, page, perPage int) (RequestPage, error) {
	filter := repository.RequestFilter{RequesterEmail: email, Status: status, Query: query}
	allowed := make(map[string]bool, len(groups))
	for _, g := range groups {
		allowed[g] = true
	}
	for _, p := range s.policies.Policies {
		if allowed[p.Group] {
			filter.PolicyNames = append(filter.PolicyNames, p.Name)
		}
	}
	if filter.RequesterEmail == "" && len(filter.PolicyNames) == 0 {
		return RequestPage{Page: 1, PerPage: max(1, perPage)}, nil
	}
	return s.listPage(ctx, filter, page, perPage)
}

func (s *RequestService) listPage(ctx context.Context, filter repository.RequestFilter, page, perPage int) (RequestPage, error) {
	page = max(1, page)
	perPage = min(max(1, perPage), maxPerPage)
	requests, total, err := s.requests.ListPage(ctx, filter, perPage, (page-1)*perPage)
	if err != nil {
		return RequestPage{}, err
	}
	return RequestPage{Requests: requests, Total: total, Page: page, PerPage: perPage}, nil
}

// ListRequestsByGroups returns requests whose policy group is in the given set,
// newest first. Returns an empty slice if groups is empty.
func (s *RequestService) ListRequestsByGroups(ctx context.Context, groups []string) ([]domain.Request, error) {
	if len(groups) == 0 {
		return []domain.Request{}, nil
	}

	allowed := make(map[string]bool, len(groups))
	for _, g := range groups {
		allowed[g] = true
	}

	policyGroup := make(map[string]string, len(s.policies.Policies))
	for _, p := range s.policies.Policies {
		policyGroup[p.Name] = p.Group
	}

	all, err := s.requests.ListAll(ctx)
	if err != nil {
		return nil, err
	}

	filtered := make([]domain.Request, 0, len(all))
	for _, req := range all {
		if allowed[policyGroup[req.PolicyName]] {
			filtered = append(filtered, req)
		}
	}
	return filtered, nil
}

// ListRequestsByRequester returns requests submitted by the given user, newest first.
func (s *RequestService) ListRequestsByRequester(ctx context.Context, email string) ([]domain.Request, error) {
	return s.requests.ListByRequesterEmail(ctx, email)
}

// ExpireStalePending transitions pending requests that have not been acted on
// within the given threshold to expired.
func (s *RequestService) ExpireStalePending(ctx context.Context, maxAge time.Duration) error {
	pending, err := s.requests.ListByStatus(ctx, domain.RequestStatusPending)
	if err != nil {
		sentry.CaptureException(err)
		return fmt.Errorf("failed to list pending requests: %w", err)
	}

	now := time.Now()
	for _, req := range pending {
		if now.Sub(req.CreatedAt) < maxAge {
			continue
		}

		if err := s.requests.UpdateStatus(ctx, req.ID, domain.RequestStatusExpired); err != nil {
			sentry.CaptureException(err)
			s.logger.Error("failed to expire stale pending request",
				zap.String("request_id", req.ID),
				zap.Error(err),
			)
			continue
		}

		auditLog := &domain.AuditLog{
			ID:        uuid.New().String(),
			RequestID: req.ID,
			Action:    domain.AuditActionRequestExpired,
			Actor:     "system",
			Details:   fmt.Sprintf("Pending request expired after %s without approval", maxAge),
			CreatedAt: now,
		}
		if err := s.audit.Create(ctx, auditLog); err != nil {
			sentry.CaptureException(err)
			s.logger.Error("failed to create audit log", zap.Error(err))
		}

		s.logger.Info("expired stale pending request",
			zap.String("request_id", req.ID),
			zap.Duration("max_age", maxAge),
		)

		req := req
		req.Status = domain.RequestStatusExpired
		s.notifier.NotifyRequestDecided(ctx, &req)
	}

	return nil
}

// findPolicy looks up a policy by name in the loaded policy configuration.
// Policies flagged with an Error (failed to resolve against AWS at startup)
// are treated as unavailable so request submission and approval paths cannot
// act on them.
func (s *RequestService) findPolicy(name string) (*domain.Policy, error) {
	for i := range s.policies.Policies {
		if s.policies.Policies[i].Name == name {
			p := &s.policies.Policies[i]
			if p.Error != "" {
				return nil, fmt.Errorf("policy %q is unavailable: %s", name, p.Error)
			}
			return p, nil
		}
	}
	return nil, fmt.Errorf("policy %q not found", name)
}

// findPermissionSet validates the name is in the policy and returns the full permission set.
func (s *RequestService) findPermissionSet(policy *domain.Policy, name string) (*domain.PermissionSet, error) {
	for i := range policy.PermissionSets {
		if policy.PermissionSets[i].Name == name {
			return &policy.PermissionSets[i], nil
		}
	}
	return nil, fmt.Errorf("permission set %q not found in policy %q", name, policy.Name)
}

func (s *RequestService) checkRequesterMembership(ctx context.Context, policy *domain.Policy, email string) error {
	isMember, err := s.cache.IsGroupMember(ctx, email, policy.Group)
	if err != nil {
		sentry.CaptureException(err)
		return fmt.Errorf("failed to check group membership: %w", err)
	}
	if !isMember {
		return fmt.Errorf("you are not authorized to use the %q policy", policy.Name)
	}
	return nil
}

// AuthorizeApproval checks whether the approver is allowed to approve the given request.
// Self-approval is only allowed if the policy explicitly permits it.
// If approver groups are configured, the approver must be a member of at least one.
func (s *RequestService) AuthorizeApproval(ctx context.Context, req *domain.Request, approverEmail string) error {
	policy, err := s.findPolicy(req.PolicyName)
	if err != nil {
		return fmt.Errorf("failed to find policy for authorization: %w", err)
	}

	if strings.EqualFold(approverEmail, req.RequesterEmail) {
		if !policy.Approval.Self {
			return fmt.Errorf("you cannot approve your own request")
		}
		return nil
	}

	return s.checkApproverAuthorization(ctx, policy, approverEmail)
}

// authorizeDenial checks whether the actor is allowed to deny the given request.
// The requester can always deny (cancel) their own request.
// If approver groups are configured, the actor must be a member of at least one.
func (s *RequestService) authorizeDenial(ctx context.Context, req *domain.Request, actorEmail string) error {
	// The requester can always cancel their own request.
	if strings.EqualFold(actorEmail, req.RequesterEmail) {
		return nil
	}

	policy, err := s.findPolicy(req.PolicyName)
	if err != nil {
		return fmt.Errorf("failed to find policy for authorization: %w", err)
	}

	return s.checkApproverAuthorization(ctx, policy, actorEmail)
}

// checkApproverAuthorization verifies the actor is an approved user or member of at least one approver group.
func (s *RequestService) checkApproverAuthorization(ctx context.Context, policy *domain.Policy, actorEmail string) error {
	for _, u := range policy.Approval.Users {
		if strings.EqualFold(actorEmail, u) {
			return nil
		}
	}

	for _, group := range policy.Approval.Groups {
		isMember, err := s.cache.IsGroupMember(ctx, actorEmail, group)
		if err != nil {
			sentry.CaptureException(err)
			s.logger.Warn("failed to check group membership during authorization",
				zap.String("actor", actorEmail),
				zap.String("group", group),
				zap.Error(err),
			)
			continue
		}
		if isMember {
			return nil
		}
	}

	return fmt.Errorf("you are not allowed to approve or deny requests for policy %q", policy.Name)
}

// validateAccountIDs checks that all provided account IDs belong to the policy.
func (s *RequestService) checkSessionInPolicy(policy *domain.Policy, sess domain.Session) error {
	if err := s.validateAccountIDs(policy, []string{sess.AccountID}); err != nil {
		return err
	}
	for _, ps := range policy.PermissionSets {
		if ps.ARN == sess.PermissionSetARN {
			return nil
		}
	}
	return fmt.Errorf("permission set %q is not in policy %q", sess.PermissionSetARN, policy.Name)
}

func (s *RequestService) validateAccountIDs(policy *domain.Policy, accountIDs []string) error {
	allowed := make(map[string]bool, len(policy.Accounts))
	for _, a := range policy.Accounts {
		allowed[a.ID] = true
	}
	for _, id := range accountIDs {
		if !allowed[id] {
			return fmt.Errorf("account %q is not in policy %q", id, policy.Name)
		}
	}
	return nil
}
