package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/getsentry/sentry-go"
	"github.com/google/uuid"
	"glassier/internal/domain"
	"glassier/internal/repository"
	"go.uber.org/zap"
)

// ExtensionService lengthens the active sessions of a request.
type ExtensionService struct {
	extensions repository.ExtensionRepository
	sessions   repository.SessionRepository
	requests   repository.RequestRepository
	audit      repository.AuditLogRepository
	policies   *domain.PolicyConfig
	requestSvc *RequestService
	notifier   Notifier
	logger     *zap.Logger
}

func NewExtensionService(
	extensions repository.ExtensionRepository,
	sessions repository.SessionRepository,
	requests repository.RequestRepository,
	audit repository.AuditLogRepository,
	policies *domain.PolicyConfig,
	requestSvc *RequestService,
	notifier Notifier,
	logger *zap.Logger,
) *ExtensionService {
	return &ExtensionService{
		extensions: extensions,
		sessions:   sessions,
		requests:   requests,
		audit:      audit,
		policies:   policies,
		requestSvc: requestSvc,
		notifier:   notifier,
		logger:     logger,
	}
}

// extensionNeedsApproval is the single place that decides whether an
// extension waits for an approver. It mirrors the policy's rule for new
// requests: self-approvable policies extend immediately.
func extensionNeedsApproval(policy *domain.Policy) bool {
	return !policy.Approval.Self
}

// RemainingExtension returns how much longer the request's active sessions may
// run before reaching the policy's maximum duration.
func (s *ExtensionService) RemainingExtension(ctx context.Context, requestID string) (time.Duration, error) {
	_, policy, active, err := s.load(ctx, requestID)
	if err != nil {
		return 0, err
	}
	return remaining(policy, active), nil
}

// RequestExtension asks to extend the active sessions of a request by d.
// Depending on the policy the extension is applied at once or waits for an
// approver; either way the session total may not exceed the policy maximum.
func (s *ExtensionService) RequestExtension(ctx context.Context, requestID, actorEmail string, d time.Duration) (*domain.Extension, error) {
	if d <= 0 {
		return nil, fmt.Errorf("extension must be longer than zero")
	}
	req, policy, active, err := s.load(ctx, requestID)
	if err != nil {
		return nil, err
	}
	if !strings.EqualFold(actorEmail, req.RequesterEmail) {
		return nil, fmt.Errorf("only the requester can extend this session")
	}
	if left := remaining(policy, active); d > left {
		return nil, fmt.Errorf("extension of %s exceeds the %s maximum of policy %q (%s left)", d, policy.Duration.Max, policy.Name, left)
	}
	pending, err := s.extensions.GetPendingByRequestID(ctx, requestID)
	if err != nil {
		return nil, fmt.Errorf("failed to check pending extensions: %w", err)
	}
	if pending != nil {
		return nil, fmt.Errorf("an extension for this session is already waiting for approval")
	}

	now := time.Now()
	ext := &domain.Extension{
		ID:             uuid.New().String(),
		RequestID:      requestID,
		RequesterEmail: req.RequesterEmail,
		Duration:       d,
		Status:         domain.ExtensionStatusPending,
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	if err := s.extensions.Create(ctx, ext); err != nil {
		sentry.CaptureException(err)
		return nil, fmt.Errorf("failed to create extension: %w", err)
	}
	s.writeAudit(ctx, requestID, domain.AuditActionExtensionRequested, actorEmail, fmt.Sprintf("Extension by %s requested by %s", d, actorEmail))

	if !extensionNeedsApproval(policy) {
		if err := s.apply(ctx, req, ext, active, actorEmail); err != nil {
			if denyErr := s.extensions.Deny(ctx, ext.ID, "system"); denyErr != nil && !errors.Is(denyErr, repository.ErrExtensionDecided) {
				sentry.CaptureException(denyErr)
			}
			return nil, err
		}
		return ext, nil
	}

	s.notifier.NotifyExtensionRequested(ctx, req, ext)
	return ext, nil
}

// ApproveExtension applies a pending extension. Approvers are authorized the
// same way as for the original request.
func (s *ExtensionService) ApproveExtension(ctx context.Context, extensionID, approverEmail string) error {
	ext, err := s.pendingExtension(ctx, extensionID)
	if err != nil {
		return err
	}
	req, policy, active, err := s.load(ctx, ext.RequestID)
	if err != nil {
		return err
	}
	if err := s.requestSvc.AuthorizeApproval(ctx, req, approverEmail); err != nil {
		return err
	}
	if left := remaining(policy, active); ext.Duration > left {
		return fmt.Errorf("extension of %s exceeds the %s maximum of policy %q (%s left)", ext.Duration, policy.Duration.Max, policy.Name, left)
	}
	return s.apply(ctx, req, ext, active, approverEmail)
}

// DenyExtension rejects a pending extension. The requester can always cancel their own.
func (s *ExtensionService) DenyExtension(ctx context.Context, extensionID, actorEmail string) error {
	ext, err := s.pendingExtension(ctx, extensionID)
	if err != nil {
		return err
	}
	req, err := s.requests.GetByID(ctx, ext.RequestID)
	if err != nil {
		return fmt.Errorf("failed to get request: %w", err)
	}
	if !strings.EqualFold(actorEmail, req.RequesterEmail) {
		policy, err := s.requestSvc.findPolicy(req.PolicyName)
		if err != nil {
			return err
		}
		if err := s.requestSvc.checkApproverAuthorization(ctx, policy, actorEmail); err != nil {
			return err
		}
	}

	if err := s.extensions.Deny(ctx, ext.ID, actorEmail); err != nil {
		if !errors.Is(err, repository.ErrExtensionDecided) {
			sentry.CaptureException(err)
		}
		return fmt.Errorf("failed to update extension: %w", err)
	}
	ext.Status = domain.ExtensionStatusDenied
	ext.DecidedBy = actorEmail
	s.writeAudit(ctx, req.ID, domain.AuditActionExtensionDenied, actorEmail, fmt.Sprintf("Extension by %s denied by %s", ext.Duration, actorEmail))
	s.notifier.NotifyExtensionDecided(ctx, req, ext, nil)
	return nil
}

// GetPendingExtension returns the pending extension of a request, or nil.
func (s *ExtensionService) GetPendingExtension(ctx context.Context, requestID string) (*domain.Extension, error) {
	return s.extensions.GetPendingByRequestID(ctx, requestID)
}

func (s *ExtensionService) apply(ctx context.Context, req *domain.Request, ext *domain.Extension, active []domain.Session, actor string) error {
	extended := make([]*domain.Session, 0, len(active))
	expiries := make(map[string]repository.ExpiryChange, len(active))
	for _, sess := range active {
		from := sess.ExpiresAt
		sess.ExpiresAt = from.Add(ext.Duration)
		expiries[sess.ID] = repository.ExpiryChange{From: from, To: sess.ExpiresAt}
		extended = append(extended, &sess)
	}
	if err := s.extensions.Approve(ctx, ext.ID, actor, expiries); err != nil {
		if !errors.Is(err, repository.ErrExtensionDecided) && !errors.Is(err, repository.ErrSessionChanged) {
			sentry.CaptureException(err)
		}
		return fmt.Errorf("failed to extend sessions: %w", err)
	}
	ext.Status = domain.ExtensionStatusApproved
	ext.DecidedBy = actor
	s.writeAudit(ctx, req.ID, domain.AuditActionExtensionApproved, actor,
		fmt.Sprintf("Sessions extended by %s by %s, now expiring at %s", ext.Duration, actor, extended[0].ExpiresAt.Format(time.RFC3339)))
	s.logger.Info("sessions extended",
		zap.String("request_id", req.ID),
		zap.Duration("extension", ext.Duration),
		zap.String("actor", actor),
	)
	s.notifier.NotifyExtensionDecided(ctx, req, ext, extended)
	return nil
}

func (s *ExtensionService) pendingExtension(ctx context.Context, id string) (*domain.Extension, error) {
	ext, err := s.extensions.GetByID(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("failed to get extension: %w", err)
	}
	if ext.Status != domain.ExtensionStatusPending {
		return nil, fmt.Errorf("this extension can no longer be modified (current status: %s)", ext.Status)
	}
	return ext, nil
}

// load returns an active request, its policy and its live sessions.
func (s *ExtensionService) load(ctx context.Context, requestID string) (*domain.Request, *domain.Policy, []domain.Session, error) {
	req, err := s.requests.GetByID(ctx, requestID)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("failed to get request: %w", err)
	}
	if req.Status != domain.RequestStatusActive {
		return nil, nil, nil, fmt.Errorf("only active sessions can be extended (current status: %s)", req.Status)
	}
	policy, err := s.requestSvc.findPolicy(req.PolicyName)
	if err != nil {
		return nil, nil, nil, err
	}
	if err := s.requestSvc.checkRequesterMembership(ctx, policy, req.RequesterEmail); err != nil {
		return nil, nil, nil, err
	}
	sessions, err := s.sessions.GetByRequestID(ctx, requestID)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("failed to get sessions: %w", err)
	}
	now := time.Now()
	var active []domain.Session
	for _, sess := range sessions {
		if sess.RevokedAt == nil && sess.ExpiresAt.After(now) {
			active = append(active, sess)
		}
	}
	if len(active) == 0 {
		return nil, nil, nil, errors.New("this request has no active sessions to extend")
	}
	for _, sess := range active {
		if err := s.requestSvc.checkSessionInPolicy(policy, sess); err != nil {
			return nil, nil, nil, err
		}
	}
	return req, policy, active, nil
}

// remaining is how much the sessions may still grow before their total
// duration reaches the policy maximum.
func remaining(policy *domain.Policy, active []domain.Session) time.Duration {
	var longest time.Duration
	for _, sess := range active {
		longest = max(longest, sess.ExpiresAt.Sub(sess.StartsAt))
	}
	return max(0, policy.Duration.Max-longest)
}

func (s *ExtensionService) writeAudit(ctx context.Context, requestID string, action domain.AuditAction, actor, details string) {
	if err := s.audit.Create(ctx, &domain.AuditLog{
		ID:        uuid.New().String(),
		RequestID: requestID,
		Action:    action,
		Actor:     actor,
		Details:   details,
		CreatedAt: time.Now(),
	}); err != nil {
		sentry.CaptureException(err)
		s.logger.Error("failed to create audit log", zap.Error(err))
	}
}
