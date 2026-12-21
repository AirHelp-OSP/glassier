package domain

import "time"

type ExtensionStatus string

const (
	ExtensionStatusPending  ExtensionStatus = "pending"
	ExtensionStatusApproved ExtensionStatus = "approved"
	ExtensionStatusDenied   ExtensionStatus = "denied"
)

// Extension is a request to lengthen the active sessions of a request.
type Extension struct {
	ID             string
	RequestID      string
	RequesterEmail string
	Duration       time.Duration
	Status         ExtensionStatus
	DecidedBy      string
	CreatedAt      time.Time
	UpdatedAt      time.Time
}
