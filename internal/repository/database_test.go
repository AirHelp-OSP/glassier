package repository_test

import (
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"glassier/internal/config"
	"glassier/internal/repository"
)

var _ = Describe("NewDatabase", func() {
	Describe("SQLite", func() {
		It("creates a database with SQLite dialect for file: URLs", func() {
			cfg := &config.Config{DatabaseURL: "file::memory:?cache=shared"}
			db, err := repository.NewDatabase(cfg)
			Expect(err).NotTo(HaveOccurred())
			defer db.Close()

			Expect(db.Dialect().Name().String()).To(Equal("sqlite"))
		})

		It("creates a database with SQLite dialect for default file path", func() {
			cfg := &config.Config{DatabaseURL: "file:test.db"}
			db, err := repository.NewDatabase(cfg)
			Expect(err).NotTo(HaveOccurred())
			defer db.Close()

			Expect(db.Dialect().Name().String()).To(Equal("sqlite"))
		})
	})

	Describe("PostgreSQL", func() {
		It("creates a database with PostgreSQL dialect for postgres:// URLs", func() {
			cfg := &config.Config{DatabaseURL: "postgres://user:pass@localhost:5432/glassier?sslmode=disable"} //nolint:gosec
			db, err := repository.NewDatabase(cfg)
			Expect(err).NotTo(HaveOccurred())
			defer db.Close()

			Expect(db.Dialect().Name().String()).To(Equal("pg"))
		})

		It("creates a database with PostgreSQL dialect for postgresql:// URLs", func() {
			cfg := &config.Config{DatabaseURL: "postgresql://user:pass@localhost:5432/glassier?sslmode=disable"} //nolint:gosec
			db, err := repository.NewDatabase(cfg)
			Expect(err).NotTo(HaveOccurred())
			defer db.Close()

			Expect(db.Dialect().Name().String()).To(Equal("pg"))
		})
	})
})
