package repository

import (
	"context"
	"strings"
	"time"

	"github.com/uptrace/bun"
	"glassier/internal/domain"
)

type requestRepository struct {
	db *bun.DB
}

func NewRequestRepository(db *bun.DB) RequestRepository {
	return &requestRepository{db: db}
}

func (r *requestRepository) Create(ctx context.Context, req *domain.Request) error {
	model := toRequestModel(req)
	_, err := r.db.NewInsert().Model(model).Exec(ctx)
	return err
}

func (r *requestRepository) GetByID(ctx context.Context, id string) (*domain.Request, error) {
	model := new(RequestModel)
	err := r.db.NewSelect().Model(model).Where("id = ?", id).Scan(ctx)
	if err != nil {
		return nil, err
	}
	return model.toDomain(), nil
}

func (r *requestRepository) UpdateStatus(ctx context.Context, id string, status domain.RequestStatus) error {
	_, err := r.db.NewUpdate().
		Model((*RequestModel)(nil)).
		Set("status = ?", string(status)).
		Set("updated_at = ?", time.Now()).
		Where("id = ?", id).
		Exec(ctx)
	return err
}

func (r *requestRepository) ListByStatus(ctx context.Context, status domain.RequestStatus) ([]domain.Request, error) {
	var models []RequestModel
	err := r.db.NewSelect().
		Model(&models).
		Where("status = ?", string(status)).
		OrderExpr("created_at DESC").
		Scan(ctx)
	if err != nil {
		return nil, err
	}
	result := make([]domain.Request, len(models))
	for i := range models {
		result[i] = *models[i].toDomain()
	}
	return result, nil
}

func (r *requestRepository) ListAll(ctx context.Context) ([]domain.Request, error) {
	var models []RequestModel
	err := r.db.NewSelect().Model(&models).OrderExpr("created_at DESC").Scan(ctx)
	if err != nil {
		return nil, err
	}
	result := make([]domain.Request, len(models))
	for i := range models {
		result[i] = *models[i].toDomain()
	}
	return result, nil
}

func (r *requestRepository) ListByRequesterEmail(ctx context.Context, email string) ([]domain.Request, error) {
	var models []RequestModel
	err := r.db.NewSelect().
		Model(&models).
		Where("requester_email = ?", email).
		OrderExpr("created_at DESC").
		Scan(ctx)
	if err != nil {
		return nil, err
	}
	result := make([]domain.Request, len(models))
	for i := range models {
		result[i] = *models[i].toDomain()
	}
	return result, nil
}

// ListPage returns one page of requests matching filter, newest first, and
// the total number of matches.
var likeEscaper = strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`)

func (r *requestRepository) ListPage(ctx context.Context, filter RequestFilter, limit, offset int) ([]domain.Request, int, error) {
	var models []RequestModel
	q := r.db.NewSelect().Model(&models)
	if filter.RequesterEmail != "" || len(filter.PolicyNames) > 0 {
		q = q.WhereGroup(" AND ", func(q *bun.SelectQuery) *bun.SelectQuery {
			if filter.RequesterEmail != "" {
				q = q.WhereOr("requester_email = ?", filter.RequesterEmail)
			}
			if len(filter.PolicyNames) > 0 {
				q = q.WhereOr("policy_name IN (?)", bun.List(filter.PolicyNames))
			}
			return q
		})
	}
	if filter.Status != "" {
		q = q.Where("status = ?", filter.Status)
	}
	if query := strings.TrimSpace(filter.Query); query != "" {
		like := "%" + likeEscaper.Replace(strings.ToLower(query)) + "%"
		q = q.WhereGroup(" AND ", func(q *bun.SelectQuery) *bun.SelectQuery {
			for _, col := range []string{"id", "policy_name", "requester_slack", "requester_email", "reason"} {
				q = q.WhereOr(`LOWER(?) LIKE ? ESCAPE '\'`, bun.Ident(col), like)
			}
			return q
		})
	}
	total, err := q.OrderExpr("created_at DESC, id DESC").Limit(limit).Offset(offset).ScanAndCount(ctx)
	if err != nil {
		return nil, 0, err
	}
	result := make([]domain.Request, len(models))
	for i := range models {
		result[i] = *models[i].toDomain()
	}
	return result, total, nil
}
