package repository_test

import (
	"context"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/uptrace/bun"
	"glassier/internal/domain"
	"glassier/internal/repository"
)

var _ = Describe("NotificationPreferenceRepository", func() {
	var (
		db   *bun.DB
		repo repository.NotificationPreferenceRepository
		ctx  context.Context
	)

	BeforeEach(func() {
		db = setupTestDB()
		repo = repository.NewNotificationPreferenceRepository(db)
		ctx = context.Background()
	})

	AfterEach(func() {
		db.Close()
	})

	It("has every event off for a user who never saved preferences", func() {
		prefs, err := repo.Get(ctx, "alice@example.com")
		Expect(err).NotTo(HaveOccurred())
		Expect(prefs).To(BeEmpty())
	})

	It("stores preferences per user, whatever the email's case", func() {
		Expect(repo.Save(ctx, "Alice@Example.com", domain.NotificationPreferences{
			domain.NotifyMySessionStarted:   true,
			domain.NotifyTeamApprovalNeeded: true,
			domain.NotifyMySessionEnded:     false,
		})).To(Succeed())
		Expect(repo.Save(ctx, "bob@example.com", domain.NotificationPreferences{domain.NotifyMySessionEnded: true})).To(Succeed())

		prefs, err := repo.Get(ctx, "alice@example.com")
		Expect(err).NotTo(HaveOccurred())
		Expect(prefs).To(Equal(domain.NotificationPreferences{
			domain.NotifyMySessionStarted:   true,
			domain.NotifyTeamApprovalNeeded: true,
		}))
	})

	It("lists the users who opted into an event", func() {
		Expect(repo.Save(ctx, "Alice@Example.com", domain.NotificationPreferences{domain.NotifyTeamSessionEnded: true})).To(Succeed())
		Expect(repo.Save(ctx, "bob@example.com", domain.NotificationPreferences{domain.NotifyTeamSessionEnded: true, domain.NotifyMySessionEnded: true})).To(Succeed())
		Expect(repo.Save(ctx, "carol@example.com", domain.NotificationPreferences{domain.NotifyMySessionEnded: true})).To(Succeed())

		Expect(repo.ListSubscribers(ctx, domain.NotifyTeamSessionEnded)).To(ConsistOf("alice@example.com", "bob@example.com"))
		Expect(repo.ListSubscribers(ctx, domain.NotifyTeamSessionStarted)).To(BeEmpty())
	})

	It("replaces the previous choice on save", func() {
		Expect(repo.Save(ctx, "alice@example.com", domain.NotificationPreferences{domain.NotifyMySessionStarted: true})).To(Succeed())
		Expect(repo.Save(ctx, "alice@example.com", domain.NotificationPreferences{domain.NotifyMySessionEnded: true})).To(Succeed())

		prefs, err := repo.Get(ctx, "alice@example.com")
		Expect(err).NotTo(HaveOccurred())
		Expect(prefs).To(Equal(domain.NotificationPreferences{domain.NotifyMySessionEnded: true}))

		Expect(repo.Save(ctx, "alice@example.com", domain.NotificationPreferences{})).To(Succeed())
		prefs, err = repo.Get(ctx, "alice@example.com")
		Expect(err).NotTo(HaveOccurred())
		Expect(prefs).To(BeEmpty())
	})
})
