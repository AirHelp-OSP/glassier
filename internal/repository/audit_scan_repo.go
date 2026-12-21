package repository

import (
	"context"
	"database/sql"
	"errors"

	"github.com/uptrace/bun"
	"glassier/internal/domain"
)

type auditScanRepository struct {
	db *bun.DB
}

func NewAuditScanRepository(db *bun.DB) AuditScanRepository {
	return &auditScanRepository{db: db}
}

func (r *auditScanRepository) SaveResult(ctx context.Context, result *domain.AuditScanResult) error {
	return r.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if _, err := tx.NewDelete().TableExpr("audit_scan_assignments").Where("1=1").Exec(ctx); err != nil {
			return err
		}
		if _, err := tx.NewDelete().TableExpr("audit_scan_results").Where("1=1").Exec(ctx); err != nil {
			return err
		}

		model := &AuditScanResultModel{
			ScannedAt:        result.ScannedAt,
			TotalUsers:       result.TotalUsers,
			TotalAssignments: result.TotalAssignments,
		}
		if _, err := tx.NewInsert().Model(model).Exec(ctx); err != nil {
			return err
		}

		if len(result.Assignments) == 0 {
			return nil
		}
		assignments := make([]AuditScanAssignmentModel, len(result.Assignments))
		for i, a := range result.Assignments {
			assignments[i] = AuditScanAssignmentModel{
				ScanResultID:      model.ID,
				UserID:            a.UserID,
				UserDisplayName:   a.UserDisplayName,
				UserEmail:         a.UserEmail,
				PermissionSetARN:  a.PermissionSetARN,
				PermissionSetName: a.PermissionSetName,
				AccountID:         a.AccountID,
				AccountName:       a.AccountName,
			}
		}
		if _, err := tx.NewInsert().Model(&assignments).Exec(ctx); err != nil {
			return err
		}

		return nil
	})
}

func (r *auditScanRepository) GetLatest(ctx context.Context) (*domain.AuditScanResult, error) {
	var model AuditScanResultModel
	err := r.db.NewSelect().
		Model(&model).
		OrderExpr("id DESC").
		Limit(1).
		Scan(ctx)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}

	var assignmentModels []AuditScanAssignmentModel
	err = r.db.NewSelect().
		Model(&assignmentModels).
		Where("scan_result_id = ?", model.ID).
		OrderExpr("id ASC").
		Scan(ctx)
	if err != nil {
		return nil, err
	}

	assignments := make([]domain.DirectAssignment, len(assignmentModels))
	for i := range assignmentModels {
		assignments[i] = assignmentModels[i].toDomain()
	}

	return model.toDomain(assignments), nil
}
