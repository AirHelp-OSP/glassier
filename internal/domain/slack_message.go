package domain

// SlackMessage references a Slack message posted about a request or extension,
// so it can be updated as the subject changes state.
type SlackMessage struct {
	SubjectID string
	ChannelID string
	MessageTS string
}
