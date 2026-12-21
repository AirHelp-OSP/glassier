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

var _ = Describe("AuditLogRepository", func() {
	var (
		db   *bun.DB
		repo repository.AuditLogRepository
		ctx  context.Context
	)

	BeforeEach(func() {
		db = setupTestDB()
		repo = repository.NewAuditLogRepository(db)
		ctx = context.Background()
	})

	AfterEach(func() {
		db.Close()
	})

	Describe("Create and ListByRequestID", func() {
		It("creates audit logs and lists them by request ID", func() {
			now := time.Now().Truncate(time.Millisecond)

			log1 := &domain.AuditLog{
				ID:        "audit-001",
				RequestID: "req-a-001",
				Action:    domain.AuditActionRequestCreated,
				Actor:     "U12345",
				Details:   "Request created for admin-access policy",
				CreatedAt: now,
			}
			log2 := &domain.AuditLog{
				ID:        "audit-002",
				RequestID: "req-a-001",
				Action:    domain.AuditActionRequestApproved,
				Actor:     "U67890",
				Details:   "Request approved by manager",
				CreatedAt: now.Add(5 * time.Minute),
			}
			log3 := &domain.AuditLog{
				ID:        "audit-003",
				RequestID: "req-a-002",
				Action:    domain.AuditActionRequestCreated,
				Actor:     "U11111",
				Details:   "Another request",
				CreatedAt: now,
			}

			Expect(repo.Create(ctx, log1)).To(Succeed())
			Expect(repo.Create(ctx, log2)).To(Succeed())
			Expect(repo.Create(ctx, log3)).To(Succeed())

			logs, err := repo.ListByRequestID(ctx, "req-a-001")
			Expect(err).NotTo(HaveOccurred())
			Expect(logs).To(HaveLen(2))
			Expect(logs[0].ID).To(Equal("audit-001"))
			Expect(logs[1].ID).To(Equal("audit-002"))
		})
	})

	Describe("ListAll", func() {
		It("lists all audit logs", func() {
			now := time.Now().Truncate(time.Millisecond)

			for i := 0; i < 3; i++ {
				log := &domain.AuditLog{
					ID:        "audit-all-" + string(rune('a'+i)),
					RequestID: "req-a-010",
					Action:    domain.AuditActionRequestCreated,
					Actor:     "U00000",
					Details:   "test",
					CreatedAt: now,
				}
				Expect(repo.Create(ctx, log)).To(Succeed())
			}

			all, err := repo.ListAll(ctx)
			Expect(err).NotTo(HaveOccurred())
			Expect(all).To(HaveLen(3))
		})
	})
})
