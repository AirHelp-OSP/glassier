package slack

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

	slackapi "github.com/slack-go/slack"
	"github.com/slack-go/slack/slackevents"
	"github.com/slack-go/slack/socketmode"
	"go.uber.org/zap"
)

// SocketModeEnabled reports whether an app-level token is configured, so
// Slack commands, interactions and events can arrive over Socket Mode.
func (b *Bot) SocketModeEnabled() bool {
	return b.appToken != ""
}

// maxAckPayload stays below the 20 KiB Socket Mode response limit, leaving room
// for the envelope.
const maxAckPayload = 19 * 1024

var replaceViewRetry = 300 * time.Millisecond

const replaceViewAttempts = 10

// RunSocketMode connects to Slack over Socket Mode and serves slash commands
// and interactions until ctx is cancelled. It returns once every request that
// was already being handled has finished.
func (b *Bot) RunSocketMode(ctx context.Context) error {
	client := socketmode.New(b.client)
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	var handlers sync.WaitGroup
	loopDone := make(chan struct{})
	go func() {
		defer close(loopDone)
		b.serveSocketEvents(runCtx, client, &handlers)
	}()
	err := client.RunContext(runCtx)
	cancel()
	<-loopDone
	handlers.Wait()
	return err
}

func (b *Bot) serveSocketEvents(ctx context.Context, client *socketmode.Client, handlers *sync.WaitGroup) {
	for {
		select {
		case <-ctx.Done():
			return
		case evt := <-client.Events:
			switch evt.Type {
			case socketmode.EventTypeConnected:
				b.logger.Info("slack socket mode connected")
			case socketmode.EventTypeConnectionError, socketmode.EventTypeInvalidAuth:
				b.logger.Error("slack socket mode connection problem", zap.String("type", string(evt.Type)), zap.Any("data", evt.Data))
			case socketmode.EventTypeSlashCommand, socketmode.EventTypeInteractive, socketmode.EventTypeEventsAPI:
				// Handled concurrently so a slow approval cannot stall the event loop,
				// and its work runs detached from ctx so shutdown lets it finish instead of aborting it midway.
				handlers.Add(1)
				go func() {
					defer handlers.Done()
					b.handleSocketRequest(ctx, client, evt)
				}()
			}
		}
	}
}

func (b *Bot) handleSocketRequest(transportCtx context.Context, client *socketmode.Client, evt socketmode.Event) {
	ctx := context.WithoutCancel(transportCtx)
	ack := func(payload any) {
		if err := client.AckCtx(transportCtx, evt.Request.EnvelopeID, payload); err != nil {
			b.logger.Error("failed to ack slack socket mode request", zap.Error(err))
		}
	}

	switch data := evt.Data.(type) {
	case slackapi.SlashCommand:
		ack(b.handleSlashCommand(ctx, data))
	case slackapi.InteractionCallback:
		if data.Type == slackapi.InteractionTypeBlockActions {
			// Slack expects an ack within 3s; button actions (e.g. IAM grants) can take longer.
			ack(nil)
			b.handleInteraction(ctx, &data)
			return
		}
		externalID := fmt.Sprintf("glassier-push-%s-%d", data.View.ID, time.Now().UnixNano())
		payload, view := splitOversizedPush(b.handleInteraction(ctx, &data), externalID)
		ack(payload)
		if view != nil {
			b.replacePushedView(ctx, externalID, *view)
		}
	case slackevents.EventsAPIEvent:
		ack(nil)
		b.handleEvent(ctx, data)
	default:
		ack(nil)
	}
}

// replacePushedView fills the placeholder pushed by the ack. The ack is only
// queued, so views.update can reach Slack before the placeholder exists; it is
// retried while Slack reports not_found.
func (b *Bot) replacePushedView(ctx context.Context, externalID string, view slackapi.ModalViewRequest) {
	for attempt := 1; ; attempt++ {
		_, err := b.client.UpdateViewContext(ctx, view, externalID, "", "")
		if err == nil {
			return
		}
		var slackErr slackapi.SlackErrorResponse
		if !errors.As(err, &slackErr) || slackErr.Err != "not_found" || attempt == replaceViewAttempts {
			b.logger.Error("failed to update slack view", zap.Error(err))
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(replaceViewRetry):
		}
	}
}

// splitOversizedPush swaps a view push too large for a Socket Mode ack for a
// small placeholder push tagged with externalID, returning the real view to
// send through views.update.
func splitOversizedPush(payload any, externalID string) (any, *slackapi.ModalViewRequest) {
	resp, ok := payload.(*slackapi.ViewSubmissionResponse)
	if !ok || resp.ResponseAction != slackapi.RAPush || resp.View == nil {
		return payload, nil
	}
	if body, err := json.Marshal(resp); err == nil && len(body) < maxAckPayload {
		return payload, nil
	}
	placeholder := slackapi.ModalViewRequest{
		Type:       slackapi.VTModal,
		Title:      resp.View.Title,
		ExternalID: externalID,
		Blocks:     slackapi.Blocks{BlockSet: []slackapi.Block{slackapi.NewSectionBlock(slackapi.NewTextBlockObject("plain_text", "Loading…", false, false), nil, nil)}},
	}
	return slackapi.NewPushViewSubmissionResponse(&placeholder), resp.View
}
