package repository

import (
	"strings"
	"time"

	"github.com/uptrace/bun"
	"glassier/internal/domain"
)

type RequestModel struct {
	bun.BaseModel `bun:"table:requests"`

	ID                  string    `bun:"id,pk"`
	PolicyName          string    `bun:"policy_name,notnull"`
	PermissionSetARN    string    `bun:"permission_set_arn,notnull"`
	PermissionSetName   string    `bun:"permission_set_name,notnull"`
	AccountIDs          string    `bun:"account_ids,notnull"`
	RequesterSlack      string    `bun:"requester_slack,notnull"`
	RequesterEmail      string    `bun:"requester_email,notnull"`
	RequestedDurationNs int64     `bun:"requested_duration_ns,notnull"`
	Status              string    `bun:"status,notnull"`
	Reason              string    `bun:"reason,notnull"`
	CreatedAt           time.Time `bun:"created_at,notnull"`
	UpdatedAt           time.Time `bun:"updated_at,notnull"`
}

func (m *RequestModel) toDomain() *domain.Request {
	var accountIDs []string
	if m.AccountIDs != "" {
		accountIDs = strings.Split(m.AccountIDs, ",")
	} else {
		accountIDs = []string{}
	}
	return &domain.Request{
		ID:                m.ID,
		PolicyName:        m.PolicyName,
		PermissionSetARN:  m.PermissionSetARN,
		PermissionSetName: m.PermissionSetName,
		AccountIDs:        accountIDs,
		RequesterSlack:    m.RequesterSlack,
		RequesterEmail:    m.RequesterEmail,
		RequestedDuration: time.Duration(m.RequestedDurationNs),
		Status:            domain.RequestStatus(m.Status),
		Reason:            m.Reason,
		CreatedAt:         m.CreatedAt,
		UpdatedAt:         m.UpdatedAt,
	}
}

func toRequestModel(req *domain.Request) *RequestModel {
	return &RequestModel{
		ID:                  req.ID,
		PolicyName:          req.PolicyName,
		PermissionSetARN:    req.PermissionSetARN,
		PermissionSetName:   req.PermissionSetName,
		AccountIDs:          strings.Join(req.AccountIDs, ","),
		RequesterSlack:      req.RequesterSlack,
		RequesterEmail:      req.RequesterEmail,
		RequestedDurationNs: int64(req.RequestedDuration),
		Status:              string(req.Status),
		Reason:              req.Reason,
		CreatedAt:           req.CreatedAt,
		UpdatedAt:           req.UpdatedAt,
	}
}

type SessionModel struct {
	bun.BaseModel `bun:"table:sessions"`

	ID               string     `bun:"id,pk"`
	RequestID        string     `bun:"request_id,notnull"`
	PermissionSetARN string     `bun:"permission_set_arn,notnull"`
	AccountID        string     `bun:"account_id,notnull"`
	PrincipalID      string     `bun:"principal_id,notnull"`
	StartsAt         time.Time  `bun:"starts_at,notnull"`
	ExpiresAt        time.Time  `bun:"expires_at,notnull"`
	RevokedAt        *time.Time `bun:"revoked_at"`
	ExpiryWarnedFor  *time.Time `bun:"expiry_warned_for"`
}

func (m *SessionModel) toDomain() *domain.Session {
	return &domain.Session{
		ID:               m.ID,
		RequestID:        m.RequestID,
		PermissionSetARN: m.PermissionSetARN,
		AccountID:        m.AccountID,
		PrincipalID:      m.PrincipalID,
		StartsAt:         m.StartsAt,
		ExpiresAt:        m.ExpiresAt,
		RevokedAt:        m.RevokedAt,
		ExpiryWarnedFor:  m.ExpiryWarnedFor,
	}
}

func toSessionModel(s *domain.Session) *SessionModel {
	return &SessionModel{
		ID:               s.ID,
		RequestID:        s.RequestID,
		PermissionSetARN: s.PermissionSetARN,
		AccountID:        s.AccountID,
		PrincipalID:      s.PrincipalID,
		StartsAt:         s.StartsAt,
		ExpiresAt:        s.ExpiresAt,
		RevokedAt:        s.RevokedAt,
		ExpiryWarnedFor:  s.ExpiryWarnedFor,
	}
}

type AuditLogModel struct {
	bun.BaseModel `bun:"table:audit_logs"`

	ID        string    `bun:"id,pk"`
	RequestID string    `bun:"request_id,notnull"`
	Action    string    `bun:"action,notnull"`
	Actor     string    `bun:"actor,notnull"`
	Details   string    `bun:"details,notnull"`
	CreatedAt time.Time `bun:"created_at,notnull"`
}

func (m *AuditLogModel) toDomain() *domain.AuditLog {
	return &domain.AuditLog{
		ID:        m.ID,
		RequestID: m.RequestID,
		Action:    domain.AuditAction(m.Action),
		Actor:     m.Actor,
		Details:   m.Details,
		CreatedAt: m.CreatedAt,
	}
}

func toAuditLogModel(log *domain.AuditLog) *AuditLogModel {
	return &AuditLogModel{
		ID:        log.ID,
		RequestID: log.RequestID,
		Action:    string(log.Action),
		Actor:     log.Actor,
		Details:   log.Details,
		CreatedAt: log.CreatedAt,
	}
}

type AuditScanResultModel struct {
	bun.BaseModel `bun:"table:audit_scan_results"`

	ID               int64     `bun:"id,pk,autoincrement"`
	ScannedAt        time.Time `bun:"scanned_at,notnull"`
	TotalUsers       int       `bun:"total_users,notnull"`
	TotalAssignments int       `bun:"total_assignments,notnull"`
}

func (m *AuditScanResultModel) toDomain(assignments []domain.DirectAssignment) *domain.AuditScanResult {
	return &domain.AuditScanResult{
		ID:               m.ID,
		ScannedAt:        m.ScannedAt,
		TotalUsers:       m.TotalUsers,
		TotalAssignments: m.TotalAssignments,
		Assignments:      assignments,
	}
}

type AuditScanAssignmentModel struct {
	bun.BaseModel `bun:"table:audit_scan_assignments"`

	ID                int64  `bun:"id,pk,autoincrement"`
	ScanResultID      int64  `bun:"scan_result_id,notnull"`
	UserID            string `bun:"user_id,notnull"`
	UserDisplayName   string `bun:"user_display_name,notnull"`
	UserEmail         string `bun:"user_email,notnull"`
	PermissionSetARN  string `bun:"permission_set_arn,notnull"`
	PermissionSetName string `bun:"permission_set_name,notnull"`
	AccountID         string `bun:"account_id,notnull"`
	AccountName       string `bun:"account_name,notnull,default:''"`
}

func (m *AuditScanAssignmentModel) toDomain() domain.DirectAssignment {
	return domain.DirectAssignment{
		UserID:            m.UserID,
		UserDisplayName:   m.UserDisplayName,
		UserEmail:         m.UserEmail,
		PermissionSetARN:  m.PermissionSetARN,
		PermissionSetName: m.PermissionSetName,
		AccountID:         m.AccountID,
		AccountName:       m.AccountName,
	}
}

type ExtensionModel struct {
	bun.BaseModel `bun:"table:session_extensions"`

	ID             string    `bun:"id,pk"`
	RequestID      string    `bun:"request_id,notnull"`
	RequesterEmail string    `bun:"requester_email,notnull"`
	DurationNs     int64     `bun:"duration_ns,notnull"`
	Status         string    `bun:"status,notnull"`
	DecidedBy      string    `bun:"decided_by,notnull"`
	CreatedAt      time.Time `bun:"created_at,notnull"`
	UpdatedAt      time.Time `bun:"updated_at,notnull"`
}

func (m *ExtensionModel) toDomain() *domain.Extension {
	return &domain.Extension{
		ID:             m.ID,
		RequestID:      m.RequestID,
		RequesterEmail: m.RequesterEmail,
		Duration:       time.Duration(m.DurationNs),
		Status:         domain.ExtensionStatus(m.Status),
		DecidedBy:      m.DecidedBy,
		CreatedAt:      m.CreatedAt,
		UpdatedAt:      m.UpdatedAt,
	}
}

func toExtensionModel(e *domain.Extension) *ExtensionModel {
	return &ExtensionModel{
		ID:             e.ID,
		RequestID:      e.RequestID,
		RequesterEmail: e.RequesterEmail,
		DurationNs:     int64(e.Duration),
		Status:         string(e.Status),
		DecidedBy:      e.DecidedBy,
		CreatedAt:      e.CreatedAt,
		UpdatedAt:      e.UpdatedAt,
	}
}
