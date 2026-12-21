package repository

import (
	"context"
	"time"

	"github.com/uptrace/bun"
	"glassier/internal/domain"
)

type sessionRepository struct {
	db *bun.DB
}

func NewSessionRepository(db *bun.DB) SessionRepository {
	return &sessionRepository{db: db}
}

func (r *sessionRepository) Create(ctx context.Context, session *domain.Session) error {
	model := toSessionModel(session)
	_, err := r.db.NewInsert().Model(model).Exec(ctx)
	return err
}

func (r *sessionRepository) GetByID(ctx context.Context, id string) (*domain.Session, error) {
	model := new(SessionModel)
	err := r.db.NewSelect().Model(model).Where("id = ?", id).Scan(ctx)
	if err != nil {
		return nil, err
	}
	return model.toDomain(), nil
}

func (r *sessionRepository) GetByRequestID(ctx context.Context, requestID string) ([]domain.Session, error) {
	var models []SessionModel
	err := r.db.NewSelect().Model(&models).Where("request_id = ?", requestID).Scan(ctx)
	if err != nil {
		return nil, err
	}
	result := make([]domain.Session, len(models))
	for i := range models {
		result[i] = *models[i].toDomain()
	}
	return result, nil
}

func (r *sessionRepository) ListActive(ctx context.Context) ([]domain.Session, error) {
	var models []SessionModel
	err := r.db.NewSelect().
		Model(&models).
		Where("expires_at > ?", time.Now()).
		Where("revoked_at IS NULL").
		Scan(ctx)
	if err != nil {
		return nil, err
	}
	result := make([]domain.Session, len(models))
	for i := range models {
		result[i] = *models[i].toDomain()
	}
	return result, nil
}

// ListActiveSince returns sessions that were active at any point after since,
// including ones that have since expired or been revoked.
func (r *sessionRepository) ListActiveSince(ctx context.Context, since time.Time) ([]domain.Session, error) {
	var models []SessionModel
	err := r.db.NewSelect().
		Model(&models).
		Where("expires_at > ?", since).
		WhereGroup(" AND ", func(q *bun.SelectQuery) *bun.SelectQuery {
			return q.Where("revoked_at IS NULL").WhereOr("revoked_at > ?", since)
		}).
		Scan(ctx)
	if err != nil {
		return nil, err
	}
	result := make([]domain.Session, len(models))
	for i := range models {
		result[i] = *models[i].toDomain()
	}
	return result, nil
}

func (r *sessionRepository) ListExpired(ctx context.Context) ([]domain.Session, error) {
	var models []SessionModel
	err := r.db.NewSelect().
		Model(&models).
		Where("expires_at <= ?", time.Now()).
		Where("revoked_at IS NULL").
		Scan(ctx)
	if err != nil {
		return nil, err
	}
	result := make([]domain.Session, len(models))
	for i := range models {
		result[i] = *models[i].toDomain()
	}
	return result, nil
}

func (r *sessionRepository) MarkRevoked(ctx context.Context, id string) error {
	now := time.Now()
	_, err := r.db.NewUpdate().
		Model((*SessionModel)(nil)).
		Set("revoked_at = ?", now).
		Where("id = ?", id).
		Exec(ctx)
	return err
}

func (r *sessionRepository) MarkExpiryWarned(ctx context.Context, ids []string, expiresAt time.Time) (bool, error) {
	res, err := r.db.NewUpdate().
		Model((*SessionModel)(nil)).
		Set("expiry_warned_for = ?", expiresAt).
		Where("id IN (?)", bun.List(ids)).
		Where("revoked_at IS NULL").
		Where("expires_at = ?", expiresAt).
		Exec(ctx)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}
