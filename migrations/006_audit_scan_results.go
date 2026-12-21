package migrations

import (
	"context"
	"fmt"

	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect"
)

func init() {
	Migrations.MustRegister(func(ctx context.Context, db *bun.DB) error {
		fmt.Println("Creating audit scan tables...")

		var idType, fkIntType string
		switch db.Dialect().Name() {
		case dialect.PG:
			idType = "BIGSERIAL PRIMARY KEY"
			fkIntType = "BIGINT"
		default:
			idType = "INTEGER PRIMARY KEY AUTOINCREMENT"
			fkIntType = "INTEGER"
		}

		_, err := db.NewRaw(fmt.Sprintf(`
			CREATE TABLE IF NOT EXISTS audit_scan_results (
				id %s,
				scanned_at TIMESTAMP NOT NULL,
				total_users INTEGER NOT NULL DEFAULT 0,
				total_assignments INTEGER NOT NULL DEFAULT 0
			)
		`, idType)).Exec(ctx)
		if err != nil {
			return fmt.Errorf("create audit_scan_results: %w", err)
		}

		_, err = db.NewRaw(fmt.Sprintf(`
			CREATE TABLE IF NOT EXISTS audit_scan_assignments (
				id %s,
				scan_result_id %s NOT NULL REFERENCES audit_scan_results(id) ON DELETE CASCADE,
				user_id TEXT NOT NULL,
				user_display_name TEXT NOT NULL,
				user_email TEXT NOT NULL,
				permission_set_arn TEXT NOT NULL,
				permission_set_name TEXT NOT NULL,
				account_id TEXT NOT NULL
			)
		`, idType, fkIntType)).Exec(ctx)
		if err != nil {
			return fmt.Errorf("create audit_scan_assignments: %w", err)
		}

		return nil
	}, func(ctx context.Context, db *bun.DB) error {
		fmt.Println("Dropping audit scan tables...")
		for _, table := range []string{"audit_scan_assignments", "audit_scan_results"} {
			if _, err := db.NewRaw(fmt.Sprintf("DROP TABLE IF EXISTS %s", table)).Exec(ctx); err != nil {
				return err
			}
		}
		return nil
	})
}
