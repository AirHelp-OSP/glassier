package slack

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	slackapi "github.com/slack-go/slack"
	"glassier/internal/domain"
	"go.uber.org/zap"
)

const (
	extendSessionAction    = "extend_session"
	approveExtensionAction = "approve_extension"
	denyExtensionAction    = "deny_extension"
	extendSubmitCallback   = "glassier_extend_submit"
)

type extendMetadata struct {
	RequestID string `json:"request_id"`
	UserEmail string `json:"user_email"`
}

// handleExtendAction opens the extension modal for the requester of an active session.
func (b *Bot) handleExtendAction(ctx context.Context, callback *slackapi.InteractionCallback, action *slackapi.BlockAction) {
	requestID := action.Value
	email, err := b.resolveUserEmail(callback.User.ID)
	if err != nil {
		b.logger.Error("failed to look up Slack user for extension", zap.String("user_id", callback.User.ID), zap.Error(err))
		b.postEphemeral(callback.Channel.ID, callback.User.ID, "Failed to look up your Slack profile. Please try again.")
		return
	}
	left, err := b.extensionSvc.RemainingExtension(ctx, requestID)
	if err != nil {
		b.postEphemeral(callback.Channel.ID, callback.User.ID, fmt.Sprintf("Could not extend: %s", err))
		return
	}
	if left < time.Minute {
		b.postEphemeral(callback.Channel.ID, callback.User.ID, "This session already runs for the policy's maximum duration.")
		return
	}
	if _, err := b.client.OpenView(callback.TriggerID, buildExtendModal(requestID, email, left)); err != nil {
		b.logger.Error("failed to open extension modal", zap.Error(err))
	}
}

func buildExtendModal(requestID, userEmail string, left time.Duration) slackapi.ModalViewRequest {
	presets := domain.DurationPresets(left.Truncate(time.Minute))
	options := make([]*slackapi.OptionBlockObject, len(presets))
	for i, d := range presets {
		options[i] = slackapi.NewOptionBlockObject(d.String(), slackapi.NewTextBlockObject("plain_text", d.String(), false, false), nil)
	}
	durBlock := slackapi.NewInputBlock("duration_block",
		slackapi.NewTextBlockObject("plain_text", "Extend by", false, false),
		slackapi.NewTextBlockObject("plain_text", fmt.Sprintf("Up to %s more fits within the policy maximum.", left), false, false),
		slackapi.NewOptionsSelectBlockElement("static_select",
			slackapi.NewTextBlockObject("plain_text", "Select duration", false, false),
			"duration_select", options...),
	)
	metadata, _ := json.Marshal(extendMetadata{RequestID: requestID, UserEmail: userEmail})
	return slackapi.ModalViewRequest{
		Type:            slackapi.VTModal,
		Title:           slackapi.NewTextBlockObject("plain_text", "Extend session", false, false),
		Submit:          slackapi.NewTextBlockObject("plain_text", "Extend", false, false),
		Close:           slackapi.NewTextBlockObject("plain_text", "Cancel", false, false),
		CallbackID:      extendSubmitCallback,
		PrivateMetadata: string(metadata),
		Blocks:          slackapi.Blocks{BlockSet: []slackapi.Block{durBlock}},
	}
}

func (b *Bot) handleExtendSubmit(ctx context.Context, callback *slackapi.InteractionCallback) any {
	var metadata extendMetadata
	if err := json.Unmarshal([]byte(callback.View.PrivateMetadata), &metadata); err != nil {
		return slackapi.NewErrorsViewSubmissionResponse(map[string]string{"duration_block": "Internal error. Please try again."})
	}
	d, err := time.ParseDuration(callback.View.State.Values["duration_block"]["duration_select"].SelectedOption.Value)
	if err != nil {
		return slackapi.NewErrorsViewSubmissionResponse(map[string]string{"duration_block": "Invalid duration format."})
	}
	if _, err := b.extensionSvc.RequestExtension(ctx, metadata.RequestID, metadata.UserEmail, d); err != nil {
		return slackapi.NewErrorsViewSubmissionResponse(map[string]string{"duration_block": fmt.Sprintf("Could not extend: %s", err)})
	}
	return slackapi.NewClearViewSubmissionResponse()
}

func (b *Bot) handleExtensionDecision(ctx context.Context, callback *slackapi.InteractionCallback, action *slackapi.BlockAction) {
	key := action.ActionID + ":" + action.Value
	if _, loaded := b.inflight.LoadOrStore(key, true); loaded {
		b.postEphemeral(callback.Channel.ID, callback.User.ID, "This action is already being processed. Please wait.")
		return
	}
	defer b.inflight.Delete(key)

	email, err := b.resolveUserEmail(callback.User.ID)
	if err != nil {
		b.logger.Error("failed to look up Slack user for extension decision", zap.String("user_id", callback.User.ID), zap.Error(err))
		b.postEphemeral(callback.Channel.ID, callback.User.ID, "Failed to look up your Slack profile. Please try again.")
		return
	}
	if action.ActionID == approveExtensionAction {
		err = b.extensionSvc.ApproveExtension(ctx, action.Value, email)
	} else {
		err = b.extensionSvc.DenyExtension(ctx, action.Value, email)
	}
	if err != nil {
		b.postEphemeral(callback.Channel.ID, callback.User.ID, fmt.Sprintf("Could not update extension: %s", err))
	}
}

func (b *Bot) buildExtensionBlocks(req *domain.Request, ext *domain.Extension, sessions []*domain.Session) []slackapi.Block {
	header := slackapi.NewSectionBlock(slackapi.NewTextBlockObject("mrkdwn",
		fmt.Sprintf(":hourglass_flowing_sand: *Session Extension Request*\n*Request ID:* `%s`", req.ID), false, false), nil, nil)
	fields := []*slackapi.TextBlockObject{
		slackapi.NewTextBlockObject("mrkdwn", fmt.Sprintf("*Policy:*\n%s", req.PolicyName), false, false),
		slackapi.NewTextBlockObject("mrkdwn", fmt.Sprintf("*Requester:*\n%s", req.RequesterSlack), false, false),
		slackapi.NewTextBlockObject("mrkdwn", fmt.Sprintf("*Extend by:*\n%s", ext.Duration), false, false),
	}
	if link := b.requestURL(req.ID); link != "" {
		fields = append(fields, slackapi.NewTextBlockObject("mrkdwn", fmt.Sprintf("<%s|:mag: View in Dashboard>", link), false, false))
	}
	blocks := []slackapi.Block{header, slackapi.NewSectionBlock(nil, fields, nil), slackapi.NewDividerBlock()}

	switch ext.Status {
	case domain.ExtensionStatusPending:
		approve := slackapi.NewButtonBlockElement(approveExtensionAction, ext.ID, slackapi.NewTextBlockObject("plain_text", "Approve", false, false))
		approve.Style = slackapi.StylePrimary
		deny := slackapi.NewButtonBlockElement(denyExtensionAction, ext.ID, slackapi.NewTextBlockObject("plain_text", "Deny", false, false))
		deny.Style = slackapi.StyleDanger
		blocks = append(blocks, slackapi.NewActionBlock("extension_actions", approve, deny))
	case domain.ExtensionStatusApproved:
		text := fmt.Sprintf(":white_check_mark: *Extended* by %s", ext.DecidedBy)
		if len(sessions) > 0 {
			text += fmt.Sprintf(", now expires at %s", sessions[0].ExpiresAt.Format(time.RFC3339))
		}
		blocks = append(blocks, slackapi.NewSectionBlock(slackapi.NewTextBlockObject("mrkdwn", text, false, false), nil, nil))
	case domain.ExtensionStatusDenied:
		blocks = append(blocks, slackapi.NewSectionBlock(slackapi.NewTextBlockObject("mrkdwn",
			fmt.Sprintf(":no_entry: *Denied* by %s", ext.DecidedBy), false, false), nil, nil))
	}
	return blocks
}
