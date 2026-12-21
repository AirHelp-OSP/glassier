package repository_test

import (
	"context"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/uptrace/bun"
	"glassier/internal/domain"
	"glassier/internal/repository"
)

var _ = Describe("SlackMessageRepository", func() {
	var (
		db   *bun.DB
		repo repository.SlackMessageRepository
		ctx  context.Context
	)

	BeforeEach(func() {
		db = setupTestDB()
		repo = repository.NewSlackMessageRepository(db)
		ctx = context.Background()
	})

	AfterEach(func() {
		db.Close()
	})

	It("lists every message posted about a subject", func() {
		Expect(repo.Add(ctx, domain.SlackMessage{SubjectID: "req-1", ChannelID: "D1", MessageTS: "1.1"})).To(Succeed())
		Expect(repo.Add(ctx, domain.SlackMessage{SubjectID: "req-1", ChannelID: "D2", MessageTS: "1.2"})).To(Succeed())
		Expect(repo.Add(ctx, domain.SlackMessage{SubjectID: "req-2", ChannelID: "D1", MessageTS: "1.3"})).To(Succeed())

		msgs, err := repo.ListBySubject(ctx, "req-1")
		Expect(err).NotTo(HaveOccurred())
		Expect(msgs).To(ConsistOf(
			domain.SlackMessage{SubjectID: "req-1", ChannelID: "D1", MessageTS: "1.1"},
			domain.SlackMessage{SubjectID: "req-1", ChannelID: "D2", MessageTS: "1.2"},
		))
	})
})
