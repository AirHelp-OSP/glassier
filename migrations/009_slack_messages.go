package migrations

import (
	"context"
	"fmt"

	"github.com/uptrace/bun"
)

func init() {
	Migrations.MustRegister(func(ctx context.Context, db *bun.DB) error {
		fmt.Println("Moving Slack message references to slack_messages...")

		stmts := []string{
			`CREATE TABLE IF NOT EXISTS slack_messages (
				subject_id TEXT NOT NULL,
				channel_id TEXT NOT NULL,
				message_ts TEXT NOT NULL,
				created_at TIMESTAMP NOT NULL,
				PRIMARY KEY (channel_id, message_ts)
			)`,
			`CREATE INDEX IF NOT EXISTS idx_slack_messages_subject_id ON slack_messages (subject_id)`,
			`INSERT INTO slack_messages (subject_id, channel_id, message_ts, created_at)
				SELECT id, slack_channel_id, slack_message_ts, created_at FROM requests
				WHERE slack_channel_id <> '' AND slack_message_ts <> ''`,
			`INSERT INTO slack_messages (subject_id, channel_id, message_ts, created_at)
				SELECT id, slack_channel_id, slack_message_ts, created_at FROM session_extensions
				WHERE slack_channel_id <> '' AND slack_message_ts <> ''`,
			`ALTER TABLE requests DROP COLUMN slack_channel_id`,
			`ALTER TABLE requests DROP COLUMN slack_message_ts`,
			`ALTER TABLE session_extensions DROP COLUMN slack_channel_id`,
			`ALTER TABLE session_extensions DROP COLUMN slack_message_ts`,
		}
		for _, stmt := range stmts {
			if _, err := db.NewRaw(stmt).Exec(ctx); err != nil {
				return fmt.Errorf("slack_messages migration: %w", err)
			}
		}
		return nil
	}, func(ctx context.Context, db *bun.DB) error {
		fmt.Println("Restoring Slack message reference columns...")

		stmts := []string{
			`ALTER TABLE requests ADD COLUMN slack_channel_id TEXT NOT NULL DEFAULT ''`,
			`ALTER TABLE requests ADD COLUMN slack_message_ts TEXT NOT NULL DEFAULT ''`,
			`ALTER TABLE session_extensions ADD COLUMN slack_channel_id TEXT NOT NULL DEFAULT ''`,
			`ALTER TABLE session_extensions ADD COLUMN slack_message_ts TEXT NOT NULL DEFAULT ''`,
			`DROP TABLE IF EXISTS slack_messages`,
		}
		for _, stmt := range stmts {
			if _, err := db.NewRaw(stmt).Exec(ctx); err != nil {
				return fmt.Errorf("revert slack_messages migration: %w", err)
			}
		}
		return nil
	})
}
