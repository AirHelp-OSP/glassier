package migrations

import (
	"context"
	"fmt"

	"github.com/uptrace/bun"
)

func init() {
	Migrations.MustRegister(func(ctx context.Context, db *bun.DB) error {
		fmt.Println("Adding Slack message reference to requests...")

		_, err := db.NewRaw(`ALTER TABLE requests ADD COLUMN slack_channel_id TEXT NOT NULL DEFAULT ''`).Exec(ctx)
		if err != nil {
			return fmt.Errorf("add slack_channel_id to requests: %w", err)
		}

		_, err = db.NewRaw(`ALTER TABLE requests ADD COLUMN slack_message_ts TEXT NOT NULL DEFAULT ''`).Exec(ctx)
		if err != nil {
			return fmt.Errorf("add slack_message_ts to requests: %w", err)
		}

		return nil
	}, func(ctx context.Context, db *bun.DB) error {
		fmt.Println("Reverting Slack message reference migration...")

		_, err := db.NewRaw(`ALTER TABLE requests DROP COLUMN slack_channel_id`).Exec(ctx)
		if err != nil {
			return fmt.Errorf("drop slack_channel_id from requests: %w", err)
		}
		_, err = db.NewRaw(`ALTER TABLE requests DROP COLUMN slack_message_ts`).Exec(ctx)
		if err != nil {
			return fmt.Errorf("drop slack_message_ts from requests: %w", err)
		}
		return nil
	})
}
