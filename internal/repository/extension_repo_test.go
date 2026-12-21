package repository_test

import (
	"context"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/uptrace/bun"
	"glassier/internal/domain"
	"glassier/internal/repository"
)

var _ = Describe("ExtensionRepository", func() {
	var (
		db   *bun.DB
		repo repository.ExtensionRepository
		ctx  context.Context
	)

	BeforeEach(func() {
		db = setupTestDB()
		repo = repository.NewExtensionRepository(db)
		ctx = context.Background()
		now := time.Now()
		Expect(repository.NewRequestRepository(db).Create(ctx, &domain.Request{
			ID: "req-ext", PolicyName: "p", RequesterEmail: "a@example.com", Status: domain.RequestStatusActive, CreatedAt: now, UpdatedAt: now,
		})).To(Succeed())
	})

	AfterEach(func() {
		db.Close()
	})

	It("finds the pending extension of a request until it is decided", func() {
		pending, err := repo.GetPendingByRequestID(ctx, "req-ext")
		Expect(err).NotTo(HaveOccurred())
		Expect(pending).To(BeNil())

		now := time.Now().Truncate(time.Millisecond)
		Expect(repo.Create(ctx, &domain.Extension{
			ID: "ext-1", RequestID: "req-ext", RequesterEmail: "a@example.com", Duration: 30 * time.Minute,
			Status: domain.ExtensionStatusPending, CreatedAt: now, UpdatedAt: now,
		})).To(Succeed())

		pending, err = repo.GetPendingByRequestID(ctx, "req-ext")
		Expect(err).NotTo(HaveOccurred())
		Expect(pending.ID).To(Equal("ext-1"))
		Expect(pending.Duration).To(Equal(30 * time.Minute))

		Expect(repo.Approve(ctx, "ext-1", "boss@example.com", nil)).To(Succeed())

		pending, err = repo.GetPendingByRequestID(ctx, "req-ext")
		Expect(err).NotTo(HaveOccurred())
		Expect(pending).To(BeNil())

		got, err := repo.GetByID(ctx, "ext-1")
		Expect(err).NotTo(HaveOccurred())
		Expect(got.Status).To(Equal(domain.ExtensionStatusApproved))
		Expect(got.DecidedBy).To(Equal("boss@example.com"))
	})

	Describe("deciding", func() {
		var sessions repository.SessionRepository
		var expiresAt time.Time

		BeforeEach(func() {
			sessions = repository.NewSessionRepository(db)
			until := time.Now().Add(time.Hour)
			for _, id := range []string{"s-1", "s-2"} {
				Expect(sessions.Create(ctx, &domain.Session{
					ID: id, RequestID: "req-ext", StartsAt: time.Now(), ExpiresAt: until,
				})).To(Succeed())
			}
			stored, err := sessions.GetByID(ctx, "s-1")
			Expect(err).NotTo(HaveOccurred())
			expiresAt = stored.ExpiresAt
			Expect(repo.Create(ctx, &domain.Extension{
				ID: "ext-2", RequestID: "req-ext", RequesterEmail: "a@example.com", Duration: 30 * time.Minute,
				Status: domain.ExtensionStatusPending, CreatedAt: time.Now(), UpdatedAt: time.Now(),
			})).To(Succeed())
		})

		expiry := func(id string) time.Time {
			s, err := sessions.GetByID(ctx, id)
			Expect(err).NotTo(HaveOccurred())
			return s.ExpiresAt
		}
		later := func() map[string]repository.ExpiryChange {
			change := repository.ExpiryChange{From: expiresAt, To: expiresAt.Add(30 * time.Minute)}
			return map[string]repository.ExpiryChange{"s-1": change, "s-2": change}
		}

		It("extends every live session and approves in one step", func() {
			Expect(repo.Approve(ctx, "ext-2", "boss@example.com", later())).To(Succeed())
			Expect(expiry("s-1")).To(BeTemporally("==", expiresAt.Add(30*time.Minute)))
			Expect(expiry("s-2")).To(BeTemporally("==", expiresAt.Add(30*time.Minute)))
		})

		It("refuses to approve an extension that was already cancelled", func() {
			Expect(repo.Deny(ctx, "ext-2", "a@example.com")).To(Succeed())
			Expect(repo.Approve(ctx, "ext-2", "boss@example.com", later())).To(MatchError(repository.ErrExtensionDecided))
			Expect(expiry("s-1")).To(BeTemporally("==", expiresAt))
			Expect(repo.Deny(ctx, "ext-2", "a@example.com")).To(MatchError(repository.ErrExtensionDecided))
		})

		It("rolls everything back when a session was revoked meanwhile", func() {
			Expect(sessions.MarkRevoked(ctx, "s-2")).To(Succeed())
			Expect(repo.Approve(ctx, "ext-2", "boss@example.com", later())).To(MatchError(repository.ErrSessionChanged))
			Expect(expiry("s-1")).To(BeTemporally("==", expiresAt))
			pending, err := repo.GetPendingByRequestID(ctx, "req-ext")
			Expect(err).NotTo(HaveOccurred())
			Expect(pending.ID).To(Equal("ext-2"))
		})

		It("rolls back a stale extension when another one moved the expiry first", func() {
			Expect(repo.Approve(ctx, "ext-2", "boss@example.com", later())).To(Succeed())
			Expect(repo.Create(ctx, &domain.Extension{
				ID: "ext-3", RequestID: "req-ext", RequesterEmail: "a@example.com", Duration: 15 * time.Minute,
				Status: domain.ExtensionStatusPending, CreatedAt: time.Now(), UpdatedAt: time.Now(),
			})).To(Succeed())
			stale := repository.ExpiryChange{From: expiresAt, To: expiresAt.Add(15 * time.Minute)}
			Expect(repo.Approve(ctx, "ext-3", "boss@example.com", map[string]repository.ExpiryChange{"s-1": stale})).To(MatchError(repository.ErrSessionChanged))
			Expect(expiry("s-1")).To(BeTemporally("==", expiresAt.Add(30*time.Minute)))
		})

		It("allows only one pending extension per request", func() {
			Expect(repo.Create(ctx, &domain.Extension{
				ID: "ext-3", RequestID: "req-ext", RequesterEmail: "a@example.com", Duration: time.Minute,
				Status: domain.ExtensionStatusPending, CreatedAt: time.Now(), UpdatedAt: time.Now(),
			})).NotTo(Succeed())
		})
	})
})
