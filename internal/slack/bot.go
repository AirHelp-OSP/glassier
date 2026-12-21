package slack

import (
	"context"
	"sync"

	slackapi "github.com/slack-go/slack"
	"glassier/internal/config"
	"glassier/internal/domain"
	"glassier/internal/iam"
	"glassier/internal/repository"
	"glassier/internal/service"
	"go.uber.org/zap"
)

// messenger is the subset of slack-go's Client used for posting and
// updating messages. Extracted to allow test fakes.
type messenger interface {
	PostMessage(channelID string, options ...slackapi.MsgOption) (string, string, error)
	UpdateMessage(channelID, timestamp string, options ...slackapi.MsgOption) (string, string, string, error)
	GetUserByEmail(email string) (*slackapi.User, error)
}

type groupMemberLister interface {
	ListGroupMemberEmails(ctx context.Context, groupName string) ([]string, error)
}

// Bot provides Slack integration for break glass request workflows,
// including slash commands and interactive approval/deny buttons.
type Bot struct {
	client        *slackapi.Client
	messenger     messenger
	appToken      string
	baseURL       string
	requestSvc    *service.RequestService
	sessionSvc    *service.SessionService
	extensionSvc  *service.ExtensionService
	slackMessages repository.SlackMessageRepository
	preferences   repository.NotificationPreferenceRepository
	policies      *domain.PolicyConfig
	groupMembers  groupMemberLister
	policySvc     *service.PolicyService
	logger        *zap.Logger
	inflight      sync.Map // tracks in-flight actions by "actionID:requestID"
	background    sync.WaitGroup
}

// NewBot creates a new Slack Bot. Services are wired separately via SetServices
// to avoid a dependency cycle (services depend on Notifier, which is the Bot).
func NewBot(
	cfg *config.Config,
	logger *zap.Logger,
	slackMessages repository.SlackMessageRepository,
	preferences repository.NotificationPreferenceRepository,
) *Bot {
	client := newSlackClient(cfg.Slack.BotToken, slackapi.OptionAppLevelToken(cfg.Slack.AppToken))
	return &Bot{
		client:        client,
		messenger:     client,
		appToken:      cfg.Slack.AppToken,
		baseURL:       cfg.BaseURL,
		slackMessages: slackMessages,
		preferences:   preferences,
		logger:        logger,
	}
}

// slackRateLimitRetries bounds how often a Slack call rate limited with 429 is
// retried after its Retry-After wait.
const slackRateLimitRetries = 3

func newSlackClient(token string, options ...slackapi.Option) *slackapi.Client {
	return slackapi.New(token, append(options, slackapi.OptionRetry(slackRateLimitRetries))...)
}

// SetServices wires the request and session services into the Bot.
// This is called after construction to break the dependency cycle.
func (b *Bot) SetServices(requestSvc *service.RequestService, sessionSvc *service.SessionService, extensionSvc *service.ExtensionService, policies *domain.PolicyConfig, iamProvider iam.Provider, policySvc *service.PolicyService) {
	b.requestSvc = requestSvc
	b.sessionSvc = sessionSvc
	b.extensionSvc = extensionSvc
	b.policies = policies
	b.groupMembers = iamProvider
	b.policySvc = policySvc
}
