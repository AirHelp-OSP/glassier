package slack

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	slackapi "github.com/slack-go/slack"
	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/sqlitedialect"
	"github.com/uptrace/bun/driver/sqliteshim"
	"github.com/uptrace/bun/migrate"
	"glassier/internal/domain"
	"glassier/internal/iam"
	"glassier/internal/repository"
	"glassier/internal/service"
	"glassier/migrations"
	"go.uber.org/zap"
)

type allowAllIAM struct{}

func (allowAllIAM) GrantAccess(context.Context, iam.GrantParams) (*iam.GrantResult, error) {
	return &iam.GrantResult{}, nil
}
func (allowAllIAM) RevokeAccess(context.Context, iam.RevokeParams) error { return nil }
func (allowAllIAM) IsGroupMember(context.Context, string, string) (bool, error) {
	return true, nil
}
func (allowAllIAM) ListGroupMemberEmails(context.Context, string) ([]string, error) {
	return nil, nil
}

var extensionDBSeq int

var _ = Describe("session extension over Slack", func() {
	const requester = "alice@example.com"

	var (
		ctx        context.Context
		bot        *Bot
		msg        *fakeMessenger
		sessions   repository.SessionRepository
		extensions repository.ExtensionRepository
		expiresAt  time.Time
		mu         sync.Mutex
		ephemeral  []string
	)

	BeforeEach(func() {
		ctx = context.Background()
		ephemeral = nil
		extensionDBSeq++
		sqldb, err := sql.Open(sqliteshim.ShimName, fmt.Sprintf("file:slackext%d?mode=memory&cache=shared", extensionDBSeq))
		Expect(err).NotTo(HaveOccurred())
		db := bun.NewDB(sqldb, sqlitedialect.New())
		DeferCleanup(db.Close)
		migrator := migrate.NewMigrator(db, migrations.Migrations)
		Expect(migrator.Init(ctx)).To(Succeed())
		_, err = migrator.Migrate(ctx)
		Expect(err).NotTo(HaveOccurred())

		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_ = r.ParseForm()
			w.Header().Set("Content-Type", "application/json")
			switch r.URL.Path {
			case "/users.info":
				email := map[string]string{"U-ALICE": requester, "U-BOB": "bob@example.com"}[r.Form.Get("user")]
				_, _ = fmt.Fprintf(w, `{"ok":true,"user":{"profile":{"email":%q}}}`, email)
			case "/chat.postEphemeral":
				mu.Lock()
				ephemeral = append(ephemeral, r.Form.Get("text"))
				mu.Unlock()
				_, _ = w.Write([]byte(`{"ok":true}`))
			default:
				_, _ = w.Write([]byte(`{"ok":true}`))
			}
		}))
		DeferCleanup(srv.Close)

		requests := repository.NewRequestRepository(db)
		sessions = repository.NewSessionRepository(db)
		extensions = repository.NewExtensionRepository(db)
		audit := repository.NewAuditLogRepository(db)
		scope := []domain.Account{{ID: "123456789012"}}
		sets := []domain.PermissionSet{{Name: "Admin", ARN: "arn:ps-admin"}}
		policies := &domain.PolicyConfig{Policies: []domain.Policy{
			{Name: "team", Group: "g", Accounts: scope, PermissionSets: sets, Approval: domain.ApprovalConfig{Users: []string{"bob@example.com"}}, Duration: domain.DurationConfig{Default: time.Hour, Max: 2 * time.Hour}},
			{Name: "self", Group: "g", Accounts: scope, PermissionSets: sets, Approval: domain.ApprovalConfig{Self: true}, Duration: domain.DurationConfig{Default: time.Hour, Max: 2 * time.Hour}},
		}}

		msg = newFakeMessenger()
		bot = &Bot{
			client:        slackapi.New("xoxb-test", slackapi.OptionAPIURL(srv.URL+"/")),
			messenger:     msg,
			slackMessages: repository.NewSlackMessageRepository(db),
			preferences:   fakePreferences{"bob@example.com": {domain.NotifyTeamExtensionNeeded: true}},
			groupMembers:  fakeGroups{},
			logger:        zap.NewNop(),
		}
		logger := zap.NewNop()
		sessionSvc := service.NewSessionService(sessions, requests, audit, allowAllIAM{}, allowAllIAM{}, policies, bot, logger)
		requestSvc := service.NewRequestService(requests, audit, policies, allowAllIAM{}, allowAllIAM{}, bot, logger, sessionSvc)
		extensionSvc := service.NewExtensionService(extensions, sessions, requests, audit, policies, requestSvc, bot, logger)
		bot.SetServices(requestSvc, sessionSvc, extensionSvc, policies, allowAllIAM{}, nil)

		expiresAt = time.Now().Add(30 * time.Minute)
		for _, policy := range []string{"team", "self"} {
			Expect(requests.Create(ctx, &domain.Request{
				ID: "req-" + policy, PolicyName: policy, RequesterEmail: requester, Status: domain.RequestStatusActive,
				CreatedAt: time.Now(), UpdatedAt: time.Now(),
			})).To(Succeed())
			Expect(sessions.Create(ctx, &domain.Session{
				ID: "sess-" + policy, RequestID: "req-" + policy, StartsAt: time.Now().Add(-30 * time.Minute), ExpiresAt: expiresAt,
				AccountID: "123456789012", PermissionSetARN: "arn:ps-admin",
			})).To(Succeed())
		}
	})

	submit := func(requestID, duration string) any {
		metadata, _ := json.Marshal(extendMetadata{RequestID: requestID, UserEmail: requester})
		cb := &slackapi.InteractionCallback{Type: slackapi.InteractionTypeViewSubmission}
		cb.View.CallbackID = extendSubmitCallback
		cb.View.PrivateMetadata = string(metadata)
		cb.View.State = &slackapi.ViewState{Values: map[string]map[string]slackapi.BlockAction{
			"duration_block": {"duration_select": {SelectedOption: slackapi.OptionBlockObject{Value: duration}}},
		}}
		resp := bot.handleInteraction(ctx, cb)
		Expect(bot.Drain(ctx)).To(Succeed())
		return resp
	}

	decide := func(userID, actionID, extensionID string) {
		cb := &slackapi.InteractionCallback{Type: slackapi.InteractionTypeBlockActions}
		cb.User.ID = userID
		cb.Channel.ID = "C-TEST"
		cb.ActionCallback.BlockActions = []*slackapi.BlockAction{{ActionID: actionID, Value: extensionID}}
		bot.handleInteraction(ctx, cb)
		Expect(bot.Drain(ctx)).To(Succeed())
	}

	fieldError := func(resp any) string {
		r, ok := resp.(*slackapi.ViewSubmissionResponse)
		Expect(ok).To(BeTrue())
		Expect(r.ResponseAction).To(Equal(slackapi.RAErrors))
		return r.Errors["duration_block"]
	}

	expiry := func(id string) time.Time {
		s, err := sessions.GetByID(ctx, id)
		Expect(err).NotTo(HaveOccurred())
		return s.ExpiresAt
	}

	It("rejects a malformed duration", func() {
		Expect(fieldError(submit("req-team", "soon"))).To(Equal("Invalid duration format."))
	})

	It("rejects an extension beyond the policy maximum", func() {
		Expect(fieldError(submit("req-team", "2h"))).To(HavePrefix("Could not extend:"))
	})

	It("posts a pending extension for approvers and applies it once approved", func() {
		Expect(submit("req-team", "30m")).To(Equal(slackapi.NewClearViewSubmissionResponse()))
		Expect(msg.postCount()).To(Equal(1))
		Expect(msg.posts[0].channel).To(Equal("U-BOB"))
		ext, err := extensions.GetPendingByRequestID(ctx, "req-team")
		Expect(err).NotTo(HaveOccurred())
		Expect(ext).NotTo(BeNil())
		Expect(expiry("sess-team")).To(BeTemporally("~", expiresAt, time.Millisecond))

		decide("U-BOB", approveExtensionAction, ext.ID)

		Expect(expiry("sess-team")).To(BeTemporally("~", expiresAt.Add(30*time.Minute), time.Millisecond))
		Expect(msg.updateCount()).To(Equal(1))
		Expect(msg.updates[0].channel).To(Equal("D-U-BOB"))
	})

	It("applies a self-approvable extension immediately without asking anyone", func() {
		Expect(submit("req-self", "30m")).To(Equal(slackapi.NewClearViewSubmissionResponse()))
		Expect(expiry("sess-self")).To(BeTemporally("~", expiresAt.Add(30*time.Minute), time.Millisecond))
		Expect(msg.postCount()).To(Equal(0))
	})

	It("tells a requester they cannot approve their own extension", func() {
		Expect(submit("req-team", "30m")).To(Equal(slackapi.NewClearViewSubmissionResponse()))
		ext, err := extensions.GetPendingByRequestID(ctx, "req-team")
		Expect(err).NotTo(HaveOccurred())

		decide("U-ALICE", approveExtensionAction, ext.ID)

		mu.Lock()
		defer mu.Unlock()
		Expect(ephemeral).To(HaveLen(1))
		Expect(strings.ToLower(ephemeral[0])).To(ContainSubstring("cannot approve your own"))
		Expect(expiry("sess-team")).To(BeTemporally("~", expiresAt, time.Millisecond))
	})

	It("updates the approvers' message when an extension is denied", func() {
		Expect(submit("req-team", "30m")).To(Equal(slackapi.NewClearViewSubmissionResponse()))
		ext, err := extensions.GetPendingByRequestID(ctx, "req-team")
		Expect(err).NotTo(HaveOccurred())

		decide("U-BOB", denyExtensionAction, ext.ID)

		Expect(msg.updateCount()).To(Equal(1))
		stored, err := extensions.GetByID(ctx, ext.ID)
		Expect(err).NotTo(HaveOccurred())
		Expect(stored.Status).To(Equal(domain.ExtensionStatusDenied))
	})
})
