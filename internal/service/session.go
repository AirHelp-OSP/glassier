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
	"glassier/internal/iam"
	"glassier/internal/repository"
	"go.uber.org/zap"
)

// ProgressFunc is called to report progress during multi-account operations.
// current is the 1-based index of the account being processed, total is the total count.
type ProgressFunc func(current, total int, accountID string)

type SessionService struct {
	sessions repository.SessionRepository
	requests repository.RequestRepository
	audit    repository.AuditLogRepository
	iam      iam.Provider
	cache    iam.GroupMembershipCache
	policies *domain.PolicyConfig
	notifier Notifier
	logger   *zap.Logger
}

func NewSessionService(
	sessions repository.SessionRepository,
	requests repository.RequestRepository,
	audit repository.AuditLogRepository,
	iamProvider iam.Provider,
	cache iam.GroupMembershipCache,
	policies *domain.PolicyConfig,
	notifier Notifier,
	logger *zap.Logger,
) *SessionService {
	return &SessionService{
		sessions: sessions,
		requests: requests,
		audit:    audit,
		iam:      iamProvider,
		cache:    cache,
		policies: policies,
		notifier: notifier,
		logger:   logger,
	}
}

// ActivateRequest activates a pending request by assigning the selected
// permission set to the user across all accounts in the policy.
// One session is created per account. actor is who approved the request.
func (s *SessionService) ActivateRequest(ctx context.Context, requestID string, actor string, progressFn ProgressFunc) ([]*domain.Session, error) {
	req, err := s.requests.GetByID(ctx, requestID)
	if err != nil {
		sentry.CaptureException(err)
		return nil, fmt.Errorf("failed to get request: %w", err)
	}

	if req.Status != domain.RequestStatusPending {
		return nil, fmt.Errorf("this request must be pending before it can be activated (current status: %s)", req.Status)
	}

	// Use a non-cancelable context for the entire activation so that IAM grants
	// and DB writes both complete even if the HTTP client disconnects.
	opCtx := context.WithoutCancel(ctx)

	now := time.Now()
	expiresAt := now.Add(req.RequestedDuration)
	var sessions []*domain.Session

	for i, accountID := range req.AccountIDs {
		if progressFn != nil {
			progressFn(i+1, len(req.AccountIDs), accountID)
		}

		result, err := s.iam.GrantAccess(opCtx, iam.GrantParams{
			UserEmail:        req.RequesterEmail,
			PermissionSetARN: req.PermissionSetARN,
			AccountID:        accountID,
			RequestID:        req.ID,
			Duration:         req.RequestedDuration,
		})
		if err != nil {
			// Rollback: revoke already-granted accounts
			for _, granted := range sessions {
				if revokeErr := s.iam.RevokeAccess(opCtx, iam.RevokeParams{
					PermissionSetARN: granted.PermissionSetARN,
					PrincipalID:      granted.PrincipalID,
					AccountID:        granted.AccountID,
				}); revokeErr != nil {
					sentry.CaptureException(revokeErr)
					s.logger.Error("failed to rollback grant during partial failure",
						zap.String("session_id", granted.ID),
						zap.Error(revokeErr),
					)
				}
			}
			sentry.CaptureException(err)
			return nil, fmt.Errorf("failed to grant access on account %s: %w", accountID, err)
		}

		session := &domain.Session{
			ID:               uuid.New().String(),
			RequestID:        requestID,
			PermissionSetARN: result.PermissionSetARN,
			AccountID:        result.AccountID,
			PrincipalID:      result.PrincipalID,
			StartsAt:         now,
			ExpiresAt:        expiresAt,
		}

		if err := s.sessions.Create(opCtx, session); err != nil {
			sentry.CaptureException(err)
			return nil, fmt.Errorf("failed to create session: %w", err)
		}

		sessions = append(sessions, session)

		// Audit log per account assignment
		accessAudit := &domain.AuditLog{
			ID:        uuid.New().String(),
			RequestID: requestID,
			Action:    domain.AuditActionRoleCreated,
			Actor:     req.RequesterSlack,
			Details:   fmt.Sprintf("Permission set %s assigned to user %s on account %s", req.PermissionSetName, result.PrincipalID, result.AccountID),
			CreatedAt: now,
		}
		if err := s.audit.Create(opCtx, accessAudit); err != nil {
			sentry.CaptureException(err)
			s.logger.Error("failed to create audit log", zap.Error(err))
		}
	}

	if err := s.requests.UpdateStatus(opCtx, requestID, domain.RequestStatusActive); err != nil {
		sentry.CaptureException(err)
		return nil, fmt.Errorf("failed to update request status: %w", err)
	}
	req.Status = domain.RequestStatusActive

	sessionAudit := &domain.AuditLog{
		ID:        uuid.New().String(),
		RequestID: requestID,
		Action:    domain.AuditActionSessionStarted,
		Actor:     req.RequesterSlack,
		Details:   fmt.Sprintf("Session started for request %s across %d account(s), expires at %s", requestID, len(req.AccountIDs), expiresAt.Format(time.RFC3339)),
		CreatedAt: now,
	}
	if err := s.audit.Create(opCtx, sessionAudit); err != nil {
		sentry.CaptureException(err)
		s.logger.Error("failed to create audit log", zap.Error(err))
	}

	s.logger.Info("request activated",
		zap.String("request_id", requestID),
		zap.Int("session_count", len(sessions)),
	)

	s.notifier.NotifySessionActivated(opCtx, req, sessions, actor)

	return sessions, nil
}

// RevokeSession revokes an active session by removing the permission set assignment
// and marking the session as revoked.
func (s *SessionService) RevokeSession(ctx context.Context, sessionID string, actor string) error {
	session, err := s.sessions.GetByID(ctx, sessionID)
	if err != nil {
		sentry.CaptureException(err)
		return fmt.Errorf("failed to get session: %w", err)
	}

	if session.RevokedAt != nil {
		return fmt.Errorf("this session has already been revoked")
	}

	// Authorize: only the requester, approver group members, or "system" may revoke.
	if err := s.authorizeRevoke(ctx, session, actor); err != nil {
		return err
	}

	// Call IAM provider to revoke permission set assignment.
	// ErrAssignmentNotFound means the assignment was already removed (e.g. by a
	// prior revocation of a duplicate session) — we still mark the session as
	// revoked and record it in the audit log.
	assignmentAlreadyDeleted := false
	if err := s.iam.RevokeAccess(ctx, iam.RevokeParams{
		PermissionSetARN: session.PermissionSetARN,
		PrincipalID:      session.PrincipalID,
		AccountID:        session.AccountID,
	}); err != nil {
		if s.isAssignmentAlreadyDeleted(err, sessionID, session.AccountID) {
			assignmentAlreadyDeleted = true
		} else {
			return fmt.Errorf("failed to revoke access: %w", err)
		}
	}

	if err := s.sessions.MarkRevoked(ctx, sessionID); err != nil {
		sentry.CaptureException(err)
		return fmt.Errorf("failed to mark session as revoked: %w", err)
	}

	if err := s.requests.UpdateStatus(ctx, session.RequestID, domain.RequestStatusRevoked); err != nil {
		sentry.CaptureException(err)
		return fmt.Errorf("failed to update request status: %w", err)
	}

	now := time.Now()
	sessionAudit := &domain.AuditLog{
		ID:        uuid.New().String(),
		RequestID: session.RequestID,
		Action:    domain.AuditActionSessionRevoked,
		Actor:     actor,
		Details:   fmt.Sprintf("Session %s revoked by %s", sessionID, actor),
		CreatedAt: now,
	}
	if err := s.audit.Create(ctx, sessionAudit); err != nil {
		sentry.CaptureException(err)
		s.logger.Error("failed to create audit log", zap.Error(err))
	}

	accessAudit := &domain.AuditLog{
		ID:        uuid.New().String(),
		RequestID: session.RequestID,
		Action:    domain.AuditActionRoleRevoked,
		Actor:     actor,
		Details:   roleRevokedDetail(session.PermissionSetARN, session.PrincipalID, session.AccountID, assignmentAlreadyDeleted),
		CreatedAt: now,
	}
	if err := s.audit.Create(ctx, accessAudit); err != nil {
		sentry.CaptureException(err)
		s.logger.Error("failed to create audit log", zap.Error(err))
	}

	s.logger.Info("session revoked",
		zap.String("session_id", sessionID),
		zap.String("request_id", session.RequestID),
		zap.String("actor", actor),
	)

	req, err := s.requests.GetByID(ctx, session.RequestID)
	if err == nil {
		s.notifier.NotifySessionRevoked(ctx, req, session, actor)
		if !s.hasActiveSession(ctx, session.RequestID) {
			s.notifier.NotifySessionEnded(ctx, req, actor)
		}
	}

	return nil
}

// WarnExpiring notifies the requester of every session that ends within
// domain.SessionExpiryWarning, once per expiry: an extended session is warned
// about again. Sessions no longer than the warning itself are skipped.
func (s *SessionService) WarnExpiring(ctx context.Context) error {
	active, err := s.sessions.ListActive(ctx)
	if err != nil {
		return fmt.Errorf("failed to list active sessions: %w", err)
	}
	now := time.Now()
	due := make(map[string][]domain.Session)
	for _, sess := range active {
		warnFrom := sess.ExpiresAt.Add(-domain.SessionExpiryWarning)
		if now.Before(warnFrom) || !now.Before(sess.ExpiresAt) || !sess.StartsAt.Before(warnFrom) {
			continue
		}
		if sess.ExpiryWarnedFor != nil && sess.ExpiryWarnedFor.Equal(sess.ExpiresAt) {
			continue
		}
		due[sess.RequestID] = append(due[sess.RequestID], sess)
	}
	for requestID, sessions := range due {
		req, err := s.requests.GetByID(ctx, requestID)
		if err != nil {
			s.logger.Error("failed to get request for expiry warning", zap.String("request_id", requestID), zap.Error(err))
			continue
		}
		ids := make([]string, len(sessions))
		for i, sess := range sessions {
			ids[i] = sess.ID
		}
		marked, err := s.sessions.MarkExpiryWarned(ctx, ids, sessions[0].ExpiresAt)
		if err != nil {
			s.logger.Error("failed to record expiry warning", zap.String("request_id", requestID), zap.Error(err))
			continue
		}
		if !marked {
			continue
		}
		s.notifier.NotifySessionExpiring(ctx, req, sessions[0].ExpiresAt)
	}
	return nil
}

func (s *SessionService) hasActiveSession(ctx context.Context, requestID string) bool {
	sessions, err := s.sessions.GetByRequestID(ctx, requestID)
	if err != nil {
		s.logger.Error("failed to list sessions of request", zap.String("request_id", requestID), zap.Error(err))
		return true
	}
	for _, sess := range sessions {
		if sess.RevokedAt == nil {
			return true
		}
	}
	return false
}

// CleanupExpired finds expired un-revoked sessions and revokes each one.
func (s *SessionService) CleanupExpired(ctx context.Context) error {
	expired, err := s.sessions.ListExpired(ctx)
	if err != nil {
		sentry.CaptureException(err)
		return fmt.Errorf("failed to list expired sessions: %w", err)
	}

	for _, session := range expired {
		if err := s.RevokeSession(ctx, session.ID, "system"); err != nil {
			s.logger.Error("failed to revoke expired session",
				zap.String("session_id", session.ID),
				zap.Error(err),
			)
			continue
		}
	}

	return nil
}

// GetSession returns a session by its ID.
func (s *SessionService) GetSession(ctx context.Context, id string) (*domain.Session, error) {
	return s.sessions.GetByID(ctx, id)
}

// GetSessionsByRequestID returns all sessions for a given request ID.
func (s *SessionService) GetSessionsByRequestID(ctx context.Context, requestID string) ([]domain.Session, error) {
	return s.sessions.GetByRequestID(ctx, requestID)
}

// RevokeRequestSessions revokes all active sessions for a request.
// It continues revoking even if individual sessions fail, collecting errors.
// Uses context.WithoutCancel so IAM calls complete even if the HTTP client disconnects.
func (s *SessionService) RevokeRequestSessions(ctx context.Context, requestID string, actor string, progressFn ProgressFunc) error {
	sessions, err := s.sessions.GetByRequestID(ctx, requestID)
	if err != nil {
		return fmt.Errorf("failed to get sessions for request: %w", err)
	}

	// Filter to only active (non-revoked) sessions
	var active []domain.Session
	for _, sess := range sessions {
		if sess.RevokedAt == nil {
			active = append(active, sess)
		}
	}

	if len(active) == 0 {
		return fmt.Errorf("no active sessions to revoke")
	}

	// Authorize using the first session (all sessions share the same request)
	if err := s.authorizeRevoke(ctx, &active[0], actor); err != nil {
		return err
	}

	// Use a non-cancelable context so IAM calls and DB writes both complete
	// even if the HTTP client disconnects.
	opCtx := context.WithoutCancel(ctx)
	var errs []string

	for i, sess := range active {
		if progressFn != nil {
			progressFn(i+1, len(active), sess.AccountID)
		}

		assignmentAlreadyDeleted := false
		if err := s.iam.RevokeAccess(opCtx, iam.RevokeParams{
			PermissionSetARN: sess.PermissionSetARN,
			PrincipalID:      sess.PrincipalID,
			AccountID:        sess.AccountID,
		}); err != nil {
			if s.isAssignmentAlreadyDeleted(err, sess.ID, sess.AccountID) {
				assignmentAlreadyDeleted = true
			} else {
				s.logger.Error("failed to revoke session in bulk revoke",
					zap.String("session_id", sess.ID),
					zap.Error(err),
				)
				errs = append(errs, fmt.Sprintf("account %s: %v", sess.AccountID, err))
				continue
			}
		}

		if err := s.sessions.MarkRevoked(opCtx, sess.ID); err != nil {
			sentry.CaptureException(err)
			s.logger.Error("failed to mark session revoked",
				zap.String("session_id", sess.ID), zap.Error(err))
			errs = append(errs, fmt.Sprintf("account %s: failed to persist revocation: %v", sess.AccountID, err))
			continue
		}

		now := time.Now()
		accessAudit := &domain.AuditLog{
			ID:        uuid.New().String(),
			RequestID: requestID,
			Action:    domain.AuditActionRoleRevoked,
			Actor:     actor,
			Details:   roleRevokedDetail(sess.PermissionSetARN, sess.PrincipalID, sess.AccountID, assignmentAlreadyDeleted),
			CreatedAt: now,
		}
		if err := s.audit.Create(opCtx, accessAudit); err != nil {
			sentry.CaptureException(err)
			s.logger.Error("failed to create audit log", zap.Error(err))
		}
	}

	// Only update request status and send notifications if all revocations succeeded.
	if len(errs) > 0 {
		return fmt.Errorf("some sessions failed to revoke: %s", strings.Join(errs, "; "))
	}

	if err := s.requests.UpdateStatus(opCtx, requestID, domain.RequestStatusRevoked); err != nil {
		sentry.CaptureException(err)
		return fmt.Errorf("failed to update request status: %w", err)
	}

	sessionAudit := &domain.AuditLog{
		ID:        uuid.New().String(),
		RequestID: requestID,
		Action:    domain.AuditActionSessionRevoked,
		Actor:     actor,
		Details:   fmt.Sprintf("All sessions revoked for request %s by %s", requestID, actor),
		CreatedAt: time.Now(),
	}
	if err := s.audit.Create(opCtx, sessionAudit); err != nil {
		sentry.CaptureException(err)
		s.logger.Error("failed to create audit log", zap.Error(err))
	}

	req, err := s.requests.GetByID(opCtx, requestID)
	if err == nil {
		s.notifier.NotifySessionRevoked(opCtx, req, &active[0], actor)
		s.notifier.NotifySessionEnded(opCtx, req, actor)
	}

	return nil
}

// authorizeRevoke checks whether the actor is allowed to revoke the given session.
// Allowed actors: "system" (scheduler), the original requester, or a member of any approver group.
func (s *SessionService) authorizeRevoke(ctx context.Context, session *domain.Session, actor string) error {
	if actor == "system" {
		return nil
	}

	req, err := s.requests.GetByID(ctx, session.RequestID)
	if err != nil {
		sentry.CaptureException(err)
		return fmt.Errorf("failed to get request for authorization: %w", err)
	}

	if strings.EqualFold(actor, req.RequesterEmail) {
		return nil
	}

	policy, err := s.findPolicy(req.PolicyName)
	if err != nil {
		return fmt.Errorf("failed to find policy for authorization: %w", err)
	}

	for _, u := range policy.Approval.Users {
		if strings.EqualFold(actor, u) {
			return nil
		}
	}

	for _, group := range policy.Approval.Groups {
		isMember, err := s.cache.IsGroupMember(ctx, actor, group)
		if err != nil {
			sentry.CaptureException(err)
			s.logger.Warn("failed to check group membership during revoke authorization",
				zap.String("actor", actor),
				zap.String("group", group),
				zap.Error(err),
			)
			continue
		}
		if isMember {
			return nil
		}
	}

	return fmt.Errorf("you are not allowed to revoke this session")
}

// isAssignmentAlreadyDeleted checks whether the error from RevokeAccess indicates
// the assignment was already removed in AWS. Returns true if so, logging a warning.
// For other errors it captures to Sentry and returns false.
func (s *SessionService) isAssignmentAlreadyDeleted(err error, sessionID, accountID string) bool {
	if errors.Is(err, iam.ErrAssignmentNotFound) {
		s.logger.Warn("permission set assignment already deleted, marking session as revoked",
			zap.String("session_id", sessionID),
			zap.String("account_id", accountID),
		)
		return true
	}
	sentry.CaptureException(err)
	return false
}

// roleRevokedDetail returns the audit detail string for a role revocation.
func roleRevokedDetail(permissionSetARN, principalID, accountID string, alreadyDeleted bool) string {
	if alreadyDeleted {
		return fmt.Sprintf("Permission set %s was already removed from user %s on account %s (assignment not found in AWS)", permissionSetARN, principalID, accountID)
	}
	return fmt.Sprintf("Permission set %s removed from user %s on account %s", permissionSetARN, principalID, accountID)
}

// findPolicy looks up a policy by name in the loaded policy configuration.
func (s *SessionService) findPolicy(name string) (*domain.Policy, error) {
	for i := range s.policies.Policies {
		if s.policies.Policies[i].Name == name {
			return &s.policies.Policies[i], nil
		}
	}
	return nil, fmt.Errorf("policy %q not found", name)
}
