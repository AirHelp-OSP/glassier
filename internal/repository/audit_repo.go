package repository

import (
	"context"

	"github.com/uptrace/bun"
	"glassier/internal/domain"
)

type auditLogRepository struct {
	db *bun.DB
}

func NewAuditLogRepository(db *bun.DB) AuditLogRepository {
	return &auditLogRepository{db: db}
}

func (r *auditLogRepository) Create(ctx context.Context, log *domain.AuditLog) error {
	model := toAuditLogModel(log)
	_, err := r.db.NewInsert().Model(model).Exec(ctx)
	return err
}

func (r *auditLogRepository) ListByRequestID(ctx context.Context, requestID string) ([]domain.AuditLog, error) {
	var models []AuditLogModel
	err := r.db.NewSelect().
		Model(&models).
		Where("request_id = ?", requestID).
		Order("created_at ASC").
		Scan(ctx)
	if err != nil {
		return nil, err
	}
	result := make([]domain.AuditLog, len(models))
	for i := range models {
		result[i] = *models[i].toDomain()
	}
	return result, nil
}

func (r *auditLogRepository) ListAll(ctx context.Context) ([]domain.AuditLog, error) {
	var models []AuditLogModel
	err := r.db.NewSelect().Model(&models).Scan(ctx)
	if err != nil {
		return nil, err
	}
	result := make([]domain.AuditLog, len(models))
	for i := range models {
		result[i] = *models[i].toDomain()
	}
	return result, nil
}
