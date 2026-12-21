package migrations

import (
	"context"
	"fmt"

	"github.com/uptrace/bun"
)

func init() {
	Migrations.MustRegister(func(ctx context.Context, db *bun.DB) error {
		fmt.Println("Creating notification_preferences...")

		stmts := []string{
			`CREATE TABLE IF NOT EXISTS notification_preferences (
				user_email TEXT NOT NULL,
				event TEXT NOT NULL,
				PRIMARY KEY (user_email, event)
			)`,
			`ALTER TABLE sessions ADD COLUMN expiry_warned_for TIMESTAMP`,
		}
		for _, stmt := range stmts {
			if _, err := db.NewRaw(stmt).Exec(ctx); err != nil {
				return fmt.Errorf("notification_preferences migration: %w", err)
			}
		}
		return nil
	}, func(ctx context.Context, db *bun.DB) error {
		fmt.Println("Dropping notification_preferences...")

		stmts := []string{
			`ALTER TABLE sessions DROP COLUMN expiry_warned_for`,
			`DROP TABLE IF EXISTS notification_preferences`,
		}
		for _, stmt := range stmts {
			if _, err := db.NewRaw(stmt).Exec(ctx); err != nil {
				return fmt.Errorf("revert notification_preferences migration: %w", err)
			}
		}
		return nil
	})
}
