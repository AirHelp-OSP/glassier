package domain

import "time"

type Session struct {
	ID               string
	RequestID        string
	PermissionSetARN string
	AccountID        string
	PrincipalID      string
	StartsAt         time.Time
	ExpiresAt        time.Time
	RevokedAt        *time.Time
	// ExpiryWarnedFor is the expiry the requester was last warned about.
	ExpiryWarnedFor *time.Time
}
