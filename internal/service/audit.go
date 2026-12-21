package service

import (
	"context"
	"errors"
	"sync"

	"github.com/getsentry/sentry-go"
	"glassier/internal/domain"
	"glassier/internal/iam"
	"glassier/internal/repository"
	"go.uber.org/zap"
)

var ErrAuditInProgress = errors.New("audit is already in progress")

type AuditService struct {
	auditProvider iam.AuditProvider
	policies      *domain.PolicyConfig
	scanRepo      repository.AuditScanRepository
	logger        *zap.Logger

	mu      sync.Mutex
	running bool
}

func NewAuditService(
	auditProvider iam.AuditProvider,
	policies *domain.PolicyConfig,
	scanRepo repository.AuditScanRepository,
	logger *zap.Logger,
) *AuditService {
	return &AuditService{
		auditProvider: auditProvider,
		policies:      policies,
		scanRepo:      scanRepo,
		logger:        logger,
	}
}

// StartAudit launches the audit in a background goroutine.
// Returns ErrAuditInProgress if an audit is already running.
func (s *AuditService) StartAudit(_ context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.running {
		return ErrAuditInProgress
	}
	s.running = true

	go s.runAuditBackground(context.Background()) //nolint:contextcheck // intentionally detached from request context
	return nil
}

func (s *AuditService) runAuditBackground(ctx context.Context) {
	defer func() {
		s.mu.Lock()
		s.running = false
		s.mu.Unlock()
	}()
	result, err := s.RunAudit(ctx, func(p domain.AuditProgress) {})
	if err != nil {
		return
	}

	scanResult := &domain.AuditScanResult{
		ScannedAt:        result.ScannedAtTime(),
		TotalUsers:       result.TotalUsers,
		TotalAssignments: len(result.Assignments),
		Assignments:      result.Assignments,
	}

	if err := s.scanRepo.SaveResult(ctx, scanResult); err != nil {
		sentry.CaptureException(err)
		s.logger.Error("failed to persist audit results", zap.Error(err))
	}
}

// IsRunning returns whether an audit is currently in progress.
func (s *AuditService) IsRunning() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.running
}

// GetLatestResult returns the most recent persisted audit scan, or nil.
func (s *AuditService) GetLatestResult(ctx context.Context) (*domain.AuditScanResult, error) {
	return s.scanRepo.GetLatest(ctx)
}

// RunAudit executes the SSO direct assignment audit, calling progressFn
// with progress updates suitable for SSE streaming.
func (s *AuditService) RunAudit(ctx context.Context, progressFn iam.AuditProgressFunc) (*domain.AuditResult, error) {
	s.logger.Info("starting SSO direct assignment audit")
	result, err := s.auditProvider.ListDirectAssignments(ctx, progressFn)
	if err != nil {
		sentry.CaptureException(err)
		s.logger.Error("audit failed", zap.Error(err))
		return nil, err
	}

	// Enrich permission set names from loaded policies when the AWS API
	// couldn't resolve them (e.g. due to missing DescribePermissionSet permission).
	nameByARN := s.policies.PermissionSetNameByARN()
	nameByAccountID := s.policies.AccountNameByID()
	for i := range result.Assignments {
		a := &result.Assignments[i]
		if name, ok := nameByARN[a.PermissionSetARN]; ok {
			a.PermissionSetName = name
		}
		if name, ok := nameByAccountID[a.AccountID]; ok {
			a.AccountName = name
		}
	}

	s.logger.Info("audit completed",
		zap.Int("direct_assignments", len(result.Assignments)),
		zap.Int("total_users", result.TotalUsers),
	)
	return result, nil
}
