package slack

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	slackapi "github.com/slack-go/slack"
	"glassier/internal/domain"
	"go.uber.org/zap"
)

// getAuthorizedPolicies returns policies the user is authorized to request.
func (b *Bot) getAuthorizedPolicies(ctx context.Context, userEmail string) []domain.Policy {
	return b.policySvc.GetAuthorizedPolicies(ctx, userEmail)
}

// buildPolicySelectModal creates the step 1 modal for policy selection.
func (b *Bot) buildPolicySelectModal(policies []domain.Policy, userEmail string) slackapi.ModalViewRequest {
	options := make([]*slackapi.OptionBlockObject, len(policies))
	for i, p := range policies {
		desc := slackapi.NewTextBlockObject("plain_text", truncateText(p.Description, 75), false, false)
		options[i] = slackapi.NewOptionBlockObject(
			p.Name,
			slackapi.NewTextBlockObject("plain_text", p.Name, false, false),
			desc,
		)
	}

	policySelect := slackapi.NewOptionsSelectBlockElement(
		"static_select",
		slackapi.NewTextBlockObject("plain_text", "Select a policy", false, false),
		"policy_select",
		options...,
	)
	policyBlock := slackapi.NewInputBlock("policy_block",
		slackapi.NewTextBlockObject("plain_text", "Policy", false, false),
		nil,
		policySelect,
	)

	return slackapi.ModalViewRequest{
		Type:            slackapi.VTModal,
		Title:           slackapi.NewTextBlockObject("plain_text", "Glassier", false, false),
		Submit:          slackapi.NewTextBlockObject("plain_text", "Next", false, false),
		Close:           slackapi.NewTextBlockObject("plain_text", "Cancel", false, false),
		CallbackID:      "glassier_policy_select",
		PrivateMetadata: userEmail,
		Blocks: slackapi.Blocks{
			BlockSet: []slackapi.Block{policyBlock},
		},
	}
}

// buildRequestDetailsModal creates the step 2 modal with fields populated from the selected policy.
func (b *Bot) buildRequestDetailsModal(policy *domain.Policy, userEmail string) slackapi.ModalViewRequest {
	// Permission Set dropdown
	psOptions := make([]*slackapi.OptionBlockObject, len(policy.PermissionSets))
	for i, ps := range policy.PermissionSets {
		psOptions[i] = slackapi.NewOptionBlockObject(
			ps.Name,
			slackapi.NewTextBlockObject("plain_text", ps.Name, false, false),
			nil,
		)
	}
	psSelect := slackapi.NewOptionsSelectBlockElement(
		"static_select",
		slackapi.NewTextBlockObject("plain_text", "Select permission set", false, false),
		"permission_set_select",
		psOptions...,
	)
	psBlock := slackapi.NewInputBlock("permission_set_block",
		slackapi.NewTextBlockObject("plain_text", "Permission Set", false, false),
		nil,
		psSelect,
	)

	// Accounts multi-select
	acctOptions := make([]*slackapi.OptionBlockObject, len(policy.Accounts))
	for i, a := range policy.Accounts {
		label := a.Name
		if label == "" {
			label = a.ID
		}
		acctOptions[i] = slackapi.NewOptionBlockObject(
			a.ID,
			slackapi.NewTextBlockObject("plain_text", label, false, false),
			nil,
		)
	}
	acctMultiSelect := slackapi.NewOptionsMultiSelectBlockElement(
		"multi_static_select",
		slackapi.NewTextBlockObject("plain_text", "Select accounts", false, false),
		"accounts_select",
		acctOptions...,
	)
	acctBlock := slackapi.NewInputBlock("accounts_block",
		slackapi.NewTextBlockObject("plain_text", "Accounts", false, false),
		nil,
		acctMultiSelect,
	)

	// Duration dropdown
	presets := domain.DurationPresets(policy.Duration.Max)
	durOptions := make([]*slackapi.OptionBlockObject, len(presets))
	for i, d := range presets {
		durOptions[i] = slackapi.NewOptionBlockObject(
			d.String(),
			slackapi.NewTextBlockObject("plain_text", d.String(), false, false),
			nil,
		)
	}
	durSelect := slackapi.NewOptionsSelectBlockElement(
		"static_select",
		slackapi.NewTextBlockObject("plain_text", "Select duration", false, false),
		"duration_select",
		durOptions...,
	)
	durBlock := slackapi.NewInputBlock("duration_block",
		slackapi.NewTextBlockObject("plain_text", "Duration", false, false),
		nil,
		durSelect,
	)

	// Reason text input
	reasonElement := slackapi.NewPlainTextInputBlockElement(
		slackapi.NewTextBlockObject("plain_text", "Why do you need access?", false, false),
		"reason_input",
	)
	reasonElement.Multiline = true
	reasonBlock := slackapi.NewInputBlock("reason_block",
		slackapi.NewTextBlockObject("plain_text", "Reason", false, false),
		nil,
		reasonElement,
	)

	// Encode policy name + user email in private metadata as JSON
	metadata, _ := json.Marshal(map[string]string{
		"policy":     policy.Name,
		"user_email": userEmail,
	})

	titleText := policy.Name
	if len([]rune(titleText)) > 13 {
		titleText = string([]rune(titleText)[:10]) + "..."
	}

	return slackapi.ModalViewRequest{
		Type:            slackapi.VTModal,
		Title:           slackapi.NewTextBlockObject("plain_text", "Glassier — "+titleText, false, false),
		Submit:          slackapi.NewTextBlockObject("plain_text", "Submit", false, false),
		Close:           slackapi.NewTextBlockObject("plain_text", "Back", false, false),
		CallbackID:      "glassier_request_submit",
		PrivateMetadata: string(metadata),
		Blocks: slackapi.Blocks{
			BlockSet: []slackapi.Block{psBlock, acctBlock, durBlock, reasonBlock},
		},
	}
}

// handleSlashCommand opens the policy selection modal for /glassier and
// returns the response body to send back to Slack, or nil for none.
func (b *Bot) handleSlashCommand(ctx context.Context, cmd slackapi.SlashCommand) any {
	b.logger.Info("slash command received",
		zap.String("command", cmd.Command),
		zap.String("user_id", cmd.UserID),
	)

	if errText := b.openRequestForm(ctx, cmd.UserID, cmd.TriggerID); errText != "" {
		return ephemeralResponse(errText)
	}
	return nil
}

// openRequestForm opens the policy selection modal for a Slack user and
// returns a message for the user when it cannot.
func (b *Bot) openRequestForm(ctx context.Context, userID, triggerID string) string {
	userEmail, err := b.resolveUserEmail(userID)
	if err != nil {
		b.logger.Error("failed to look up Slack user", zap.String("user_id", userID), zap.Error(err))
		return "Failed to look up your Slack profile. Please try again."
	}

	authorizedPolicies := b.getAuthorizedPolicies(ctx, userEmail)
	if len(authorizedPolicies) == 0 {
		return "You are not authorized to use any policies."
	}

	modal := b.buildPolicySelectModal(authorizedPolicies, userEmail)
	if _, err := b.client.OpenView(triggerID, modal); err != nil {
		b.logger.Error("failed to open modal", zap.Error(err))
		return "Failed to open the request form. Please try again."
	}
	return ""
}

func ephemeralResponse(text string) map[string]string {
	return map[string]string{"response_type": "ephemeral", "text": text}
}

// handleInteraction routes an interaction callback and returns the response
// body to send back to Slack, or nil for none.
func (b *Bot) handleInteraction(ctx context.Context, callback *slackapi.InteractionCallback) any {
	b.logger.Info("interaction received",
		zap.String("type", string(callback.Type)),
		zap.String("user", callback.User.Name),
	)

	switch callback.Type {
	case slackapi.InteractionTypeViewSubmission:
		return b.handleViewSubmission(ctx, callback)
	case slackapi.InteractionTypeBlockActions:
		for _, action := range callback.ActionCallback.BlockActions {
			switch action.ActionID {
			case "approve_request":
				b.handleApproveAction(ctx, callback, action)
			case "deny_request":
				b.handleDenyAction(ctx, callback, action)
			case openRequestFormAction:
				b.handleOpenRequestForm(ctx, callback)
			case extendSessionAction:
				b.handleExtendAction(ctx, callback, action)
			case approveExtensionAction, denyExtensionAction:
				b.handleExtensionDecision(ctx, callback, action)
			default:
				b.logger.Warn("unknown action", zap.String("action_id", action.ActionID))
			}
		}
	default:
		b.logger.Warn("unknown interaction type", zap.String("type", string(callback.Type)))
	}
	return nil
}

// handleViewSubmission routes view_submission callbacks by their CallbackID.
func (b *Bot) handleViewSubmission(ctx context.Context, callback *slackapi.InteractionCallback) any {
	switch callback.View.CallbackID {
	case "glassier_policy_select":
		return b.handlePolicySelected(ctx, callback)
	case "glassier_request_submit":
		return b.handleRequestSubmit(ctx, callback)
	case extendSubmitCallback:
		return b.handleExtendSubmit(ctx, callback)
	default:
		b.logger.Warn("unknown view callback", zap.String("callback_id", callback.View.CallbackID))
		return nil
	}
}

// handlePolicySelected handles the step 1 → step 2 modal transition after policy selection.
func (b *Bot) handlePolicySelected(ctx context.Context, callback *slackapi.InteractionCallback) any {
	values := callback.View.State.Values
	policyName := values["policy_block"]["policy_select"].SelectedOption.Value
	userEmail := callback.View.PrivateMetadata

	authorizedPolicies := b.getAuthorizedPolicies(ctx, userEmail)
	var policy *domain.Policy
	for i := range authorizedPolicies {
		if authorizedPolicies[i].Name == policyName {
			policy = &authorizedPolicies[i]
			break
		}
	}
	if policy == nil {
		b.logger.Warn("unauthorized or unknown policy selected",
			zap.String("policy", policyName),
			zap.String("user", userEmail),
		)
		errors := map[string]string{"policy_block": "Policy not found or you are not authorized to use it."}
		return slackapi.NewErrorsViewSubmissionResponse(errors)
	}

	modal := b.buildRequestDetailsModal(policy, userEmail)
	return slackapi.NewPushViewSubmissionResponse(&modal)
}

// handleRequestSubmit handles the final request submission from the step 2 modal.
func (b *Bot) handleRequestSubmit(ctx context.Context, callback *slackapi.InteractionCallback) any {
	values := callback.View.State.Values

	var metadata struct {
		Policy    string `json:"policy"`
		UserEmail string `json:"user_email"`
	}
	if err := json.Unmarshal([]byte(callback.View.PrivateMetadata), &metadata); err != nil {
		b.logger.Error("failed to parse modal metadata", zap.Error(err))
		errors := map[string]string{"reason_block": "Internal error. Please try again."}
		return slackapi.NewErrorsViewSubmissionResponse(errors)
	}

	permissionSetName := values["permission_set_block"]["permission_set_select"].SelectedOption.Value

	var accountIDs []string
	for _, opt := range values["accounts_block"]["accounts_select"].SelectedOptions {
		accountIDs = append(accountIDs, opt.Value)
	}

	durationStr := values["duration_block"]["duration_select"].SelectedOption.Value
	duration, err := time.ParseDuration(durationStr)
	if err != nil {
		errors := map[string]string{"duration_block": "Invalid duration format."}
		return slackapi.NewErrorsViewSubmissionResponse(errors)
	}

	reason := values["reason_block"]["reason_input"].Value

	_, err = b.requestSvc.CreateRequest(
		ctx,
		metadata.Policy,
		permissionSetName,
		accountIDs,
		callback.User.Name,
		metadata.UserEmail,
		duration,
		reason,
	)
	if err != nil {
		b.logger.Error("failed to create request from modal", zap.Error(err))
		errors := map[string]string{"reason_block": fmt.Sprintf("Could not create request: %s", err)}
		return slackapi.NewErrorsViewSubmissionResponse(errors)
	}

	return slackapi.NewClearViewSubmissionResponse()
}

// handleApproveAction processes an approval button click.
func (b *Bot) handleApproveAction(ctx context.Context, callback *slackapi.InteractionCallback, action *slackapi.BlockAction) {
	requestID := action.Value

	if _, loaded := b.inflight.LoadOrStore("approve:"+requestID, true); loaded {
		b.postEphemeral(callback.Channel.ID, callback.User.ID,
			"This action is already being processed. Please wait.")
		return
	}
	defer b.inflight.Delete("approve:" + requestID)

	approverEmail, err := b.resolveUserEmail(callback.User.ID)
	if err != nil {
		b.logger.Error("failed to look up Slack user for approval",
			zap.String("user_id", callback.User.ID),
			zap.Error(err),
		)
		b.postEphemeral(callback.Channel.ID, callback.User.ID,
			"Failed to look up your Slack profile. Please try again.")
		return
	}

	err = b.requestSvc.ApproveRequest(ctx, requestID, approverEmail)
	if err != nil {
		b.logger.Error("failed to approve request",
			zap.String("request_id", requestID),
			zap.Error(err),
		)
		b.postEphemeral(callback.Channel.ID, callback.User.ID,
			fmt.Sprintf("Could not approve request: %s", err))
		return
	}
}

// handleDenyAction processes a deny button click.
func (b *Bot) handleDenyAction(ctx context.Context, callback *slackapi.InteractionCallback, action *slackapi.BlockAction) {
	requestID := action.Value

	if _, loaded := b.inflight.LoadOrStore("deny:"+requestID, true); loaded {
		b.postEphemeral(callback.Channel.ID, callback.User.ID,
			"This action is already being processed. Please wait.")
		return
	}
	defer b.inflight.Delete("deny:" + requestID)

	denierEmail, err := b.resolveUserEmail(callback.User.ID)
	if err != nil {
		b.logger.Error("failed to look up Slack user for denial",
			zap.String("user_id", callback.User.ID),
			zap.Error(err),
		)
		b.postEphemeral(callback.Channel.ID, callback.User.ID,
			"Failed to look up your Slack profile. Please try again.")
		return
	}

	err = b.requestSvc.DenyRequest(ctx, requestID, denierEmail, "Denied via Slack")
	if err != nil {
		b.logger.Error("failed to deny request",
			zap.String("request_id", requestID),
			zap.Error(err),
		)
		b.postEphemeral(callback.Channel.ID, callback.User.ID,
			fmt.Sprintf("Could not deny request: %s", err))
		return
	}
}

// buildRequestBlocks constructs the Block Kit blocks shown for a request's Slack message.
// Rendering is driven by req.Status:
//   - Pending:  approve/deny buttons
//   - Denied:   ":no_entry: *Denied*"
//   - Expired:  "*Expired*"
//   - Active:   ":white_check_mark: *Active*" + account list + expires-at (from sessions)
//   - Revoked:  ":no_entry: *Revoked*" + revoked-by actor
//
// sessions and actor are optional; they are only used for Active and Revoked states.
func (b *Bot) buildRequestBlocks(req *domain.Request, sessions []*domain.Session, actor string) []slackapi.Block {
	headerText := slackapi.NewTextBlockObject("mrkdwn",
		fmt.Sprintf(":rotating_light: *Break Glass Request*\n*Request ID:* `%s`", req.ID), false, false)
	headerSection := slackapi.NewSectionBlock(headerText, nil, nil)

	fields := []*slackapi.TextBlockObject{
		slackapi.NewTextBlockObject("mrkdwn", fmt.Sprintf("*Policy:*\n%s", req.PolicyName), false, false),
		slackapi.NewTextBlockObject("mrkdwn", fmt.Sprintf("*Permission Set:*\n%s", req.PermissionSetName), false, false),
		slackapi.NewTextBlockObject("mrkdwn", fmt.Sprintf("*Requester:*\n%s", req.RequesterSlack), false, false),
		slackapi.NewTextBlockObject("mrkdwn", fmt.Sprintf("*Duration:*\n%s", req.RequestedDuration), false, false),
		slackapi.NewTextBlockObject("mrkdwn", fmt.Sprintf("*Reason:*\n%s", req.Reason), false, false),
	}
	if link := b.requestURL(req.ID); link != "" {
		fields = append(fields, slackapi.NewTextBlockObject("mrkdwn", fmt.Sprintf("<%s|:mag: View in Dashboard>", link), false, false))
	}
	fieldsSection := slackapi.NewSectionBlock(nil, fields, nil)

	blocks := []slackapi.Block{headerSection, fieldsSection, slackapi.NewDividerBlock()}

	switch req.Status {
	case domain.RequestStatusPending:
		approveBtn := slackapi.NewButtonBlockElement("approve_request", req.ID,
			slackapi.NewTextBlockObject("plain_text", "Approve", false, false))
		approveBtn.Style = "primary"

		denyBtn := slackapi.NewButtonBlockElement("deny_request", req.ID,
			slackapi.NewTextBlockObject("plain_text", "Deny", false, false))
		denyBtn.Style = "danger"

		blocks = append(blocks, slackapi.NewActionBlock("request_actions", approveBtn, denyBtn))

	case domain.RequestStatusActive:
		names := b.policies.AccountNameByID()
		accounts := make([]string, 0, len(sessions))
		var expiresAt time.Time
		for _, s := range sessions {
			account := s.AccountID
			if name := names[s.AccountID]; name != "" {
				account = name
			}
			accounts = append(accounts, account)
			expiresAt = s.ExpiresAt
		}
		statusFields := []*slackapi.TextBlockObject{
			slackapi.NewTextBlockObject("mrkdwn", ":white_check_mark: *Active*", false, false),
		}
		if len(accounts) > 0 {
			statusFields = append(statusFields,
				slackapi.NewTextBlockObject("mrkdwn", fmt.Sprintf("*Accounts:*\n%s", strings.Join(accounts, ", ")), false, false))
		}
		if !expiresAt.IsZero() {
			statusFields = append(statusFields,
				slackapi.NewTextBlockObject("mrkdwn", fmt.Sprintf("*Expires at:*\n%s", expiresAt.Format(time.RFC3339)), false, false))
		}
		blocks = append(blocks, slackapi.NewSectionBlock(nil, statusFields, nil))
		extendBtn := slackapi.NewButtonBlockElement(extendSessionAction, req.ID,
			slackapi.NewTextBlockObject("plain_text", "Extend", false, false))
		blocks = append(blocks, slackapi.NewActionBlock("session_actions", extendBtn))

	case domain.RequestStatusDenied:
		blocks = append(blocks, slackapi.NewSectionBlock(
			slackapi.NewTextBlockObject("mrkdwn", ":no_entry: *Denied*", false, false),
			nil, nil,
		))

	case domain.RequestStatusExpired:
		blocks = append(blocks, slackapi.NewSectionBlock(
			slackapi.NewTextBlockObject("mrkdwn", "*Expired*", false, false),
			nil, nil,
		))

	case domain.RequestStatusRevoked:
		statusFields := []*slackapi.TextBlockObject{
			slackapi.NewTextBlockObject("mrkdwn", ":no_entry: *Revoked*", false, false),
		}
		if actor != "" {
			statusFields = append(statusFields,
				slackapi.NewTextBlockObject("mrkdwn", fmt.Sprintf("*Revoked by:*\n%s", actor), false, false))
		}
		blocks = append(blocks, slackapi.NewSectionBlock(nil, statusFields, nil))
	}

	return blocks
}

// resolveUserEmail looks up a Slack user's email address by their user ID.
func (b *Bot) resolveUserEmail(userID string) (string, error) {
	user, err := b.client.GetUserInfo(userID)
	if err != nil {
		return "", fmt.Errorf("failed to get Slack user info: %w", err)
	}
	if user.Profile.Email == "" {
		return "", fmt.Errorf("slack user %q has no email address", userID)
	}
	return user.Profile.Email, nil
}

// requestURL returns the full URL to a request's detail page, or empty if BASE_URL is not set.
func (b *Bot) requestURL(requestID string) string {
	if b.baseURL == "" {
		return ""
	}
	return fmt.Sprintf("%s/requests/%s", strings.TrimRight(b.baseURL, "/"), requestID)
}

// truncateText collapses whitespace and truncates s to fit within maxLen runes.
func truncateText(s string, maxLen int) string {
	s = strings.Join(strings.Fields(s), " ")
	runes := []rune(s)
	if len(runes) <= maxLen {
		return s
	}
	return string(runes[:maxLen-3]) + "..."
}

// postEphemeral sends an ephemeral message visible only to the specified user.
func (b *Bot) postEphemeral(channelID, userID, text string) {
	_, err := b.client.PostEphemeral(channelID, userID,
		slackapi.MsgOptionText(text, false),
	)
	if err != nil {
		b.logger.Error("failed to send ephemeral message",
			zap.String("channel", channelID),
			zap.String("user", userID),
			zap.Error(err),
		)
	}
}
