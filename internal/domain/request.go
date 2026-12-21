package domain

import "time"

type RequestStatus string

const (
	RequestStatusPending RequestStatus = "pending"
	RequestStatusDenied  RequestStatus = "denied"
	RequestStatusActive  RequestStatus = "active"
	RequestStatusExpired RequestStatus = "expired"
	RequestStatusRevoked RequestStatus = "revoked"
)

type Request struct {
	ID                string
	PolicyName        string
	PermissionSetARN  string
	PermissionSetName string
	AccountIDs        []string
	RequesterSlack    string
	RequesterEmail    string
	RequestedDuration time.Duration
	Status            RequestStatus
	Reason            string
	CreatedAt         time.Time
	UpdatedAt         time.Time
}
