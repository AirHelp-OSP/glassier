package repository

import (
	"context"
	"time"

	"glassier/internal/domain"
)

// RequestFilter narrows a paged request listing. When RequesterEmail or
// PolicyNames are set, a request matches if it belongs to either.
type RequestFilter struct {
	RequesterEmail string
	PolicyNames    []string
	Status         string
	Query          string
}

type RequestRepository interface {
	Create(ctx context.Context, req *domain.Request) error
	GetByID(ctx context.Context, id string) (*domain.Request, error)
	UpdateStatus(ctx context.Context, id string, status domain.RequestStatus) error
	ListByStatus(ctx context.Context, status domain.RequestStatus) ([]domain.Request, error)
	ListAll(ctx context.Context) ([]domain.Request, error)
	ListByRequesterEmail(ctx context.Context, email string) ([]domain.Request, error)
	ListPage(ctx context.Context, filter RequestFilter, limit, offset int) ([]domain.Request, int, error)
}

type SessionRepository interface {
	Create(ctx context.Context, session *domain.Session) error
	GetByID(ctx context.Context, id string) (*domain.Session, error)
	GetByRequestID(ctx context.Context, requestID string) ([]domain.Session, error)
	ListActive(ctx context.Context) ([]domain.Session, error)
	ListActiveSince(ctx context.Context, since time.Time) ([]domain.Session, error)
	ListExpired(ctx context.Context) ([]domain.Session, error)
	MarkRevoked(ctx context.Context, id string) error
	// MarkExpiryWarned records that the requester is being warned about the given
	// expiry, on the sessions that are still active and still expire then. It
	// reports whether any session was marked.
	MarkExpiryWarned(ctx context.Context, ids []string, expiresAt time.Time) (bool, error)
}

// ExpiryChange moves a session's expiry, only if it still expires at From.
type ExpiryChange struct {
	From, To time.Time
}

type ExtensionRepository interface {
	Create(ctx context.Context, ext *domain.Extension) error
	GetByID(ctx context.Context, id string) (*domain.Extension, error)
	// GetPendingByRequestID returns the pending extension of a request, or nil if there is none.
	GetPendingByRequestID(ctx context.Context, requestID string) (*domain.Extension, error)
	Deny(ctx context.Context, id string, decidedBy string) error
	// Approve marks a pending extension approved and moves the given sessions
	// from one expiry to the next in one transaction, failing if the extension
	// was decided or a session ended or moved meanwhile.
	Approve(ctx context.Context, id string, decidedBy string, expiries map[string]ExpiryChange) error
}

type SlackMessageRepository interface {
	Add(ctx context.Context, msg domain.SlackMessage) error
	ListBySubject(ctx context.Context, subjectID string) ([]domain.SlackMessage, error)
}

type NotificationPreferenceRepository interface {
	// Get returns the events the user opted into; a user who never saved any has none.
	Get(ctx context.Context, email string) (domain.NotificationPreferences, error)
	Save(ctx context.Context, email string, prefs domain.NotificationPreferences) error
	// ListSubscribers returns the lower-cased emails of the users who opted into event.
	ListSubscribers(ctx context.Context, event domain.NotificationEvent) ([]string, error)
}

type AuditLogRepository interface {
	Create(ctx context.Context, log *domain.AuditLog) error
	ListByRequestID(ctx context.Context, requestID string) ([]domain.AuditLog, error)
	ListAll(ctx context.Context) ([]domain.AuditLog, error)
}

type AuditScanRepository interface {
	SaveResult(ctx context.Context, result *domain.AuditScanResult) error
	GetLatest(ctx context.Context) (*domain.AuditScanResult, error)
}
