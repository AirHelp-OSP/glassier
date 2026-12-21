package slack

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	slackapi "github.com/slack-go/slack"
	"github.com/slack-go/slack/slackevents"
	"glassier/internal/domain"
	"glassier/internal/service"
	"go.uber.org/zap"
)

var _ = Describe("direct messages", func() {
	var (
		bot *Bot
		msg *fakeMessenger
	)

	BeforeEach(func() {
		msg = newFakeMessenger()
		bot = newTestBot(msg)
	})

	imEvent := func(m *slackevents.MessageEvent) slackevents.EventsAPIEvent {
		return slackevents.EventsAPIEvent{
			Type:       slackevents.CallbackEvent,
			InnerEvent: slackevents.EventsAPIInnerEvent{Type: "message", Data: m},
		}
	}

	It("replies to a user's direct message with a request button", func() {
		bot.handleEvent(context.Background(), imEvent(&slackevents.MessageEvent{
			User: "U1", Channel: "D1", ChannelType: slackevents.ChannelTypeIM, Text: "hi",
		}))
		Expect(msg.postCount()).To(Equal(1))
		Expect(msg.posts[0].channel).To(Equal("D1"))
	})

	It("also replies to file shares and /me messages", func() {
		for _, subType := range []string{slackapi.MsgSubTypeFileShare, slackapi.MsgSubTypeMeMessage} {
			bot.handleEvent(context.Background(), imEvent(&slackevents.MessageEvent{
				User: "U1", Channel: "D1", ChannelType: slackevents.ChannelTypeIM, SubType: subType,
			}))
		}
		Expect(msg.postCount()).To(Equal(2))
	})

	It("ignores the bot's own messages, edits and channel messages", func() {
		bot.handleEvent(context.Background(), imEvent(&slackevents.MessageEvent{Channel: "D1", ChannelType: slackevents.ChannelTypeIM, BotID: "B1"}))
		bot.handleEvent(context.Background(), imEvent(&slackevents.MessageEvent{Channel: "D1", ChannelType: slackevents.ChannelTypeIM, SubType: "message_changed"}))
		bot.handleEvent(context.Background(), imEvent(&slackevents.MessageEvent{Channel: "C1", ChannelType: slackevents.ChannelTypeChannel, User: "U1"}))
		Expect(msg.postCount()).To(BeZero())
	})
})

type memberOfAll struct{}

func (memberOfAll) IsGroupMember(context.Context, string, string) (bool, error) { return true, nil }

var _ = Describe("request form button", func() {
	var (
		bot      *Bot
		msg      *fakeMessenger
		mu       sync.Mutex
		userIDs  []string
		triggers []string
		openErr  string
	)

	BeforeEach(func() {
		userIDs, triggers, openErr = nil, nil, ""
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			defer mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			switch r.URL.Path {
			case "/users.info":
				_ = r.ParseForm()
				userIDs = append(userIDs, r.Form.Get("user"))
				_, _ = w.Write([]byte(`{"ok":true,"user":{"id":"U1","profile":{"email":"alice@example.com"}}}`))
			case "/views.open":
				var body struct {
					TriggerID string `json:"trigger_id"`
				}
				_ = json.NewDecoder(r.Body).Decode(&body)
				triggers = append(triggers, body.TriggerID)
				if openErr != "" {
					_, _ = w.Write([]byte(`{"ok":false,"error":"` + openErr + `"}`))
					return
				}
				_, _ = w.Write([]byte(`{"ok":true}`))
			}
		}))
		DeferCleanup(srv.Close)

		msg = newFakeMessenger()
		policies := &domain.PolicyConfig{Policies: []domain.Policy{{Name: "team", Group: "g"}}}
		bot = &Bot{
			client:    slackapi.New("xoxb-test", slackapi.OptionAPIURL(srv.URL+"/")),
			messenger: msg,
			policySvc: service.NewPolicyService(memberOfAll{}, policies, zap.NewNop(), ""),
			logger:    zap.NewNop(),
		}
	})

	click := func() *slackapi.InteractionCallback {
		cb := &slackapi.InteractionCallback{Type: slackapi.InteractionTypeBlockActions, TriggerID: "T-123"}
		cb.User.ID = "U1"
		cb.Channel.ID = "D1"
		cb.ActionCallback.BlockActions = []*slackapi.BlockAction{{ActionID: openRequestFormAction}}
		return cb
	}

	postedText := func(p postCall) string {
		_, values, err := slackapi.UnsafeApplyMsgOptions("", p.channel, "", p.options...)
		Expect(err).NotTo(HaveOccurred())
		return values.Get("text")
	}

	It("opens the policy form for the clicking user with their trigger", func() {
		bot.handleInteraction(context.Background(), click())

		mu.Lock()
		defer mu.Unlock()
		Expect(userIDs).To(Equal([]string{"U1"}))
		Expect(triggers).To(Equal([]string{"T-123"}))
		Expect(msg.postCount()).To(Equal(0))
	})

	It("posts the error to the DM the button was clicked in", func() {
		openErr = "expired_trigger_id"

		bot.handleInteraction(context.Background(), click())

		Expect(msg.postCount()).To(Equal(1))
		Expect(msg.posts[0].channel).To(Equal("D1"))
		Expect(postedText(msg.posts[0])).To(Equal("Failed to open the request form. Please try again."))
	})
})
