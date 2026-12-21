package slack

import (
	"context"

	slackapi "github.com/slack-go/slack"
	"github.com/slack-go/slack/slackevents"
	"go.uber.org/zap"
)

const openRequestFormAction = "open_request_form"

// handleEvent answers a direct message to the bot with a button that opens
// the request form, since a plain message carries no trigger to open a modal.
func (b *Bot) handleEvent(_ context.Context, event slackevents.EventsAPIEvent) {
	msg, ok := event.InnerEvent.Data.(*slackevents.MessageEvent)
	if !ok || !msg.IsIM() || msg.BotID != "" {
		return
	}
	switch msg.SubType {
	case "", slackapi.MsgSubTypeFileShare, slackapi.MsgSubTypeMeMessage:
	default:
		return
	}

	text := slackapi.NewTextBlockObject("mrkdwn", "Hi! I can grant you temporary elevated access. Pick a policy to get started.", false, false)
	button := slackapi.NewButtonBlockElement(openRequestFormAction, "",
		slackapi.NewTextBlockObject("plain_text", "Request access", false, false))
	button.Style = "primary"

	if _, _, err := b.messenger.PostMessage(msg.Channel, slackapi.MsgOptionBlocks(
		slackapi.NewSectionBlock(text, nil, nil),
		slackapi.NewActionBlock("dm_actions", button),
	)); err != nil {
		b.logger.Error("failed to reply to direct message", zap.String("channel", msg.Channel), zap.Error(err))
	}
}

// handleOpenRequestForm opens the request form from the direct-message button.
func (b *Bot) handleOpenRequestForm(ctx context.Context, callback *slackapi.InteractionCallback) {
	if errText := b.openRequestForm(ctx, callback.User.ID, callback.TriggerID); errText != "" {
		if _, _, err := b.messenger.PostMessage(callback.Channel.ID, slackapi.MsgOptionText(errText, false)); err != nil {
			b.logger.Error("failed to reply to direct message", zap.String("channel", callback.Channel.ID), zap.Error(err))
		}
	}
}
