package migrations

import (
	"context"
	"fmt"

	"github.com/uptrace/bun"
)

func init() {
	Migrations.MustRegister(func(ctx context.Context, db *bun.DB) error {
		fmt.Println("Migrating to Identity Center schema...")

		_, err := db.NewRaw(`ALTER TABLE requests RENAME COLUMN requester_aws_identity TO requester_email`).Exec(ctx)
		if err != nil {
			return fmt.Errorf("rename requester_aws_identity: %w", err)
		}

		_, err = db.NewRaw(`ALTER TABLE sessions RENAME COLUMN role_arn TO group_name`).Exec(ctx)
		if err != nil {
			return fmt.Errorf("rename role_arn: %w", err)
		}

		_, err = db.NewRaw(`ALTER TABLE sessions RENAME COLUMN created_role_id TO membership_id`).Exec(ctx)
		if err != nil {
			return fmt.Errorf("rename created_role_id: %w", err)
		}

		return nil
	}, func(ctx context.Context, db *bun.DB) error {
		fmt.Println("Reverting Identity Center schema migration...")

		_, err := db.NewRaw(`ALTER TABLE requests RENAME COLUMN requester_email TO requester_aws_identity`).Exec(ctx)
		if err != nil {
			return err
		}

		_, err = db.NewRaw(`ALTER TABLE sessions RENAME COLUMN group_name TO role_arn`).Exec(ctx)
		if err != nil {
			return err
		}

		_, err = db.NewRaw(`ALTER TABLE sessions RENAME COLUMN membership_id TO created_role_id`).Exec(ctx)
		if err != nil {
			return err
		}

		return nil
	})
}
