package migrations

import (
	"context"
	"fmt"

	"github.com/uptrace/bun"
	"github.com/uptrace/bun/migrate"
)

var Migrations = migrate.NewMigrations()

func init() {
	Migrations.MustRegister(func(ctx context.Context, db *bun.DB) error {
		fmt.Println("Creating initial tables...")

		_, err := db.NewRaw(`
			CREATE TABLE IF NOT EXISTS requests (
				id TEXT PRIMARY KEY,
				policy_name TEXT NOT NULL,
				requester_slack TEXT NOT NULL,
				requester_aws_identity TEXT NOT NULL,
				requested_duration_ns BIGINT NOT NULL,
				status TEXT NOT NULL DEFAULT 'pending',
				reason TEXT NOT NULL DEFAULT '',
				created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
				updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
			)
		`).Exec(ctx)
		if err != nil {
			return err
		}

		_, err = db.NewRaw(`
			CREATE TABLE IF NOT EXISTS sessions (
				id TEXT PRIMARY KEY,
				request_id TEXT NOT NULL REFERENCES requests(id),
				role_arn TEXT NOT NULL,
				created_role_id TEXT NOT NULL,
				starts_at TIMESTAMP NOT NULL,
				expires_at TIMESTAMP NOT NULL,
				revoked_at TIMESTAMP
			)
		`).Exec(ctx)
		if err != nil {
			return err
		}

		_, err = db.NewRaw(`
			CREATE TABLE IF NOT EXISTS audit_logs (
				id TEXT PRIMARY KEY,
				request_id TEXT NOT NULL,
				action TEXT NOT NULL,
				actor TEXT NOT NULL,
				details TEXT NOT NULL DEFAULT '',
				created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
			)
		`).Exec(ctx)

		return err
	}, func(ctx context.Context, db *bun.DB) error {
		fmt.Println("Dropping initial tables...")
		for _, table := range []string{"audit_logs", "sessions", "requests"} {
			if _, err := db.NewRaw(fmt.Sprintf("DROP TABLE IF EXISTS %s", table)).Exec(ctx); err != nil {
				return err
			}
		}
		return nil
	})
}
