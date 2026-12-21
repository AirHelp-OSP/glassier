package domain

import "time"

// DirectAssignment represents a user who has a permission set assigned directly
// (PrincipalType=USER) rather than via an SSO group (PrincipalType=GROUP).
type DirectAssignment struct {
	UserID            string
	UserDisplayName   string
	UserEmail         string
	PermissionSetARN  string
	PermissionSetName string
	AccountID         string
	AccountName       string
}

// AuditProgress reports the current state of an in-progress audit scan.
type AuditProgress struct {
	Phase   string // "scanning", "complete", "error"
	Current int
	Total   int
	Message string
	Percent int // 0-100
}

// AuditResult holds the final output of an audit scan.
type AuditResult struct {
	Assignments []DirectAssignment
	TotalUsers  int
	ScannedAt   string
}

// AuditScanResult holds a persisted audit scan with its assignments.
type AuditScanResult struct {
	ID               int64
	ScannedAt        time.Time
	TotalUsers       int
	TotalAssignments int
	Assignments      []DirectAssignment
}

// ScannedAtTime parses the ScannedAt RFC3339 string to time.Time.
// Returns zero time if parsing fails.
func (r *AuditResult) ScannedAtTime() time.Time {
	t, err := time.Parse(time.RFC3339, r.ScannedAt)
	if err != nil {
		return time.Time{}
	}
	return t
}
