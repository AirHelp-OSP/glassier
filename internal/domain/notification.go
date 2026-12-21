package domain

import "time"

// NotificationEvent is something a user can choose to be notified about.
type NotificationEvent string

const (
	NotifyMyRequestPending  NotificationEvent = "my_request_pending"
	NotifyMyRequestApproved NotificationEvent = "my_request_approved"
	NotifyMySessionStarted  NotificationEvent = "my_session_started"
	NotifyMySessionExpiring NotificationEvent = "my_session_expiring"
	NotifyMySessionEnded    NotificationEvent = "my_session_ended"

	NotifyTeamApprovalNeeded  NotificationEvent = "team_approval_needed"
	NotifyTeamExtensionNeeded NotificationEvent = "team_extension_needed"
	NotifyTeamSessionStarted  NotificationEvent = "team_session_started"
	NotifyTeamSessionEnded    NotificationEvent = "team_session_ended"
)

// SessionExpiryWarning is how long before a session ends its requester is warned.
const SessionExpiryWarning = 15 * time.Minute

// PersonalNotificationEvents are about the user's own requests and sessions.
var PersonalNotificationEvents = []NotificationEvent{
	NotifyMyRequestApproved,
	NotifyMySessionStarted,
	NotifyMySessionExpiring,
	NotifyMySessionEnded,
	NotifyMyRequestPending,
}

// TeamNotificationEvents are about requests the user can approve.
var TeamNotificationEvents = []NotificationEvent{
	NotifyTeamApprovalNeeded,
	NotifyTeamExtensionNeeded,
	NotifyTeamSessionStarted,
	NotifyTeamSessionEnded,
}

// NotificationPreferences holds the events a user opted into. Every event is
// off until the user turns it on.
type NotificationPreferences map[NotificationEvent]bool
