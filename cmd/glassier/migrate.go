package main

import (
	"context"
	"fmt"

	"github.com/spf13/cobra"
	"github.com/uptrace/bun/migrate"
	"glassier/internal/config"
	"glassier/internal/repository"
	"glassier/migrations"
)

var migrateCmd = &cobra.Command{
	Use:   "migrate",
	Short: "Run database migrations",
	RunE: func(cmd *cobra.Command, args []string) error {
		cfg, err := config.Load()
		if err != nil {
			return err
		}

		db, err := repository.NewDatabase(cfg)
		if err != nil {
			return err
		}
		defer db.Close()

		migrator := migrate.NewMigrator(db, migrations.Migrations)

		ctx := context.Background()
		if err := migrator.Init(ctx); err != nil {
			return err
		}

		group, err := migrator.Migrate(ctx)
		if err != nil {
			return err
		}

		if group.IsZero() {
			fmt.Println("No new migrations to run (database is up to date)")
		} else {
			fmt.Printf("Migrated to %s\n", group)
		}

		return nil
	},
}

func init() {
	rootCmd.AddCommand(migrateCmd)
}
