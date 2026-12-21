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

var _ = Describe("SessionRepository", func() {
	var (
		db      *bun.DB
		repo    repository.SessionRepository
		reqRepo repository.RequestRepository
		ctx     context.Context
	)

	BeforeEach(func() {
		db = setupTestDB()
		repo = repository.NewSessionRepository(db)
		reqRepo = repository.NewRequestRepository(db)
		ctx = context.Background()
	})

	AfterEach(func() {
		db.Close()
	})

	// Helper to create a parent request (sessions reference requests via FK)
	createRequest := func(id string) {
		now := time.Now().Truncate(time.Millisecond)
		req := &domain.Request{
			ID:                id,
			PolicyName:        "policy",
			PermissionSetARN:  "arn:aws:sso:::permissionSet/ssoins-xxx/ps-admin",
			PermissionSetName: "AdministratorAccess",
			RequesterSlack:    "U00000",
			RequesterEmail:    "test@example.com",
			RequestedDuration: 30 * time.Minute,
			Status:            domain.RequestStatusActive,
			Reason:            "test",
			CreatedAt:         now,
			UpdatedAt:         now,
		}
		err := reqRepo.Create(ctx, req)
		Expect(err).NotTo(HaveOccurred())
	}

	Describe("Create and GetByID", func() {
		It("creates and retrieves a session", func() {
			createRequest("req-s-001")

			now := time.Now().Truncate(time.Millisecond)
			session := &domain.Session{
				ID:               "sess-001",
				RequestID:        "req-s-001",
				PermissionSetARN: "arn:aws:sso:::permissionSet/ssoins-xxx/ps-admin",
				AccountID:        "123456789012",
				PrincipalID:      "user-001",
				StartsAt:         now,
				ExpiresAt:        now.Add(1 * time.Hour),
				RevokedAt:        nil,
			}

			err := repo.Create(ctx, session)
			Expect(err).NotTo(HaveOccurred())

			got, err := repo.GetByID(ctx, "sess-001")
			Expect(err).NotTo(HaveOccurred())
			Expect(got.ID).To(Equal("sess-001"))
			Expect(got.RequestID).To(Equal("req-s-001"))
			Expect(got.PermissionSetARN).To(Equal("arn:aws:sso:::permissionSet/ssoins-xxx/ps-admin"))
			Expect(got.AccountID).To(Equal("123456789012"))
			Expect(got.PrincipalID).To(Equal("user-001"))
			Expect(got.RevokedAt).To(BeNil())
		})
	})

	Describe("GetByRequestID", func() {
		It("gets sessions by request ID", func() {
			createRequest("req-s-002")

			now := time.Now().Truncate(time.Millisecond)
			session := &domain.Session{
				ID:               "sess-002",
				RequestID:        "req-s-002",
				PermissionSetARN: "arn:aws:sso:::permissionSet/ssoins-xxx/ps-power",
				AccountID:        "123456789012",
				PrincipalID:      "user-002",
				StartsAt:         now,
				ExpiresAt:        now.Add(30 * time.Minute),
			}

			err := repo.Create(ctx, session)
			Expect(err).NotTo(HaveOccurred())

			got, err := repo.GetByRequestID(ctx, "req-s-002")
			Expect(err).NotTo(HaveOccurred())
			Expect(got).To(HaveLen(1))
			Expect(got[0].ID).To(Equal("sess-002"))
			Expect(got[0].RequestID).To(Equal("req-s-002"))
		})
	})

	Describe("ListActive", func() {
		It("lists sessions that are not expired and not revoked", func() {
			createRequest("req-s-003")
			createRequest("req-s-004")
			createRequest("req-s-005")

			now := time.Now().Truncate(time.Millisecond)
			revokedAt := now.Add(-10 * time.Minute)

			// Active session (expires in future, not revoked)
			err := repo.Create(ctx, &domain.Session{
				ID:               "sess-active",
				RequestID:        "req-s-003",
				PermissionSetARN: "arn:aws:sso:::permissionSet/ssoins-xxx/ps-admin",
				AccountID:        "123456789012",
				PrincipalID:      "user-003",
				StartsAt:         now.Add(-30 * time.Minute),
				ExpiresAt:        now.Add(30 * time.Minute),
			})
			Expect(err).NotTo(HaveOccurred())

			// Expired session (expires in past, not revoked)
			err = repo.Create(ctx, &domain.Session{
				ID:               "sess-expired",
				RequestID:        "req-s-004",
				PermissionSetARN: "arn:aws:sso:::permissionSet/ssoins-xxx/ps-admin",
				AccountID:        "123456789012",
				PrincipalID:      "user-004",
				StartsAt:         now.Add(-2 * time.Hour),
				ExpiresAt:        now.Add(-1 * time.Hour),
			})
			Expect(err).NotTo(HaveOccurred())

			// Revoked session (expires in future, but revoked)
			err = repo.Create(ctx, &domain.Session{
				ID:               "sess-revoked",
				RequestID:        "req-s-005",
				PermissionSetARN: "arn:aws:sso:::permissionSet/ssoins-xxx/ps-admin",
				AccountID:        "123456789012",
				PrincipalID:      "user-005",
				StartsAt:         now.Add(-30 * time.Minute),
				ExpiresAt:        now.Add(30 * time.Minute),
				RevokedAt:        &revokedAt,
			})
			Expect(err).NotTo(HaveOccurred())

			active, err := repo.ListActive(ctx)
			Expect(err).NotTo(HaveOccurred())
			Expect(active).To(HaveLen(1))
			Expect(active[0].ID).To(Equal("sess-active"))
		})
	})

	Describe("ListActiveSince", func() {
		It("lists sessions active at any point after the cutoff", func() {
			for _, id := range []string{"req-s-020", "req-s-021", "req-s-022", "req-s-023"} {
				createRequest(id)
			}

			now := time.Now().Truncate(time.Millisecond)
			since := now.Add(-24 * time.Hour)
			revokedLate := now.Add(-1 * time.Hour)
			revokedEarly := now.Add(-30 * time.Hour)
			mk := func(id, reqID string, start, end time.Time, revoked *time.Time) {
				Expect(repo.Create(ctx, &domain.Session{
					ID:               id,
					RequestID:        reqID,
					PermissionSetARN: "arn:aws:sso:::permissionSet/ssoins-xxx/ps-admin",
					AccountID:        "123456789012",
					PrincipalID:      "user-020",
					StartsAt:         start,
					ExpiresAt:        end,
					RevokedAt:        revoked,
				})).To(Succeed())
			}
			mk("sess-since-expired-in-window", "req-s-020", now.Add(-26*time.Hour), now.Add(-2*time.Hour), nil)
			mk("sess-since-revoked-in-window", "req-s-021", now.Add(-3*time.Hour), now.Add(time.Hour), &revokedLate)
			mk("sess-since-expired-before", "req-s-022", now.Add(-50*time.Hour), now.Add(-48*time.Hour), nil)
			mk("sess-since-revoked-before", "req-s-023", now.Add(-31*time.Hour), now.Add(time.Hour), &revokedEarly)

			got, err := repo.ListActiveSince(ctx, since)
			Expect(err).NotTo(HaveOccurred())
			ids := make([]string, len(got))
			for i, s := range got {
				ids[i] = s.ID
			}
			Expect(ids).To(ConsistOf("sess-since-expired-in-window", "sess-since-revoked-in-window"))
		})
	})

	Describe("ListExpired", func() {
		It("lists sessions that are expired but not revoked", func() {
			createRequest("req-s-006")
			createRequest("req-s-007")

			now := time.Now().Truncate(time.Millisecond)

			// Expired session (not revoked)
			err := repo.Create(ctx, &domain.Session{
				ID:               "sess-exp-1",
				RequestID:        "req-s-006",
				PermissionSetARN: "arn:aws:sso:::permissionSet/ssoins-xxx/ps-admin",
				AccountID:        "123456789012",
				PrincipalID:      "user-006",
				StartsAt:         now.Add(-2 * time.Hour),
				ExpiresAt:        now.Add(-1 * time.Hour),
			})
			Expect(err).NotTo(HaveOccurred())

			// Active session (not expired)
			err = repo.Create(ctx, &domain.Session{
				ID:               "sess-exp-2",
				RequestID:        "req-s-007",
				PermissionSetARN: "arn:aws:sso:::permissionSet/ssoins-xxx/ps-admin",
				AccountID:        "123456789012",
				PrincipalID:      "user-007",
				StartsAt:         now.Add(-30 * time.Minute),
				ExpiresAt:        now.Add(30 * time.Minute),
			})
			Expect(err).NotTo(HaveOccurred())

			expired, err := repo.ListExpired(ctx)
			Expect(err).NotTo(HaveOccurred())
			Expect(expired).To(HaveLen(1))
			Expect(expired[0].ID).To(Equal("sess-exp-1"))
		})
	})

	Describe("MarkExpiryWarned", func() {
		BeforeEach(func() {
			now := time.Now()
			for _, id := range []string{"sess-warn-1", "sess-warn-2", "sess-quiet"} {
				Expect(repo.Create(ctx, &domain.Session{
					ID: id, RequestID: "req-for-session", PermissionSetARN: "arn:ps", AccountID: "123456789012",
					PrincipalID: "user-1", StartsAt: now, ExpiresAt: now.Add(time.Hour),
				})).To(Succeed())
			}
		})

		It("records the warning on the given sessions only", func() {
			stored, err := repo.GetByID(ctx, "sess-warn-1")
			Expect(err).NotTo(HaveOccurred())
			Expect(repo.MarkExpiryWarned(ctx, []string{"sess-warn-1", "sess-warn-2"}, stored.ExpiresAt)).To(BeTrue())

			warned, err := repo.GetByID(ctx, "sess-warn-1")
			Expect(err).NotTo(HaveOccurred())
			Expect(warned.ExpiryWarnedFor).To(HaveValue(BeTemporally("==", warned.ExpiresAt)))
			quiet, err := repo.GetByID(ctx, "sess-quiet")
			Expect(err).NotTo(HaveOccurred())
			Expect(quiet.ExpiryWarnedFor).To(BeNil())
		})

		It("marks nothing once the session was extended or revoked", func() {
			stored, err := repo.GetByID(ctx, "sess-warn-1")
			Expect(err).NotTo(HaveOccurred())

			Expect(repo.MarkExpiryWarned(ctx, []string{"sess-warn-1"}, stored.ExpiresAt.Add(-time.Minute))).To(BeFalse())

			Expect(repo.MarkRevoked(ctx, "sess-warn-1")).To(Succeed())
			Expect(repo.MarkExpiryWarned(ctx, []string{"sess-warn-1"}, stored.ExpiresAt)).To(BeFalse())
		})
	})

	Describe("MarkRevoked", func() {
		It("marks a session as revoked", func() {
			createRequest("req-s-008")

			now := time.Now().Truncate(time.Millisecond)
			err := repo.Create(ctx, &domain.Session{
				ID:               "sess-revoke",
				RequestID:        "req-s-008",
				PermissionSetARN: "arn:aws:sso:::permissionSet/ssoins-xxx/ps-admin",
				AccountID:        "123456789012",
				PrincipalID:      "user-008",
				StartsAt:         now,
				ExpiresAt:        now.Add(1 * time.Hour),
			})
			Expect(err).NotTo(HaveOccurred())

			err = repo.MarkRevoked(ctx, "sess-revoke")
			Expect(err).NotTo(HaveOccurred())

			got, err := repo.GetByID(ctx, "sess-revoke")
			Expect(err).NotTo(HaveOccurred())
			Expect(got.RevokedAt).NotTo(BeNil())
		})
	})
})
