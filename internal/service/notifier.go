package service

import (
	"context"
	"time"

	"glassier/internal/domain"
)

// Notifier sends notifications about request lifecycle events.
type Notifier interface {
	NotifyRequestCreated(ctx context.Context, req *domain.Request)
	NotifyRequestDecided(ctx context.Context, req *domain.Request)
	// NotifySessionActivated fires when approver's approval starts the sessions.
	NotifySessionActivated(ctx context.Context, req *domain.Request, sessions []*domain.Session, approver string)
	NotifySessionRevoked(ctx context.Context, req *domain.Request, session *domain.Session, actor string)
	// NotifySessionExpiring fires once a session of the request is about to end.
	NotifySessionExpiring(ctx context.Context, req *domain.Request, expiresAt time.Time)
	// NotifySessionEnded fires once no session of the request is active any more.
	NotifySessionEnded(ctx context.Context, req *domain.Request, actor string)
	NotifyExtensionRequested(ctx context.Context, req *domain.Request, ext *domain.Extension)
	NotifyExtensionDecided(ctx context.Context, req *domain.Request, ext *domain.Extension, sessions []*domain.Session)
}

// NoopNotifier is a no-op implementation of Notifier used when no notification
// backend is configured.
type NoopNotifier struct{}

func (n *NoopNotifier) NotifyRequestCreated(ctx context.Context, req *domain.Request) {}
func (n *NoopNotifier) NotifyRequestDecided(ctx context.Context, req *domain.Request) {}
func (n *NoopNotifier) NotifySessionActivated(ctx context.Context, req *domain.Request, sessions []*domain.Session, approver string) {
}
func (n *NoopNotifier) NotifySessionRevoked(ctx context.Context, req *domain.Request, session *domain.Session, actor string) {
}
func (n *NoopNotifier) NotifySessionExpiring(ctx context.Context, req *domain.Request, expiresAt time.Time) {
}
func (n *NoopNotifier) NotifySessionEnded(ctx context.Context, req *domain.Request, actor string) {}
func (n *NoopNotifier) NotifyExtensionRequested(ctx context.Context, req *domain.Request, ext *domain.Extension) {
}
func (n *NoopNotifier) NotifyExtensionDecided(ctx context.Context, req *domain.Request, ext *domain.Extension, sessions []*domain.Session) {
}
