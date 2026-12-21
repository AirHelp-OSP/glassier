package slack

import (
	"context"
	"fmt"
	"strings"
	"time"

	slackapi "github.com/slack-go/slack"
	"glassier/internal/domain"
	"go.uber.org/zap"
)

// NotifyRequestCreated DMs the approvers of a request that needs someone else's
// approval, or the requester when they may approve it themselves, if they opted in.
func (b *Bot) NotifyRequestCreated(ctx context.Context, req *domain.Request) {
	policy := b.findPolicy(req.PolicyName)
	if policy == nil {
		return
	}
	r := *req
	b.inBackground(ctx, func(ctx context.Context) {
		var recipients []string
		if !policy.Approval.Self {
			recipients = b.subscribedApprovers(ctx, policy, r.RequesterEmail, domain.NotifyTeamApprovalNeeded)
		} else if b.preferencesOf(ctx, r.RequesterEmail)[domain.NotifyMyRequestPending] {
			recipients = []string{r.RequesterEmail}
		}
		text := fmt.Sprintf("%s requests %s access via policy %s", r.RequesterEmail, r.PermissionSetName, r.PolicyName)
		blocks := b.buildRequestBlocks(&r, nil, "")
		for _, email := range recipients {
			b.sendDM(ctx, email, r.ID, text, blocks)
		}
	})
}

// NotifyRequestDecided updates the request's DMs after a denial or expiry.
func (b *Bot) NotifyRequestDecided(ctx context.Context, req *domain.Request) {
	b.updateMessages(ctx, req.ID, b.buildRequestBlocks(req, nil, ""))
}

// NotifySessionActivated updates the request's DMs and tells the requester and
// their team that the session started. Approval starts the session right away,
// so a requester who opted into both events gets one DM.
func (b *Bot) NotifySessionActivated(ctx context.Context, req *domain.Request, sessions []*domain.Session, approver string) {
	blocks := b.buildRequestBlocks(req, sessions, "")
	b.updateMessages(ctx, req.ID, blocks)
	policy := b.findPolicy(req.PolicyName)
	if policy == nil {
		return
	}
	prefs := b.preferencesOf(ctx, req.RequesterEmail)
	switch {
	case !strings.EqualFold(approver, req.RequesterEmail) && prefs[domain.NotifyMyRequestApproved]:
		text := fmt.Sprintf("Your %s request was approved by %s and your session has started", req.PolicyName, approver)
		approved := slackapi.NewSectionBlock(slackapi.NewTextBlockObject("mrkdwn", ":white_check_mark: "+text, false, false), nil, nil)
		b.sendDM(ctx, req.RequesterEmail, req.ID, text, append([]slackapi.Block{approved}, blocks...))
	case prefs[domain.NotifyMySessionStarted]:
		b.sendDM(ctx, req.RequesterEmail, req.ID, fmt.Sprintf("Your %s session has started", req.PolicyName), blocks)
	}
	b.notifyTeam(ctx, policy, req, domain.NotifyTeamSessionStarted,
		fmt.Sprintf(":unlock: %s started a *%s* session.", req.RequesterEmail, req.PolicyName))
}

// NotifySessionRevoked updates the request's DMs to show the revocation.
func (b *Bot) NotifySessionRevoked(ctx context.Context, req *domain.Request, session *domain.Session, actor string) {
	b.updateMessages(ctx, req.ID, b.buildRequestBlocks(req, []*domain.Session{session}, actor))
}

// NotifySessionExpiring warns the requester that their access is about to end.
func (b *Bot) NotifySessionExpiring(ctx context.Context, req *domain.Request, expiresAt time.Time) {
	if !b.preferencesOf(ctx, req.RequesterEmail)[domain.NotifyMySessionExpiring] {
		return
	}
	b.sendText(ctx, req.RequesterEmail, req.ID,
		fmt.Sprintf(":hourglass_flowing_sand: Your *%s* session ends at %s.", req.PolicyName, expiresAt.Format(time.RFC3339)))
}

// NotifySessionEnded tells the requester and their team that the access is gone.
func (b *Bot) NotifySessionEnded(ctx context.Context, req *domain.Request, actor string) {
	mine := fmt.Sprintf(":lock: Your *%s* session has ended.", req.PolicyName)
	team := fmt.Sprintf(":lock: The *%s* session of %s has ended.", req.PolicyName, req.RequesterEmail)
	if actor != "system" {
		mine = fmt.Sprintf(":lock: Your *%s* session was revoked by %s.", req.PolicyName, actor)
		team = fmt.Sprintf(":lock: The *%s* session of %s was revoked by %s.", req.PolicyName, req.RequesterEmail, actor)
	}
	if b.preferencesOf(ctx, req.RequesterEmail)[domain.NotifyMySessionEnded] {
		b.sendText(ctx, req.RequesterEmail, req.ID, mine)
	}
	if policy := b.findPolicy(req.PolicyName); policy != nil {
		b.notifyTeam(ctx, policy, req, domain.NotifyTeamSessionEnded, team)
	}
}

// notifyTeam DMs text to the policy's approvers who opted into event.
func (b *Bot) notifyTeam(ctx context.Context, policy *domain.Policy, req *domain.Request, event domain.NotificationEvent, text string) {
	r := *req
	b.inBackground(ctx, func(ctx context.Context) {
		for _, email := range b.subscribedApprovers(ctx, policy, r.RequesterEmail, event) {
			b.sendText(ctx, email, r.ID, text)
		}
	})
}

// sendText DMs a one-line message that links to the request and is never updated.
func (b *Bot) sendText(ctx context.Context, email, requestID, text string) {
	if link := b.requestURL(requestID); link != "" {
		text += fmt.Sprintf(" <%s|View request>", link)
	}
	b.sendDM(ctx, email, "", text, []slackapi.Block{
		slackapi.NewSectionBlock(slackapi.NewTextBlockObject("mrkdwn", text, false, false), nil, nil),
	})
}

func (b *Bot) preferencesOf(ctx context.Context, email string) domain.NotificationPreferences {
	prefs, err := b.preferences.Get(ctx, email)
	if err != nil {
		b.logger.Error("failed to load notification preferences", zap.String("email", email), zap.Error(err))
		return nil
	}
	return prefs
}

// subscribedApprovers lists the policy's approvers who opted into event. The
// approver groups are only looked up when somebody opted in at all.
func (b *Bot) subscribedApprovers(ctx context.Context, policy *domain.Policy, requesterEmail string, event domain.NotificationEvent) []string {
	subscribers, err := b.preferences.ListSubscribers(ctx, event)
	if err != nil {
		b.logger.Error("failed to list notification subscribers", zap.String("event", string(event)), zap.Error(err))
		return nil
	}
	if len(subscribers) == 0 {
		return nil
	}
	opted := make(map[string]bool, len(subscribers))
	for _, email := range subscribers {
		opted[email] = true
	}
	var out []string
	for _, email := range b.approverEmails(ctx, policy, requesterEmail) {
		if opted[strings.ToLower(email)] {
			out = append(out, email)
		}
	}
	return out
}

// NotifyExtensionRequested DMs the approvers of a pending extension who opted in.
func (b *Bot) NotifyExtensionRequested(ctx context.Context, req *domain.Request, ext *domain.Extension) {
	policy := b.findPolicy(req.PolicyName)
	if policy == nil {
		return
	}
	r, e := *req, *ext
	b.inBackground(ctx, func(ctx context.Context) {
		text := fmt.Sprintf("%s asks to extend their %s session by %s", r.RequesterEmail, r.PolicyName, e.Duration)
		blocks := b.buildExtensionBlocks(&r, &e, nil)
		for _, email := range b.subscribedApprovers(ctx, policy, r.RequesterEmail, domain.NotifyTeamExtensionNeeded) {
			b.sendDM(ctx, email, e.ID, text, blocks)
		}
	})
}

// inBackground runs a DM fan-out outside the caller, which may be a Slack
// submission that has to be acknowledged within three seconds.
func (b *Bot) inBackground(ctx context.Context, fn func(context.Context)) {
	b.background.Add(1)
	go func() {
		defer b.background.Done()
		fn(context.WithoutCancel(ctx))
	}()
}

// Drain waits for in-flight background notifications, or until ctx is done.
func (b *Bot) Drain(ctx context.Context) error {
	done := make(chan struct{})
	go func() {
		b.background.Wait()
		close(done)
	}()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// NotifyExtensionDecided updates the extension's DMs and, once applied, the
// request's DMs with the new expiry.
func (b *Bot) NotifyExtensionDecided(ctx context.Context, req *domain.Request, ext *domain.Extension, sessions []*domain.Session) {
	r, e := *req, *ext
	ss := make([]*domain.Session, len(sessions))
	for i, sess := range sessions {
		sc := *sess
		ss[i] = &sc
	}
	b.inBackground(ctx, func(ctx context.Context) {
		b.updateMessages(ctx, e.ID, b.buildExtensionBlocks(&r, &e, ss))
		if e.Status == domain.ExtensionStatusApproved {
			b.updateMessages(ctx, r.ID, b.buildRequestBlocks(&r, ss, ""))
		}
	})
}

func (b *Bot) findPolicy(name string) *domain.Policy {
	if b.policies == nil {
		return nil
	}
	for i := range b.policies.Policies {
		if b.policies.Policies[i].Name == name {
			return &b.policies.Policies[i]
		}
	}
	return nil
}

// approverEmails lists the policy's approver users and approver group members,
// without the requester.
func (b *Bot) approverEmails(ctx context.Context, policy *domain.Policy, requesterEmail string) []string {
	seen := map[string]bool{strings.ToLower(requesterEmail): true}
	var emails []string
	add := func(email string) {
		key := strings.ToLower(email)
		if email == "" || seen[key] {
			return
		}
		seen[key] = true
		emails = append(emails, email)
	}
	for _, u := range policy.Approval.Users {
		add(u)
	}
	for _, group := range policy.Approval.Groups {
		members, err := b.groupMembers.ListGroupMemberEmails(ctx, group)
		if err != nil {
			b.logger.Error("failed to list approver group members", zap.String("group", group), zap.Error(err))
			continue
		}
		for _, m := range members {
			add(m)
		}
	}
	return emails
}

// sendDM posts a direct message to the Slack user with the given email. With a
// subject ID, the message is recorded so later updates of the subject reach it.
func (b *Bot) sendDM(ctx context.Context, email, subjectID, text string, blocks []slackapi.Block) {
	user, err := b.messenger.GetUserByEmail(email)
	if err != nil {
		b.logger.Warn("no Slack user for email; skipping DM", zap.String("email", email), zap.Error(err))
		return
	}
	channelID, ts, err := b.messenger.PostMessage(user.ID, slackapi.MsgOptionText(text, false), slackapi.MsgOptionBlocks(blocks...))
	if err != nil {
		b.logger.Error("failed to send Slack DM", zap.String("email", email), zap.Error(err))
		return
	}
	if subjectID == "" {
		return
	}
	msg := domain.SlackMessage{SubjectID: subjectID, ChannelID: channelID, MessageTS: ts}
	if err := b.slackMessages.Add(ctx, msg); err != nil {
		b.logger.Error("failed to save Slack message reference", zap.String("subject_id", subjectID), zap.Error(err))
	}
}

func (b *Bot) updateMessages(ctx context.Context, subjectID string, blocks []slackapi.Block) {
	msgs, err := b.slackMessages.ListBySubject(ctx, subjectID)
	if err != nil {
		b.logger.Error("failed to load Slack message references", zap.String("subject_id", subjectID), zap.Error(err))
		return
	}
	for _, m := range msgs {
		//nolint:dogsled // UpdateMessage returns (channel, timestamp, text, error)
		_, _, _, err := b.messenger.UpdateMessage(m.ChannelID, m.MessageTS, slackapi.MsgOptionBlocks(blocks...))
		if err != nil {
			b.logger.Error("failed to update Slack message", zap.String("subject_id", subjectID), zap.String("channel", m.ChannelID), zap.Error(err))
		}
	}
}
