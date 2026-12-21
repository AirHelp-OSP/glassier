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

var _ = Describe("RequestRepository", func() {
	var (
		db   *bun.DB
		repo repository.RequestRepository
		ctx  context.Context
	)

	BeforeEach(func() {
		db = setupTestDB()
		repo = repository.NewRequestRepository(db)
		ctx = context.Background()
	})

	AfterEach(func() {
		db.Close()
	})

	Describe("Create and GetByID", func() {
		It("creates and retrieves a request", func() {
			now := time.Now().Truncate(time.Millisecond)
			req := &domain.Request{
				ID:                "req-001",
				PolicyName:        "admin-access",
				RequesterSlack:    "U12345",
				RequesterEmail:    "johndoe@example.com",
				RequestedDuration: 30 * time.Minute,
				Status:            domain.RequestStatusPending,
				Reason:            "Need to debug production issue",
				CreatedAt:         now,
				UpdatedAt:         now,
			}

			err := repo.Create(ctx, req)
			Expect(err).NotTo(HaveOccurred())

			got, err := repo.GetByID(ctx, "req-001")
			Expect(err).NotTo(HaveOccurred())
			Expect(got.ID).To(Equal("req-001"))
			Expect(got.PolicyName).To(Equal("admin-access"))
			Expect(got.RequesterSlack).To(Equal("U12345"))
			Expect(got.RequesterEmail).To(Equal("johndoe@example.com"))
			Expect(got.RequestedDuration).To(Equal(30 * time.Minute))
			Expect(got.Status).To(Equal(domain.RequestStatusPending))
			Expect(got.Reason).To(Equal("Need to debug production issue"))
		})

		It("handles durations that exceed 32-bit integer range", func() {
			now := time.Now().Truncate(time.Millisecond)
			longDuration := 4 * time.Hour // 14.4 trillion ns, exceeds int32 max (~2.1 billion)
			req := &domain.Request{
				ID:                "req-bigint",
				PolicyName:        "admin-access",
				RequesterSlack:    "U12345",
				RequesterEmail:    "johndoe@example.com",
				RequestedDuration: longDuration,
				Status:            domain.RequestStatusPending,
				Reason:            "Long duration request",
				CreatedAt:         now,
				UpdatedAt:         now,
			}

			err := repo.Create(ctx, req)
			Expect(err).NotTo(HaveOccurred())

			got, err := repo.GetByID(ctx, "req-bigint")
			Expect(err).NotTo(HaveOccurred())
			Expect(got.RequestedDuration).To(Equal(longDuration))
		})
	})

	Describe("UpdateStatus", func() {
		It("updates the status of a request", func() {
			now := time.Now().Truncate(time.Millisecond)
			req := &domain.Request{
				ID:                "req-002",
				PolicyName:        "readonly-access",
				RequesterSlack:    "U67890",
				RequesterEmail:    "janedoe@example.com",
				RequestedDuration: 1 * time.Hour,
				Status:            domain.RequestStatusPending,
				Reason:            "Audit logs review",
				CreatedAt:         now,
				UpdatedAt:         now,
			}

			err := repo.Create(ctx, req)
			Expect(err).NotTo(HaveOccurred())

			err = repo.UpdateStatus(ctx, "req-002", domain.RequestStatusActive)
			Expect(err).NotTo(HaveOccurred())

			got, err := repo.GetByID(ctx, "req-002")
			Expect(err).NotTo(HaveOccurred())
			Expect(got.Status).To(Equal(domain.RequestStatusActive))
			Expect(got.UpdatedAt.After(now) || got.UpdatedAt.Equal(now)).To(BeTrue())
		})
	})

	Describe("ListByStatus", func() {
		It("lists requests filtered by status, newest first", func() {
			base := time.Now().Truncate(time.Millisecond)
			specs := []struct {
				id     string
				status domain.RequestStatus
				offset time.Duration
			}{
				{"req-list-a", domain.RequestStatusPending, -2 * time.Hour},
				{"req-list-b", domain.RequestStatusPending, 0},
				{"req-list-c", domain.RequestStatusActive, -1 * time.Hour},
			}
			for _, s := range specs {
				req := &domain.Request{
					ID:                s.id,
					PolicyName:        "policy",
					RequesterSlack:    "U00000",
					RequesterEmail:    "test@example.com",
					RequestedDuration: 10 * time.Minute,
					Status:            s.status,
					Reason:            "test",
					CreatedAt:         base.Add(s.offset),
					UpdatedAt:         base.Add(s.offset),
				}
				err := repo.Create(ctx, req)
				Expect(err).NotTo(HaveOccurred())
			}

			pending, err := repo.ListByStatus(ctx, domain.RequestStatusPending)
			Expect(err).NotTo(HaveOccurred())
			Expect(pending).To(HaveLen(2))
			Expect(pending[0].ID).To(Equal("req-list-b"))
			Expect(pending[1].ID).To(Equal("req-list-a"))

			approved, err := repo.ListByStatus(ctx, domain.RequestStatusActive)
			Expect(err).NotTo(HaveOccurred())
			Expect(approved).To(HaveLen(1))
		})
	})

	Describe("ListAll", func() {
		It("lists all requests ordered newest-first", func() {
			base := time.Now().Truncate(time.Millisecond)
			offsets := []time.Duration{-2 * time.Hour, 0, -1 * time.Hour}
			for i, off := range offsets {
				req := &domain.Request{
					ID:                "req-all-" + string(rune('a'+i)),
					PolicyName:        "policy",
					RequesterSlack:    "U00000",
					RequesterEmail:    "test@example.com",
					RequestedDuration: 10 * time.Minute,
					Status:            domain.RequestStatusPending,
					Reason:            "test",
					CreatedAt:         base.Add(off),
					UpdatedAt:         base.Add(off),
				}
				err := repo.Create(ctx, req)
				Expect(err).NotTo(HaveOccurred())
			}

			all, err := repo.ListAll(ctx)
			Expect(err).NotTo(HaveOccurred())
			Expect(all).To(HaveLen(3))
			Expect(all[0].ID).To(Equal("req-all-b"))
			Expect(all[1].ID).To(Equal("req-all-c"))
			Expect(all[2].ID).To(Equal("req-all-a"))
		})
	})

	Describe("ListByRequesterEmail", func() {
		It("returns only the given requester's requests, newest first", func() {
			base := time.Now().Truncate(time.Millisecond)
			specs := []struct {
				id     string
				email  string
				offset time.Duration
			}{
				{"req-mine-old", "alice@example.com", -3 * time.Hour},
				{"req-other", "bob@example.com", -2 * time.Hour},
				{"req-mine-new", "alice@example.com", 0},
			}
			for _, s := range specs {
				req := &domain.Request{
					ID:                s.id,
					PolicyName:        "policy",
					RequesterSlack:    "U00000",
					RequesterEmail:    s.email,
					RequestedDuration: 10 * time.Minute,
					Status:            domain.RequestStatusPending,
					Reason:            "test",
					CreatedAt:         base.Add(s.offset),
					UpdatedAt:         base.Add(s.offset),
				}
				err := repo.Create(ctx, req)
				Expect(err).NotTo(HaveOccurred())
			}

			mine, err := repo.ListByRequesterEmail(ctx, "alice@example.com")
			Expect(err).NotTo(HaveOccurred())
			Expect(mine).To(HaveLen(2))
			Expect(mine[0].ID).To(Equal("req-mine-new"))
			Expect(mine[1].ID).To(Equal("req-mine-old"))
		})

		It("returns empty slice when user has no requests", func() {
			mine, err := repo.ListByRequesterEmail(ctx, "nobody@example.com")
			Expect(err).NotTo(HaveOccurred())
			Expect(mine).To(BeEmpty())
		})
	})

	Describe("ListPage", func() {
		BeforeEach(func() {
			base := time.Now().Truncate(time.Millisecond)
			specs := []struct {
				id, policy, email, reason string
				status                    domain.RequestStatus
			}{
				{"req-p1", "admin", "alice@example.com", "fix outage", domain.RequestStatusPending},
				{"req-p2", "admin", "bob@example.com", "deploy hotfix", domain.RequestStatusActive},
				{"req-p3", "security", "bob@example.com", "audit", domain.RequestStatusPending},
				{"req-p4", "billing", "carol@example.com", "invoice", domain.RequestStatusDenied},
			}
			for i, sp := range specs {
				Expect(repo.Create(ctx, &domain.Request{
					ID:                sp.id,
					PolicyName:        sp.policy,
					RequesterSlack:    "U00000",
					RequesterEmail:    sp.email,
					RequestedDuration: 10 * time.Minute,
					Status:            sp.status,
					Reason:            sp.reason,
					CreatedAt:         base.Add(time.Duration(i) * time.Minute),
					UpdatedAt:         base,
				})).To(Succeed())
			}
		})

		ids := func(reqs []domain.Request) []string {
			out := make([]string, len(reqs))
			for i, r := range reqs {
				out[i] = r.ID
			}
			return out
		}

		It("pages newest first and reports the total", func() {
			got, total, err := repo.ListPage(ctx, repository.RequestFilter{}, 2, 0)
			Expect(err).NotTo(HaveOccurred())
			Expect(total).To(Equal(4))
			Expect(ids(got)).To(Equal([]string{"req-p4", "req-p3"}))

			got, _, err = repo.ListPage(ctx, repository.RequestFilter{}, 2, 2)
			Expect(err).NotTo(HaveOccurred())
			Expect(ids(got)).To(Equal([]string{"req-p2", "req-p1"}))
		})

		It("matches own requests or requests for the given policies", func() {
			got, total, err := repo.ListPage(ctx, repository.RequestFilter{RequesterEmail: "carol@example.com", PolicyNames: []string{"admin"}}, 10, 0)
			Expect(err).NotTo(HaveOccurred())
			Expect(total).To(Equal(3))
			Expect(ids(got)).To(Equal([]string{"req-p4", "req-p2", "req-p1"}))
		})

		It("combines scope with status and a case-insensitive search", func() {
			got, total, err := repo.ListPage(ctx, repository.RequestFilter{
				PolicyNames: []string{"admin", "security"},
				Status:      "pending",
				Query:       "OUTAGE",
			}, 10, 0)
			Expect(err).NotTo(HaveOccurred())
			Expect(total).To(Equal(1))
			Expect(ids(got)).To(Equal([]string{"req-p1"}))
		})

		It("treats LIKE wildcards in the search as literal characters", func() {
			for _, query := range []string{"req_p1", "%", `\`} {
				_, total, err := repo.ListPage(ctx, repository.RequestFilter{Query: query}, 10, 0)
				Expect(err).NotTo(HaveOccurred())
				Expect(total).To(BeZero(), query)
			}
		})
	})
})
