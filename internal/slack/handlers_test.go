package slack

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	slackapi "github.com/slack-go/slack"
	"go.uber.org/zap"
)

var _ = Describe("transport-agnostic handlers", func() {
	var bot *Bot

	BeforeEach(func() {
		bot = newTestBot(newFakeMessenger())
	})

	It("enables socket mode only when an app-level token is configured", func() {
		Expect(bot.SocketModeEnabled()).To(BeFalse())
		bot.appToken = "xapp-1-test"
		Expect(bot.SocketModeEnabled()).To(BeTrue())
	})

	It("returns modal validation errors as the response payload", func() {
		cb := &slackapi.InteractionCallback{Type: slackapi.InteractionTypeViewSubmission}
		cb.View.CallbackID = "glassier_request_submit"
		cb.View.PrivateMetadata = "not-json"
		cb.View.State = &slackapi.ViewState{}

		resp := bot.handleInteraction(context.Background(), cb)

		Expect(resp).To(BeAssignableToTypeOf(&slackapi.ViewSubmissionResponse{}))
		Expect(resp.(*slackapi.ViewSubmissionResponse).Errors).To(HaveKey("reason_block"))
	})

	It("returns no payload for unknown callbacks", func() {
		cb := &slackapi.InteractionCallback{Type: slackapi.InteractionTypeViewSubmission}
		cb.View.CallbackID = "something_else"
		Expect(bot.handleInteraction(context.Background(), cb)).To(BeNil())
	})
})

var _ = Describe("splitOversizedPush", func() {
	pushOf := func(options int) *slackapi.ViewSubmissionResponse {
		opts := make([]*slackapi.OptionBlockObject, options)
		for i := range opts {
			v := fmt.Sprintf("arn:aws:sso:::permissionSet/ssoins-0000000000000000/ps-%016d", i)
			opts[i] = slackapi.NewOptionBlockObject(v, slackapi.NewTextBlockObject("plain_text", v, false, false), nil)
		}
		view := slackapi.ModalViewRequest{
			Type:  slackapi.VTModal,
			Title: slackapi.NewTextBlockObject("plain_text", "Request access", false, false),
			Blocks: slackapi.Blocks{BlockSet: []slackapi.Block{slackapi.NewInputBlock("b", slackapi.NewTextBlockObject("plain_text", "Pick", false, false), nil,
				slackapi.NewOptionsMultiSelectBlockElement("multi_static_select", nil, "s", opts...))}},
		}
		return slackapi.NewPushViewSubmissionResponse(&view)
	}

	It("acks a small push as is", func() {
		push := pushOf(3)
		payload, view := splitOversizedPush(push, "ext")
		Expect(payload).To(BeIdenticalTo(push))
		Expect(view).To(BeNil())
	})

	It("swaps a push over the ack limit for a tagged placeholder push and returns the view to send separately", func() {
		push := pushOf(300)
		payload, view := splitOversizedPush(push, "ext")
		Expect(view).To(Equal(push.View))
		resp := payload.(*slackapi.ViewSubmissionResponse)
		Expect(resp.ResponseAction).To(Equal(slackapi.RAPush))
		Expect(resp.View.ExternalID).To(Equal("ext"))
		body, err := json.Marshal(resp)
		Expect(err).NotTo(HaveOccurred())
		Expect(len(body)).To(BeNumerically("<", maxAckPayload))
	})
})

var _ = Describe("replacePushedView", func() {
	It("retries views.update by external ID until the pushed placeholder exists", func() {
		var calls atomic.Int32
		var targets []string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var body struct {
				ExternalID string `json:"external_id"`
				ViewID     string `json:"view_id"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			targets = append(targets, body.ExternalID+"|"+body.ViewID)
			w.Header().Set("Content-Type", "application/json")
			if calls.Add(1) < 3 {
				_, _ = w.Write([]byte(`{"ok":false,"error":"not_found"}`))
				return
			}
			_, _ = w.Write([]byte(`{"ok":true}`))
		}))
		defer srv.Close()
		DeferCleanup(func(d time.Duration) { replaceViewRetry = d }, replaceViewRetry)
		replaceViewRetry = time.Millisecond

		bot := &Bot{client: slackapi.New("xoxb-test", slackapi.OptionAPIURL(srv.URL+"/")), logger: zap.NewNop()}
		bot.replacePushedView(context.Background(), "ext", slackapi.ModalViewRequest{Type: slackapi.VTModal})

		Expect(calls.Load()).To(Equal(int32(3)))
		Expect(targets).To(ConsistOf("ext|", "ext|", "ext|"))
	})
})
