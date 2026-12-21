package slack

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	slackapi "github.com/slack-go/slack"
	"glassier/internal/domain"
	"go.uber.org/zap"
)

func TestSlackNotifier(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "Slack Notifier Suite")
}

// --- Fake messenger ---

type postCall struct {
	channel string
	options []slackapi.MsgOption
}

type updateCall struct {
	channel   string
	timestamp string
	options   []slackapi.MsgOption
}

type fakeMessenger struct {
	mu        sync.Mutex
	posts     []postCall
	updates   []updateCall
	postErr   error
	updateErr error
	users     map[string]string // email -> Slack user ID
}

func newFakeMessenger() *fakeMessenger {
	f := &fakeMessenger{users: map[string]string{
		"alice@example.com": "U-ALICE",
		"bob@example.com":   "U-BOB",
		"carol@example.com": "U-CAROL",
	}}
	return f
}

func (f *fakeMessenger) PostMessage(channel string, options ...slackapi.MsgOption) (string, string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.posts = append(f.posts, postCall{channel: channel, options: options})
	if f.postErr != nil {
		return "", "", f.postErr
	}
	return "D-" + channel, fmt.Sprintf("1700000000.%06d", len(f.posts)), nil
}

func (f *fakeMessenger) UpdateMessage(channel, ts string, options ...slackapi.MsgOption) (string, string, string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.updates = append(f.updates, updateCall{channel: channel, timestamp: ts, options: options})
	if f.updateErr != nil {
		return "", "", "", f.updateErr
	}
	return channel, ts, "", nil
}

func (f *fakeMessenger) GetUserByEmail(email string) (*slackapi.User, error) {
	id, ok := f.users[email]
	if !ok {
		return nil, errors.New("users_not_found")
	}
	return &slackapi.User{ID: id}, nil
}

func (f *fakeMessenger) recipients() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var ids []string
	for _, p := range f.posts {
		ids = append(ids, p.channel)
	}
	return ids
}

func postText(p postCall) string {
	_, values, err := slackapi.UnsafeApplyMsgOptions("", p.channel, "", p.options...)
	Expect(err).NotTo(HaveOccurred())
	return values.Get("text")
}

func (f *fakeMessenger) postCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.posts)
}

func (f *fakeMessenger) updateCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.updates)
}

type gatedMessenger struct {
	*fakeMessenger
	gate chan struct{}
}

func (g *gatedMessenger) PostMessage(channel string, options ...slackapi.MsgOption) (string, string, error) {
	<-g.gate
	return g.fakeMessenger.PostMessage(channel, options...)
}

// --- Fake Slack message refs and group directory ---

type fakeSlackMessages struct {
	mu   sync.Mutex
	msgs []domain.SlackMessage
}

func (f *fakeSlackMessages) Add(_ context.Context, msg domain.SlackMessage) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.msgs = append(f.msgs, msg)
	return nil
}

func (f *fakeSlackMessages) ListBySubject(_ context.Context, subjectID string) ([]domain.SlackMessage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []domain.SlackMessage
	for _, m := range f.msgs {
		if m.SubjectID == subjectID {
			out = append(out, m)
		}
	}
	return out, nil
}

type fakePreferences map[string]domain.NotificationPreferences

func (f fakePreferences) Get(_ context.Context, email string) (domain.NotificationPreferences, error) {
	return f[strings.ToLower(email)], nil
}

func (f fakePreferences) Save(_ context.Context, email string, prefs domain.NotificationPreferences) error {
	f[strings.ToLower(email)] = prefs
	return nil
}

func (f fakePreferences) ListSubscribers(_ context.Context, event domain.NotificationEvent) ([]string, error) {
	var out []string
	for email, prefs := range f {
		if prefs[event] {
			out = append(out, email)
		}
	}
	return out, nil
}

func allEvents() domain.NotificationPreferences {
	prefs := domain.NotificationPreferences{}
	for _, event := range append(append([]domain.NotificationEvent{}, domain.PersonalNotificationEvents...), domain.TeamNotificationEvents...) {
		prefs[event] = true
	}
	return prefs
}

type fakeGroups map[string][]string

func (f fakeGroups) ListGroupMemberEmails(_ context.Context, group string) ([]string, error) {
	return f[group], nil
}

type countingGroups struct {
	fakeGroups
	lookups int
}

func (c *countingGroups) ListGroupMemberEmails(ctx context.Context, group string) ([]string, error) {
	c.lookups++
	return c.fakeGroups.ListGroupMemberEmails(ctx, group)
}

// --- Helpers ---

func makeRequest() *domain.Request {
	return &domain.Request{
		ID:                "req-abc",
		PolicyName:        "team",
		PermissionSetARN:  "arn:aws:sso:::ps/admin",
		PermissionSetName: "AdministratorAccess",
		AccountIDs:        []string{"111111111111", "222222222222"},
		RequesterSlack:    "alice",
		RequesterEmail:    "alice@example.com",
		RequestedDuration: time.Hour,
		Status:            domain.RequestStatusPending,
		Reason:            "debug prod",
		CreatedAt:         time.Now(),
	}
}

func testPolicies() *domain.PolicyConfig {
	return &domain.PolicyConfig{Policies: []domain.Policy{
		{Name: "team", Approval: domain.ApprovalConfig{Users: []string{"bob@example.com"}, Groups: []string{"leads"}}},
		{Name: "self", Approval: domain.ApprovalConfig{Self: true, Users: []string{"bob@example.com"}}},
	}}
}

func newTestBot(m *fakeMessenger) *Bot {
	return &Bot{
		messenger:     m,
		baseURL:       "https://glassier.example.com",
		slackMessages: &fakeSlackMessages{},
		preferences:   fakePreferences{},
		policies:      testPolicies(),
		groupMembers:  fakeGroups{"leads": {"carol@example.com", "ALICE@example.com", "nobody@example.com"}},
		logger:        zap.NewNop(),
	}
}

// --- Tests ---

var _ = Describe("Notifier", func() {
	var (
		bot   *Bot
		msg   *fakeMessenger
		refs  *fakeSlackMessages
		prefs fakePreferences
		ctx   context.Context
	)

	BeforeEach(func() {
		msg = newFakeMessenger()
		bot = newTestBot(msg)
		refs = bot.slackMessages.(*fakeSlackMessages)
		prefs = bot.preferences.(fakePreferences)
		ctx = context.Background()
	})

	activeSessions := func(req *domain.Request) []*domain.Session {
		return []*domain.Session{{ID: "s1", RequestID: req.ID, AccountID: "111111111111", ExpiresAt: time.Now().Add(time.Hour)}}
	}

	opt := func(email string, events ...domain.NotificationEvent) {
		p := domain.NotificationPreferences{}
		for _, event := range events {
			p[event] = true
		}
		prefs[email] = p
	}

	texts := func() []string {
		var out []string
		for _, p := range msg.posts {
			out = append(out, postText(p))
		}
		return out
	}

	It("sends nothing to users who never opened their settings", func() {
		req := makeRequest()
		ext := &domain.Extension{ID: "ext-1", RequestID: req.ID, Duration: time.Hour, Status: domain.ExtensionStatusPending}

		bot.NotifyRequestCreated(ctx, req)
		req.Status = domain.RequestStatusActive
		bot.NotifySessionActivated(ctx, req, activeSessions(req), "bob@example.com")
		bot.NotifyExtensionRequested(ctx, req, ext)
		bot.NotifySessionExpiring(ctx, req, time.Now().Add(10*time.Minute))
		bot.NotifySessionEnded(ctx, req, "system")
		bot.background.Wait()

		Expect(msg.postCount()).To(Equal(0))
	})

	It("does not look up approver groups when nobody opted into the event", func() {
		groups := &countingGroups{fakeGroups: bot.groupMembers.(fakeGroups)}
		bot.groupMembers = groups
		opt("carol@example.com", domain.NotifyTeamApprovalNeeded)
		req := makeRequest()

		bot.NotifySessionEnded(ctx, req, "system")
		bot.background.Wait()
		Expect(groups.lookups).To(Equal(0))

		bot.NotifyRequestCreated(ctx, req)
		bot.background.Wait()
		Expect(groups.lookups).To(Equal(1))
		Expect(msg.recipients()).To(Equal([]string{"U-CAROL"}))
	})

	It("shows an account's name in the request card, and its ID when the name is unknown", func() {
		bot.policies.Policies[0].Accounts = []domain.Account{{ID: "111111111111", Name: "production"}}
		req := makeRequest()
		req.Status = domain.RequestStatusActive
		sessions := []*domain.Session{
			{ID: "s1", RequestID: req.ID, AccountID: "111111111111", ExpiresAt: time.Now().Add(time.Hour)},
			{ID: "s2", RequestID: req.ID, AccountID: "222222222222", ExpiresAt: time.Now().Add(time.Hour)},
		}

		card, err := json.Marshal(bot.buildRequestBlocks(req, sessions, ""))
		Expect(err).NotTo(HaveOccurred())

		Expect(string(card)).To(ContainSubstring(`*Accounts:*\nproduction, 222222222222`))
		Expect(string(card)).NotTo(ContainSubstring("111111111111"))
	})

	Describe("NotifyRequestCreated", func() {
		BeforeEach(func() {
			opt("bob@example.com", domain.NotifyTeamApprovalNeeded)
			opt("carol@example.com", domain.NotifyTeamApprovalNeeded)
		})

		It("DMs every opted-in approver except the requester and records each message", func() {
			opt("alice@example.com", domain.NotifyTeamApprovalNeeded, domain.NotifyMyRequestPending)
			req := makeRequest()

			bot.NotifyRequestCreated(ctx, req)
			bot.background.Wait()

			Expect(msg.recipients()).To(ConsistOf("U-BOB", "U-CAROL"))
			stored, _ := refs.ListBySubject(ctx, req.ID)
			Expect(stored).To(HaveLen(2))
		})

		It("skips approvers who did not opt in", func() {
			opt("carol@example.com", domain.NotifyTeamSessionStarted, domain.NotifyTeamExtensionNeeded)

			bot.NotifyRequestCreated(ctx, makeRequest())
			bot.background.Wait()

			Expect(msg.recipients()).To(Equal([]string{"U-BOB"}))
		})

		It("returns before the DMs are delivered", func() {
			gate := make(chan struct{})
			bot.messenger = &gatedMessenger{fakeMessenger: msg, gate: gate}

			bot.NotifyRequestCreated(ctx, makeRequest())
			Expect(msg.postCount()).To(Equal(0))

			close(gate)
			bot.background.Wait()
			Expect(msg.postCount()).To(Equal(2))
		})

		It("drains in-flight DMs on shutdown, bounded by the deadline", func() {
			gate := make(chan struct{})
			bot.messenger = &gatedMessenger{fakeMessenger: msg, gate: gate}
			bot.NotifyRequestCreated(ctx, makeRequest())

			short, cancel := context.WithTimeout(ctx, 10*time.Millisecond)
			defer cancel()
			Expect(bot.Drain(short)).To(MatchError(context.DeadlineExceeded))

			close(gate)
			Expect(bot.Drain(ctx)).To(Succeed())
			Expect(msg.postCount()).To(Equal(2))
		})

		It("DMs only the requester on a self-approval policy, when they opted in", func() {
			req := makeRequest()
			req.PolicyName = "self"

			bot.NotifyRequestCreated(ctx, req)
			bot.background.Wait()
			Expect(msg.postCount()).To(Equal(0))

			opt("alice@example.com", domain.NotifyMyRequestPending)
			bot.NotifyRequestCreated(ctx, req)
			bot.background.Wait()
			Expect(msg.recipients()).To(Equal([]string{"U-ALICE"}))
		})
	})

	Describe("request lifecycle", func() {
		It("updates the approver DMs and DMs the requester when the session starts", func() {
			opt("bob@example.com", domain.NotifyTeamApprovalNeeded)
			opt("carol@example.com", domain.NotifyTeamApprovalNeeded)
			opt("alice@example.com", domain.NotifyMySessionStarted)
			req := makeRequest()
			bot.NotifyRequestCreated(ctx, req)
			bot.background.Wait()

			req.Status = domain.RequestStatusActive
			bot.NotifySessionActivated(ctx, req, activeSessions(req), "bob@example.com")
			bot.background.Wait()

			Expect(msg.updateCount()).To(Equal(2))
			Expect(msg.recipients()).To(ConsistOf("U-BOB", "U-CAROL", "U-ALICE"))
			Expect(postText(msg.posts[2])).To(ContainSubstring("session has started"))

			req.Status = domain.RequestStatusRevoked
			bot.NotifySessionRevoked(ctx, req, activeSessions(req)[0], "bob@example.com")
			Expect(msg.updateCount()).To(Equal(5), "revocation updates the approver DMs and the requester's session DM")
		})

		It("updates the approver DMs on denial without posting", func() {
			opt("bob@example.com", domain.NotifyTeamApprovalNeeded)
			opt("carol@example.com", domain.NotifyTeamApprovalNeeded)
			req := makeRequest()
			bot.NotifyRequestCreated(ctx, req)
			bot.background.Wait()

			req.Status = domain.RequestStatusDenied
			bot.NotifyRequestDecided(ctx, req)

			Expect(msg.postCount()).To(Equal(2))
			Expect(msg.updateCount()).To(Equal(2))
		})
	})

	Describe("NotifySessionActivated", func() {
		It("sends one DM to a requester who opted into both approval and session start", func() {
			opt("alice@example.com", domain.NotifyMyRequestApproved, domain.NotifyMySessionStarted)
			req := makeRequest()

			bot.NotifySessionActivated(ctx, req, activeSessions(req), "bob@example.com")
			bot.background.Wait()

			Expect(texts()).To(ConsistOf(ContainSubstring("was approved by bob@example.com and your session has started")))
		})

		It("does not report an approval the requester gave themselves", func() {
			opt("alice@example.com", domain.NotifyMyRequestApproved)
			req := makeRequest()
			req.PolicyName = "self"

			bot.NotifySessionActivated(ctx, req, activeSessions(req), "Alice@example.com")
			bot.background.Wait()

			Expect(msg.postCount()).To(Equal(0))
		})

		It("reports another approver's approval on a self-approval policy", func() {
			opt("alice@example.com", domain.NotifyMyRequestApproved)
			req := makeRequest()
			req.PolicyName = "self"

			bot.NotifySessionActivated(ctx, req, activeSessions(req), "bob@example.com")
			bot.background.Wait()

			Expect(texts()).To(ConsistOf(ContainSubstring("approved by bob@example.com")))
		})

		It("tells opted-in teammates, without recording the DM", func() {
			opt("carol@example.com", domain.NotifyTeamSessionStarted)
			req := makeRequest()

			bot.NotifySessionActivated(ctx, req, activeSessions(req), "bob@example.com")
			bot.background.Wait()

			Expect(msg.recipients()).To(Equal([]string{"U-CAROL"}))
			Expect(postText(msg.posts[0])).To(ContainSubstring("alice@example.com started a *team* session"))
			Expect(refs.msgs).To(BeEmpty())
		})
	})

	Describe("NotifySessionExpiring", func() {
		It("warns only a requester who opted in", func() {
			req := makeRequest()
			bot.NotifySessionExpiring(ctx, req, time.Now().Add(15*time.Minute))
			Expect(msg.postCount()).To(Equal(0))

			opt("alice@example.com", domain.NotifyMySessionExpiring)
			bot.NotifySessionExpiring(ctx, req, time.Now().Add(15*time.Minute))
			Expect(msg.recipients()).To(Equal([]string{"U-ALICE"}))
			Expect(postText(msg.posts[0])).To(ContainSubstring("session ends at"))
		})
	})

	Describe("NotifySessionEnded", func() {
		It("tells the requester their session expired", func() {
			opt("alice@example.com", domain.NotifyMySessionEnded)
			bot.NotifySessionEnded(ctx, makeRequest(), "system")
			bot.background.Wait()

			Expect(msg.recipients()).To(Equal([]string{"U-ALICE"}))
			Expect(postText(msg.posts[0])).To(ContainSubstring("session has ended"))
			Expect(refs.msgs).To(BeEmpty())
		})

		It("names who revoked the session", func() {
			opt("alice@example.com", domain.NotifyMySessionEnded)
			bot.NotifySessionEnded(ctx, makeRequest(), "bob@example.com")
			bot.background.Wait()

			Expect(postText(msg.posts[0])).To(ContainSubstring("revoked by bob@example.com"))
		})

		It("still tells the requester when the policy no longer exists", func() {
			opt("alice@example.com", domain.NotifyMySessionEnded)
			req := makeRequest()
			req.PolicyName = "removed"

			bot.NotifySessionEnded(ctx, req, "system")
			bot.background.Wait()

			Expect(msg.recipients()).To(Equal([]string{"U-ALICE"}))
		})

		It("tells opted-in teammates and not the requester who opted out", func() {
			opt("bob@example.com", domain.NotifyTeamSessionEnded)
			opt("alice@example.com", domain.NotifyMySessionStarted)
			bot.NotifySessionEnded(ctx, makeRequest(), "system")
			bot.background.Wait()

			Expect(msg.recipients()).To(Equal([]string{"U-BOB"}))
			Expect(postText(msg.posts[0])).To(ContainSubstring("session of alice@example.com has ended"))
		})
	})

	Describe("extensions", func() {
		It("DMs approvers and updates their DMs and the session DMs once approved", func() {
			prefs["alice@example.com"] = allEvents()
			opt("bob@example.com", domain.NotifyTeamExtensionNeeded)
			opt("carol@example.com", domain.NotifyTeamExtensionNeeded)
			req := makeRequest()
			req.Status = domain.RequestStatusActive
			bot.NotifySessionActivated(ctx, req, activeSessions(req), "bob@example.com")
			bot.background.Wait()

			ext := &domain.Extension{ID: "ext-1", RequestID: req.ID, Duration: 30 * time.Minute, Status: domain.ExtensionStatusPending}
			bot.NotifyExtensionRequested(ctx, req, ext)
			bot.background.Wait()
			Expect(msg.recipients()).To(ConsistOf("U-ALICE", "U-BOB", "U-CAROL"))
			Expect(postText(msg.posts[1])).To(ContainSubstring("extend"))

			ext.Status = domain.ExtensionStatusApproved
			ext.DecidedBy = "bob@example.com"
			bot.NotifyExtensionDecided(ctx, req, ext, activeSessions(req))
			Expect(bot.Drain(ctx)).To(Succeed())

			var updated []string
			for _, u := range msg.updates {
				updated = append(updated, u.channel)
			}
			Expect(updated).To(ConsistOf("D-U-BOB", "D-U-CAROL", "D-U-ALICE"))
			Expect(msg.postCount()).To(Equal(3))
		})

		It("skips approvers who only opted into request approvals", func() {
			opt("bob@example.com", domain.NotifyTeamApprovalNeeded)
			req := makeRequest()
			ext := &domain.Extension{ID: "ext-1", RequestID: req.ID, Duration: 30 * time.Minute, Status: domain.ExtensionStatusPending}

			bot.NotifyExtensionRequested(ctx, req, ext)
			bot.background.Wait()

			Expect(msg.postCount()).To(Equal(0))
		})
	})
})
