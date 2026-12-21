package app

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/identitystore"
	"github.com/aws/aws-sdk-go-v2/service/organizations"
	"github.com/aws/aws-sdk-go-v2/service/ssoadmin"
	sentrygin "github.com/getsentry/sentry-go/gin"
	"github.com/gin-contrib/cors"
	"github.com/gin-contrib/secure"
	"github.com/gin-gonic/gin"
	"github.com/uptrace/bun"
	"github.com/uptrace/bun/migrate"
	"glassier/internal/config"
	"glassier/internal/domain"
	"glassier/internal/handler"
	"glassier/internal/iam"
	"glassier/internal/middleware"
	"glassier/internal/repository"
	"glassier/internal/service"
	slackbot "glassier/internal/slack"
	"glassier/migrations"
	"go.opentelemetry.io/contrib/instrumentation/github.com/aws/aws-sdk-go-v2/otelaws"
	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"
	"go.uber.org/fx"
	"go.uber.org/zap"
)

// Version is a typed string for the application version, used for fx injection.
type Version string

// InitContext carries the initialization span context through fx providers
// so that all startup activity (AWS calls, policy resolution) appears as
// children of the root "Init" trace.
type InitContext struct {
	Ctx context.Context
}

func New(version string) *fx.App {
	// Read ENVIRONMENT before fx starts (config.Config is not available yet).
	// Must match config.Config.Environment default ("production").
	environment := os.Getenv("ENVIRONMENT")
	if environment == "" {
		environment = "production"
	}

	tp, err := createTracerProvider(environment)
	if err != nil {
		// Fall back to a no-op provider if OTEL setup fails.
		fmt.Fprintf(os.Stderr, "WARN: OpenTelemetry initialization failed, falling back to no-op: %v\n", err)
		tp = sdktrace.NewTracerProvider()
		otel.SetTracerProvider(tp)
	}

	tracer := tp.Tracer("glassier")
	ctx, span := tracer.Start(context.Background(), "Init", trace.WithSpanKind(trace.SpanKindInternal))

	app := fx.New(
		fx.Supply(Version(version)),
		fx.Supply(tp),
		fx.Supply(InitContext{Ctx: ctx}),
		ConfigModule,
		LoggerModule,
		ObservabilityModule,
		PolicyModule,
		RepositoryModule,
		IAMModule,
		ServiceModule,
		SlackModule,
		SchedulerModule,
		AuthModule,
		HTTPModule,
	)

	span.End()
	// Force flush so the Init span is exported before the app starts serving.
	_ = tp.ForceFlush(context.Background())

	return app
}

var ConfigModule = fx.Module("config",
	fx.Provide(config.Load),
)

var PolicyModule = fx.Module("policy",
	fx.Provide(func(initCtx InitContext, cfg *config.Config, resolver iam.Resolver, logger *zap.Logger) (*domain.PolicyConfig, error) {
		pc, err := config.LoadPolicies(cfg.PoliciesPath)
		if err != nil {
			return nil, err
		}
		if err := config.ResolvePolicies(initCtx.Ctx, pc, resolver, logger); err != nil {
			return nil, fmt.Errorf("resolving policies: %w", err)
		}
		if broken := pc.BrokenPolicies(); len(broken) > 0 {
			logger.Warn("started with unresolved policies", zap.Int("count", len(broken)))
		}
		return pc, nil
	}),
)

var RepositoryModule = fx.Module("repository",
	fx.Provide(
		repository.NewDatabase,
		repository.NewRequestRepository,
		repository.NewSessionRepository,
		repository.NewAuditLogRepository,
		repository.NewAuditScanRepository,
		repository.NewExtensionRepository,
		repository.NewSlackMessageRepository,
		repository.NewNotificationPreferenceRepository,
	),
	fx.Invoke(func(db *bun.DB, logger *zap.Logger) error {
		migrator := migrate.NewMigrator(db, migrations.Migrations)
		ctx := context.Background()
		if err := migrator.Init(ctx); err != nil {
			return fmt.Errorf("failed to initialize migrator: %w", err)
		}
		group, err := migrator.Migrate(ctx)
		if err != nil {
			return fmt.Errorf("failed to run migrations: %w", err)
		}
		if group.IsZero() {
			logger.Info("Database migrations up to date")
		} else {
			logger.Info("Database migrations applied", zap.String("group", group.String()))
		}
		return nil
	}),
)

var IAMModule = fx.Module("iam",
	fx.Provide(newAWSConfig),
	fx.Provide(func(cfg *config.Config, logger *zap.Logger, awsCfg *aws.Config) (iam.Resolver, error) {
		if cfg.AWS.IdentityStoreID == "" {
			logger.Warn("AWS_IDENTITY_STORE_ID not set, using noop resolver")
			return iam.NewNoopResolver(), nil
		}
		adminClient := ssoadmin.NewFromConfig(*awsCfg)
		orgClient := organizations.NewFromConfig(*awsCfg)
		return iam.NewSSOResolver(orgClient, adminClient, cfg.AWS.SSOInstanceARN, logger), nil
	}),
	fx.Provide(func(cfg *config.Config, logger *zap.Logger, awsCfg *aws.Config) (iam.Provider, error) {
		if cfg.AWS.IdentityStoreID == "" {
			logger.Warn("AWS_IDENTITY_STORE_ID not set, using noop IAM provider")
			return iam.NewNoopProvider(), nil
		}
		idClient := identitystore.NewFromConfig(*awsCfg)
		adminClient := ssoadmin.NewFromConfig(*awsCfg)
		return iam.NewSSOProvider(idClient, adminClient, cfg.AWS.IdentityStoreID, cfg.AWS.SSOInstanceARN, logger), nil
	}),
	fx.Provide(func(cfg *config.Config, logger *zap.Logger, awsCfg *aws.Config) (iam.AuditProvider, error) {
		if cfg.AWS.IdentityStoreID == "" {
			logger.Warn("AWS_IDENTITY_STORE_ID not set, using noop audit provider")
			return iam.NewNoopAuditProvider(), nil
		}
		idClient := identitystore.NewFromConfig(*awsCfg)
		adminClient := ssoadmin.NewFromConfig(*awsCfg)
		return iam.NewSSOAuditProvider(adminClient, idClient, cfg.AWS.IdentityStoreID, cfg.AWS.SSOInstanceARN, logger), nil
	}),
	fx.Provide(func(cfg *config.Config, provider iam.Provider) (iam.GroupMembershipCache, error) {
		return iam.NewGroupMembershipCache(provider, cfg.Cache.UserGroupsTTL)
	}),
)

func newAWSConfig(initCtx InitContext, cfg *config.Config, logger *zap.Logger) (*aws.Config, error) {
	if cfg.AWS.IdentityStoreID == "" {
		// Return empty config; downstream providers check IdentityStoreID
		// and use noop implementations when it's empty.
		return &aws.Config{}, nil
	}
	awsCfg, err := awsconfig.LoadDefaultConfig(initCtx.Ctx, awsconfig.WithRegion(cfg.AWS.Region))
	if err != nil {
		return nil, fmt.Errorf("failed to load AWS config: %w", err)
	}
	// AppendMiddlewares modifies awsCfg.APIOptions in place; clients created
	// via NewFromConfig inherit these options, so all AWS calls are traced.
	otelaws.AppendMiddlewares(&awsCfg.APIOptions)
	logger.Info("AWS config loaded with OpenTelemetry instrumentation", zap.String("region", cfg.AWS.Region))
	return &awsCfg, nil
}

var ServiceModule = fx.Module("service",
	fx.Provide(
		service.NewRequestService,
		service.NewSessionService,
		service.NewAuditService,
		service.NewExtensionService,
		func(cache iam.GroupMembershipCache, policies *domain.PolicyConfig, logger *zap.Logger, cfg *config.Config) *service.PolicyService {
			return service.NewPolicyService(cache, policies, logger, cfg.AdminGroup)
		},
	),
)

var SchedulerModule = fx.Module("scheduler",
	fx.Provide(func(
		sessionSvc *service.SessionService,
		requestSvc *service.RequestService,
		logger *zap.Logger,
		cfg *config.Config,
	) (*service.Scheduler, error) {
		return service.NewScheduler(
			sessionSvc,
			requestSvc,
			logger,
			cfg.Schedule.InvalidateRequests,
		)
	}),
	fx.Invoke(func(lc fx.Lifecycle, sched *service.Scheduler) {
		lc.Append(fx.Hook{
			OnStart: func(ctx context.Context) error {
				sched.Start()
				return nil
			},
			OnStop: func(ctx context.Context) error {
				return sched.Stop()
			},
		})
	}),
)

var SlackModule = fx.Module("slack",
	fx.Provide(slackbot.NewBot),
	fx.Provide(func(bot *slackbot.Bot) service.Notifier {
		return bot
	}),
	fx.Invoke(func(bot *slackbot.Bot, requestSvc *service.RequestService, sessionSvc *service.SessionService, extensionSvc *service.ExtensionService, policies *domain.PolicyConfig, provider iam.Provider, policySvc *service.PolicyService) {
		bot.SetServices(requestSvc, sessionSvc, extensionSvc, policies, provider, policySvc)
	}),
	// Appended before the Socket Mode and HTTP hooks, so it stops after them, once no new submissions arrive.
	fx.Invoke(func(lc fx.Lifecycle, bot *slackbot.Bot) {
		lc.Append(fx.Hook{OnStop: bot.Drain})
	}),
	fx.Invoke(func(lc fx.Lifecycle, bot *slackbot.Bot, logger *zap.Logger) {
		if !bot.SocketModeEnabled() {
			logger.Warn("SLACK_APP_TOKEN is not set, running without Slack commands, interactions and events")
			return
		}
		ctx, cancel := context.WithCancel(context.Background())
		stopped := make(chan struct{})
		lc.Append(fx.Hook{
			OnStart: func(context.Context) error {
				go func() {
					defer close(stopped)
					err := bot.RunSocketMode(ctx)
					if ctx.Err() == nil {
						logger.Error("slack socket mode stopped", zap.Error(err))
					}
				}()
				return nil
			},
			OnStop: func(stopCtx context.Context) error {
				cancel()
				select {
				case <-stopped:
					return nil
				case <-stopCtx.Done():
					return stopCtx.Err()
				}
			},
		})
	}),
)

var AuthModule = fx.Module("auth",
	fx.Provide(
		handler.NewOIDCRelyingParty,
		handler.NewAuthHandler,
	),
)

var HTTPModule = fx.Module("http",
	fx.Provide(
		handler.NewRouter,
		func(
			requestSvc *service.RequestService,
			sessionSvc *service.SessionService,
			extensionSvc *service.ExtensionService,
			sessionRepo repository.SessionRepository,
			auditRepo repository.AuditLogRepository,
			preferences repository.NotificationPreferenceRepository,
			auditSvc *service.AuditService,
			policySvc *service.PolicyService,
			policies *domain.PolicyConfig,
			version Version,
			cfg *config.Config,
		) *handler.UIHandler {
			return handler.NewUIHandler(requestSvc, sessionSvc, extensionSvc, sessionRepo, auditRepo, preferences, auditSvc, policySvc, policies, string(version), cfg.Environment)
		},
		func(prom *PrometheusMetrics) *middleware.HTTPMetrics {
			return middleware.NewHTTPMetrics(prom.Registry)
		},
	),
	fx.Invoke(func(
		lc fx.Lifecycle,
		router *handler.Router,
		cfg *config.Config,
		logger *zap.Logger,
		requestSvc *service.RequestService,
		sessionSvc *service.SessionService,
		sessionRepo repository.SessionRepository,
		uiHandler *handler.UIHandler,
		prom *PrometheusMetrics,
		httpMetrics *middleware.HTTPMetrics,
		authHandler *handler.AuthHandler,
	) error {
		// Register observability middlewares.
		// Sentry recovery middleware catches panics and reports them to Sentry.
		router.Engine.Use(sentrygin.New(sentrygin.Options{
			Repanic: true,
		}))

		// CORS middleware restricts cross-origin requests to allowed origins.
		allowedOrigins := cfg.CORSAllowedOrigins
		if (len(allowedOrigins) == 0 || (len(allowedOrigins) == 1 && allowedOrigins[0] == "")) && cfg.BaseURL != "" {
			allowedOrigins = []string{cfg.BaseURL}
		}
		if len(allowedOrigins) > 0 {
			router.Engine.Use(cors.New(middleware.CORSConfig(allowedOrigins)))
		}

		// Security headers middleware sets HSTS, CSP, X-Frame-Options, etc.
		router.Engine.Use(secure.New(secure.Config{
			IsDevelopment:         cfg.SecureDevMode,
			SSLRedirect:           false,
			SSLProxyHeaders:       map[string]string{"X-Forwarded-Proto": "https"},
			STSSeconds:            315360000,
			STSIncludeSubdomains:  true,
			FrameDeny:             true,
			ContentTypeNosniff:    true,
			BrowserXssFilter:      true,
			IENoOpen:              true,
			ReferrerPolicy:        "strict-origin-when-cross-origin",
			ContentSecurityPolicy: "default-src 'self'; script-src 'self' 'unsafe-inline' https://unpkg.com https://cdn.jsdelivr.net; style-src 'self' 'unsafe-inline'; connect-src 'self'; img-src 'self' data:; font-src 'self'; base-uri 'self'; form-action 'self'; frame-ancestors 'none'",
		}))

		// OpenTelemetry tracing middleware creates a span for each HTTP request.
		router.Engine.Use(middleware.OTelTracing())

		// Prometheus metrics middleware tracks request count and duration.
		router.Engine.Use(httpMetrics.Middleware())

		// OIDC authentication middleware protects all routes except public paths.
		router.Engine.Use(middleware.AuthMiddleware(logger, authHandler.CookieSecret()))

		csrf, err := middleware.CSRFProtection(allowedOrigins)
		if err != nil {
			return fmt.Errorf("invalid CORS_ALLOWED_ORIGINS/BASE_URL for CSRF protection: %w", err)
		}
		router.Engine.Use(csrf)

		// Expose Prometheus metrics endpoint.
		router.Engine.GET("/metrics", gin.WrapH(prom.Handler))

		handler.RegisterStaticRoutes(router.Engine)
		handler.RegisterHealthRoutes(router.Engine)
		handler.RegisterAuthRoutes(router.Engine, authHandler)
		handler.RegisterAPIRoutes(router.Engine, requestSvc, sessionSvc, sessionRepo)
		handler.RegisterUIRoutes(router.Engine, uiHandler)

		srv := &http.Server{
			Addr:              fmt.Sprintf(":%d", cfg.Port),
			Handler:           router.Engine,
			ReadHeaderTimeout: 10 * time.Second,
		}

		lc.Append(fx.Hook{
			OnStart: func(ctx context.Context) error {
				logger.Info("Starting HTTP server", zap.Int("port", cfg.Port))
				ln, err := net.Listen("tcp", srv.Addr)
				if err != nil {
					return err
				}
				go func() {
					if err := srv.Serve(ln); err != nil && err != http.ErrServerClosed {
						logger.Fatal("http server error", zap.Error(err))
					}
				}()
				return nil
			},
			OnStop: func(ctx context.Context) error {
				logger.Info("Stopping HTTP server")
				return srv.Shutdown(ctx)
			},
		})
		return nil
	}),
)
