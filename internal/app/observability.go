package app

import (
	"context"
	"net/http"
	"time"

	"github.com/getsentry/sentry-go"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"glassier/internal/config"
	"glassier/internal/domain"
	"go.opentelemetry.io/contrib/exporters/autoexport"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	semconv "go.opentelemetry.io/otel/semconv/v1.26.0"
	"go.uber.org/fx"
	"go.uber.org/zap"
)

// PrometheusMetrics holds the Prometheus registry and HTTP handler for the /metrics endpoint.
type PrometheusMetrics struct {
	Registry *prometheus.Registry
	Handler  http.Handler
}

// ObservabilityModule initializes Sentry, Prometheus metrics, and registers the
// OpenTelemetry TracerProvider shutdown hook. The TracerProvider itself is created
// before fx.New() so the "Init" span can capture all startup activity.
var ObservabilityModule = fx.Module("observability",
	fx.Invoke(registerTracerShutdown),
	fx.Provide(newPrometheusMetrics),
	fx.Invoke(initSentry),
	fx.Invoke(registerPolicyMetrics),
)

// registerPolicyMetrics publishes a gauge per policy that failed to resolve
// against AWS at startup, so Prometheus / Grafana can alert on configuration
// drift without requiring an admin to open the app.
func registerPolicyMetrics(prom *PrometheusMetrics, policies *domain.PolicyConfig, logger *zap.Logger) {
	gauge := prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Name: "glassier_policy_unresolved",
			Help: "Policies that failed to resolve against AWS at startup. 1 per affected policy; label 'policy' is the policy name, 'reason' describes the missing resource.",
		},
		[]string{"policy", "reason"},
	)
	prom.Registry.MustRegister(gauge)

	broken := policies.BrokenPolicies()
	for _, p := range broken {
		gauge.WithLabelValues(p.Name, p.Error).Set(1)
	}

	logger.Info("policy metrics registered", zap.Int("unresolved_count", len(broken)))
}

// initSentry initializes the Sentry SDK if SentryDSN is configured.
// It silently skips initialization when the DSN is empty.
func initSentry(lc fx.Lifecycle, cfg *config.Config, logger *zap.Logger) {
	if cfg.SentryDSN == "" {
		logger.Info("Sentry DSN not configured, skipping Sentry initialization")
		return
	}

	err := sentry.Init(sentry.ClientOptions{
		Dsn:              cfg.SentryDSN,
		Environment:      cfg.Environment,
		EnableTracing:    true,
		TracesSampleRate: 1.0,
	})
	if err != nil {
		logger.Error("Failed to initialize Sentry", zap.Error(err))
		return
	}

	logger.Info("Sentry initialized successfully")

	lc.Append(fx.Hook{
		OnStop: func(ctx context.Context) error {
			logger.Info("Flushing Sentry events")
			sentry.Flush(2 * time.Second)
			return nil
		},
	})
}

// createTracerProvider builds an OpenTelemetry TracerProvider using autoexport, which
// automatically selects the exporter based on standard OTEL_* environment variables.
// It is called before fx.New() so the "Init" span can capture all startup activity.
func createTracerProvider(environment string) (*sdktrace.TracerProvider, error) {
	ctx := context.Background()

	exporter, err := autoexport.NewSpanExporter(ctx)
	if err != nil {
		return nil, err
	}

	res, err := resource.New(ctx,
		resource.WithAttributes(
			semconv.ServiceNameKey.String("glassier"),
			semconv.DeploymentEnvironment(environment),
		),
	)
	if err != nil {
		return nil, err
	}

	tp := sdktrace.NewTracerProvider(
		sdktrace.WithBatcher(exporter),
		sdktrace.WithResource(res),
		sdktrace.WithSampler(sdktrace.AlwaysSample()),
	)

	otel.SetTracerProvider(tp)
	return tp, nil
}

func registerTracerShutdown(lc fx.Lifecycle, tp *sdktrace.TracerProvider, logger *zap.Logger) {
	lc.Append(fx.Hook{
		OnStop: func(ctx context.Context) error {
			logger.Info("Shutting down OpenTelemetry tracer provider")
			return tp.Shutdown(ctx)
		},
	})
}

// newPrometheusMetrics creates a custom Prometheus registry with Go runtime and process
// collectors, and returns a PrometheusMetrics struct containing the registry and HTTP handler.
func newPrometheusMetrics(logger *zap.Logger) *PrometheusMetrics {
	reg := prometheus.NewRegistry()

	reg.MustRegister(collectors.NewGoCollector())
	reg.MustRegister(collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}))

	handler := promhttp.HandlerFor(reg, promhttp.HandlerOpts{
		Registry:          reg,
		EnableOpenMetrics: true,
	})

	logger.Info("Prometheus metrics registry initialized")

	return &PrometheusMetrics{
		Registry: reg,
		Handler:  handler,
	}
}
