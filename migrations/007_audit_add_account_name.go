package migrations

import (
	"context"
	"fmt"

	"github.com/uptrace/bun"
)

func init() {
	Migrations.MustRegister(func(ctx context.Context, db *bun.DB) error {
		fmt.Println("Adding account_name to audit_scan_assignments...")
		_, err := db.NewRaw(`ALTER TABLE audit_scan_assignments ADD COLUMN account_name TEXT NOT NULL DEFAULT ''`).Exec(ctx)
		if err != nil {
			return fmt.Errorf("add account_name column: %w", err)
		}
		return nil
	}, func(ctx context.Context, db *bun.DB) error {
		fmt.Println("Removing account_name from audit_scan_assignments...")
		_, err := db.NewRaw(`ALTER TABLE audit_scan_assignments DROP COLUMN account_name`).Exec(ctx)
		return err
	})
}
