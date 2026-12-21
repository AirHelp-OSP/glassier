package migrations

import (
	"context"
	"fmt"

	"github.com/uptrace/bun"
)

func init() {
	Migrations.MustRegister(func(ctx context.Context, db *bun.DB) error {
		fmt.Println("Migrating to permission set schema...")

		// Add permission set columns to requests
		_, err := db.NewRaw(`ALTER TABLE requests ADD COLUMN permission_set_arn TEXT NOT NULL DEFAULT ''`).Exec(ctx)
		if err != nil {
			return fmt.Errorf("add permission_set_arn to requests: %w", err)
		}

		_, err = db.NewRaw(`ALTER TABLE requests ADD COLUMN permission_set_name TEXT NOT NULL DEFAULT ''`).Exec(ctx)
		if err != nil {
			return fmt.Errorf("add permission_set_name to requests: %w", err)
		}

		// Rename sessions columns for permission set model
		_, err = db.NewRaw(`ALTER TABLE sessions RENAME COLUMN group_name TO permission_set_arn`).Exec(ctx)
		if err != nil {
			return fmt.Errorf("rename group_name to permission_set_arn: %w", err)
		}

		_, err = db.NewRaw(`ALTER TABLE sessions RENAME COLUMN membership_id TO principal_id`).Exec(ctx)
		if err != nil {
			return fmt.Errorf("rename membership_id to principal_id: %w", err)
		}

		_, err = db.NewRaw(`ALTER TABLE sessions ADD COLUMN account_id TEXT NOT NULL DEFAULT ''`).Exec(ctx)
		if err != nil {
			return fmt.Errorf("add account_id to sessions: %w", err)
		}

		return nil
	}, func(ctx context.Context, db *bun.DB) error {
		fmt.Println("Reverting permission set schema migration...")

		_, err := db.NewRaw(`ALTER TABLE sessions DROP COLUMN account_id`).Exec(ctx)
		if err != nil {
			return err
		}

		_, err = db.NewRaw(`ALTER TABLE sessions RENAME COLUMN principal_id TO membership_id`).Exec(ctx)
		if err != nil {
			return err
		}

		_, err = db.NewRaw(`ALTER TABLE sessions RENAME COLUMN permission_set_arn TO group_name`).Exec(ctx)
		if err != nil {
			return err
		}

		_, err = db.NewRaw(`ALTER TABLE requests DROP COLUMN permission_set_name`).Exec(ctx)
		if err != nil {
			return err
		}

		_, err = db.NewRaw(`ALTER TABLE requests DROP COLUMN permission_set_arn`).Exec(ctx)
		if err != nil {
			return err
		}

		return nil
	})
}
