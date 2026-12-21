package service

import (
	"context"
	"time"

	"github.com/go-co-op/gocron/v2"
	"go.uber.org/zap"
)

type Scheduler struct {
	scheduler  gocron.Scheduler
	sessionSvc *SessionService
	requestSvc *RequestService
	logger     *zap.Logger
}

func NewScheduler(
	sessionSvc *SessionService,
	requestSvc *RequestService,
	logger *zap.Logger,
	invalidateRequests time.Duration,
) (*Scheduler, error) {
	s, err := gocron.NewScheduler()
	if err != nil {
		return nil, err
	}

	sched := &Scheduler{
		scheduler:  s,
		sessionSvc: sessionSvc,
		requestSvc: requestSvc,
		logger:     logger,
	}

	// Register session cleanup job every minute
	_, err = s.NewJob(
		gocron.DurationJob(1*time.Minute),
		gocron.NewTask(sched.cleanupSessions),
	)
	if err != nil {
		return nil, err
	}

	_, err = s.NewJob(
		gocron.DurationJob(1*time.Minute),
		gocron.NewTask(sched.warnExpiringSessions),
		gocron.WithSingletonMode(gocron.LimitModeReschedule),
	)
	if err != nil {
		return nil, err
	}

	// Register stale pending request expiry job every minute
	_, err = s.NewJob(
		gocron.DurationJob(1*time.Minute),
		gocron.NewTask(sched.expireStalePending, invalidateRequests),
	)
	if err != nil {
		return nil, err
	}

	return sched, nil
}

func (s *Scheduler) cleanupSessions() {
	ctx := context.Background()
	s.logger.Info("Running session expiry cleanup")
	if err := s.sessionSvc.CleanupExpired(ctx); err != nil {
		s.logger.Error("Session cleanup failed", zap.Error(err))
	}
}

func (s *Scheduler) warnExpiringSessions() {
	if err := s.sessionSvc.WarnExpiring(context.Background()); err != nil {
		s.logger.Error("Session expiry warning failed", zap.Error(err))
	}
}

func (s *Scheduler) expireStalePending(maxAge time.Duration) {
	ctx := context.Background()
	s.logger.Info("Running stale pending request expiry")
	if err := s.requestSvc.ExpireStalePending(ctx, maxAge); err != nil {
		s.logger.Error("Stale pending request expiry failed", zap.Error(err))
	}
}

func (s *Scheduler) Start() {
	s.scheduler.Start()
}

func (s *Scheduler) Stop() error {
	return s.scheduler.Shutdown()
}
