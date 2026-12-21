package repository

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/uptrace/bun"
	"glassier/internal/domain"
)

type extensionRepository struct {
	db *bun.DB
}

func NewExtensionRepository(db *bun.DB) ExtensionRepository {
	return &extensionRepository{db: db}
}

func (r *extensionRepository) Create(ctx context.Context, ext *domain.Extension) error {
	_, err := r.db.NewInsert().Model(toExtensionModel(ext)).Exec(ctx)
	return err
}

func (r *extensionRepository) GetByID(ctx context.Context, id string) (*domain.Extension, error) {
	model := new(ExtensionModel)
	if err := r.db.NewSelect().Model(model).Where("id = ?", id).Scan(ctx); err != nil {
		return nil, err
	}
	return model.toDomain(), nil
}

func (r *extensionRepository) GetPendingByRequestID(ctx context.Context, requestID string) (*domain.Extension, error) {
	model := new(ExtensionModel)
	err := r.db.NewSelect().
		Model(model).
		Where("request_id = ?", requestID).
		Where("status = ?", string(domain.ExtensionStatusPending)).
		Limit(1).
		Scan(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return model.toDomain(), nil
}

// ErrExtensionDecided is returned when an extension is no longer pending.
var ErrExtensionDecided = errors.New("this extension has already been decided")

// ErrSessionChanged is returned when a session ended or its expiry moved before
// the extension could be applied.
var ErrSessionChanged = errors.New("a session ended or changed before the extension could be applied, try again")

func (r *extensionRepository) Deny(ctx context.Context, id string, decidedBy string) error {
	return claimPending(ctx, r.db, id, domain.ExtensionStatusDenied, decidedBy)
}

func (r *extensionRepository) Approve(ctx context.Context, id string, decidedBy string, expiries map[string]ExpiryChange) error {
	return r.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if err := claimPending(ctx, tx, id, domain.ExtensionStatusApproved, decidedBy); err != nil {
			return err
		}
		now := time.Now()
		for sessionID, change := range expiries {
			res, err := tx.NewUpdate().
				Model((*SessionModel)(nil)).
				Set("expires_at = ?", change.To).
				Where("id = ?", sessionID).
				Where("revoked_at IS NULL").
				Where("expires_at = ?", change.From).
				Where("expires_at > ?", now).
				Exec(ctx)
			if err != nil {
				return err
			}
			if n, err := res.RowsAffected(); err != nil || n != 1 {
				return ErrSessionChanged
			}
		}
		return nil
	})
}

func claimPending(ctx context.Context, db bun.IDB, id string, status domain.ExtensionStatus, decidedBy string) error {
	res, err := db.NewUpdate().
		Model((*ExtensionModel)(nil)).
		Set("status = ?", string(status)).
		Set("decided_by = ?", decidedBy).
		Set("updated_at = ?", time.Now()).
		Where("id = ?", id).
		Where("status = ?", string(domain.ExtensionStatusPending)).
		Exec(ctx)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		return ErrExtensionDecided
	}
	return nil
}
