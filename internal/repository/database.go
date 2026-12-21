package repository

import (
	"database/sql"
	"fmt"
	"strings"

	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/pgdialect"
	"github.com/uptrace/bun/dialect/sqlitedialect"
	"github.com/uptrace/bun/driver/pgdriver"
	"github.com/uptrace/bun/driver/sqliteshim"
	"github.com/uptrace/bun/extra/bunotel"
	"glassier/internal/config"
)

func NewDatabase(cfg *config.Config) (*bun.DB, error) {
	switch dbScheme(cfg.DatabaseURL) {
	case "postgres":
		sqldb := sql.OpenDB(pgdriver.NewConnector(pgdriver.WithDSN(cfg.DatabaseURL)))
		db := bun.NewDB(sqldb, pgdialect.New())
		db.AddQueryHook(bunotel.NewQueryHook(bunotel.WithDBName("glassier")))
		return db, nil
	case "sqlite":
		sqldb, err := sql.Open(sqliteshim.ShimName, cfg.DatabaseURL)
		if err != nil {
			return nil, fmt.Errorf("open sqlite: %w", err)
		}
		db := bun.NewDB(sqldb, sqlitedialect.New())
		db.AddQueryHook(bunotel.NewQueryHook(bunotel.WithDBName("glassier")))
		return db, nil
	default:
		return nil, fmt.Errorf("unsupported database URL scheme in %q", cfg.DatabaseURL)
	}
}

func dbScheme(url string) string {
	switch {
	case strings.HasPrefix(url, "postgres://"), strings.HasPrefix(url, "postgresql://"):
		return "postgres"
	case strings.HasPrefix(url, "file:"), !strings.Contains(url, "://"):
		return "sqlite"
	default:
		return ""
	}
}
