package domain

import "time"

type AuditAction string

const (
	AuditActionRequestCreated     AuditAction = "request_created"
	AuditActionRequestApproved    AuditAction = "request_approved"
	AuditActionRequestDenied      AuditAction = "request_denied"
	AuditActionRequestExpired     AuditAction = "request_expired"
	AuditActionSessionStarted     AuditAction = "session_started"
	AuditActionSessionExpired     AuditAction = "session_expired"
	AuditActionSessionRevoked     AuditAction = "session_revoked"
	AuditActionRoleCreated        AuditAction = "role_created"
	AuditActionRoleRevoked        AuditAction = "role_revoked"
	AuditActionExtensionRequested AuditAction = "extension_requested"
	AuditActionExtensionApproved  AuditAction = "extension_approved"
	AuditActionExtensionDenied    AuditAction = "extension_denied"
)

type AuditLog struct {
	ID        string
	RequestID string
	Action    AuditAction
	Actor     string
	Details   string
	CreatedAt time.Time
}
