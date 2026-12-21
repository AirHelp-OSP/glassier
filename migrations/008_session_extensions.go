package migrations

import (
	"context"
	"fmt"

	"github.com/uptrace/bun"
)

func init() {
	Migrations.MustRegister(func(ctx context.Context, db *bun.DB) error {
		fmt.Println("Creating session extensions table...")

		_, err := db.NewRaw(`
			CREATE TABLE IF NOT EXISTS session_extensions (
				id TEXT PRIMARY KEY,
				request_id TEXT NOT NULL REFERENCES requests(id),
				requester_email TEXT NOT NULL,
				duration_ns BIGINT NOT NULL,
				status TEXT NOT NULL,
				decided_by TEXT NOT NULL DEFAULT '',
				created_at TIMESTAMP NOT NULL,
				updated_at TIMESTAMP NOT NULL,
				slack_channel_id TEXT NOT NULL DEFAULT '',
				slack_message_ts TEXT NOT NULL DEFAULT ''
			)
		`).Exec(ctx)
		if err != nil {
			return fmt.Errorf("create session_extensions: %w", err)
		}
		_, err = db.NewRaw(`CREATE UNIQUE INDEX IF NOT EXISTS idx_session_extensions_one_pending ON session_extensions (request_id) WHERE status = 'pending'`).Exec(ctx)
		if err != nil {
			return fmt.Errorf("create session_extensions pending index: %w", err)
		}
		return nil
	}, func(ctx context.Context, db *bun.DB) error {
		fmt.Println("Dropping session extensions table...")
		_, err := db.NewRaw(`DROP TABLE IF EXISTS session_extensions`).Exec(ctx)
		return err
	})
}
