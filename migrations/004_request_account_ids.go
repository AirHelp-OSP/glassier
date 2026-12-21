package migrations

import (
	"context"
	"fmt"

	"github.com/uptrace/bun"
)

func init() {
	Migrations.MustRegister(func(ctx context.Context, db *bun.DB) error {
		fmt.Println("Adding account_ids to requests...")

		_, err := db.NewRaw(`ALTER TABLE requests ADD COLUMN account_ids TEXT NOT NULL DEFAULT ''`).Exec(ctx)
		if err != nil {
			return fmt.Errorf("add account_ids to requests: %w", err)
		}

		return nil
	}, func(ctx context.Context, db *bun.DB) error {
		fmt.Println("Reverting account_ids migration...")

		_, err := db.NewRaw(`ALTER TABLE requests DROP COLUMN account_ids`).Exec(ctx)
		return err
	})
}
