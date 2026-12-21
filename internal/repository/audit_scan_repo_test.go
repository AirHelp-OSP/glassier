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

var _ = Describe("AuditScanRepository", func() {
	var (
		db   *bun.DB
		repo repository.AuditScanRepository
		ctx  context.Context
	)

	BeforeEach(func() {
		db = setupTestDB()
		repo = repository.NewAuditScanRepository(db)
		ctx = context.Background()
	})

	AfterEach(func() {
		db.Close()
	})

	Describe("GetLatest", func() {
		It("returns nil when no scan results exist", func() {
			result, err := repo.GetLatest(ctx)
			Expect(err).NotTo(HaveOccurred())
			Expect(result).To(BeNil())
		})
	})

	Describe("SaveResult and GetLatest", func() {
		It("saves and retrieves a scan result with assignments", func() {
			now := time.Now().Truncate(time.Second)
			scanResult := &domain.AuditScanResult{
				ScannedAt:        now,
				TotalUsers:       2,
				TotalAssignments: 3,
				Assignments: []domain.DirectAssignment{
					{
						UserID:            "user-1",
						UserDisplayName:   "Alice",
						UserEmail:         "alice@example.com",
						PermissionSetARN:  "arn:aws:sso:::permissionSet/ssoins-xxx/ps-admin",
						PermissionSetName: "AdministratorAccess",
						AccountID:         "111111111111",
					},
					{
						UserID:            "user-1",
						UserDisplayName:   "Alice",
						UserEmail:         "alice@example.com",
						PermissionSetARN:  "arn:aws:sso:::permissionSet/ssoins-xxx/ps-power",
						PermissionSetName: "PowerUserAccess",
						AccountID:         "222222222222",
					},
					{
						UserID:            "user-2",
						UserDisplayName:   "Bob",
						UserEmail:         "bob@example.com",
						PermissionSetARN:  "arn:aws:sso:::permissionSet/ssoins-xxx/ps-admin",
						PermissionSetName: "AdministratorAccess",
						AccountID:         "111111111111",
					},
				},
			}

			Expect(repo.SaveResult(ctx, scanResult)).To(Succeed())

			latest, err := repo.GetLatest(ctx)
			Expect(err).NotTo(HaveOccurred())
			Expect(latest).NotTo(BeNil())
			Expect(latest.ScannedAt).To(BeTemporally("~", now, time.Second))
			Expect(latest.TotalUsers).To(Equal(2))
			Expect(latest.TotalAssignments).To(Equal(3))
			Expect(latest.Assignments).To(HaveLen(3))
			Expect(latest.Assignments[0].UserDisplayName).To(Equal("Alice"))
			Expect(latest.Assignments[2].UserDisplayName).To(Equal("Bob"))
		})

		It("replaces previous results on subsequent saves", func() {
			now := time.Now().Truncate(time.Second)

			first := &domain.AuditScanResult{
				ScannedAt:        now.Add(-1 * time.Hour),
				TotalUsers:       1,
				TotalAssignments: 1,
				Assignments: []domain.DirectAssignment{
					{UserID: "old-user", UserDisplayName: "Old", UserEmail: "old@example.com",
						PermissionSetARN: "arn:old", PermissionSetName: "Old", AccountID: "000"},
				},
			}
			Expect(repo.SaveResult(ctx, first)).To(Succeed())

			second := &domain.AuditScanResult{
				ScannedAt:        now,
				TotalUsers:       2,
				TotalAssignments: 2,
				Assignments: []domain.DirectAssignment{
					{UserID: "new-1", UserDisplayName: "New1", UserEmail: "new1@example.com",
						PermissionSetARN: "arn:new", PermissionSetName: "New", AccountID: "111"},
					{UserID: "new-2", UserDisplayName: "New2", UserEmail: "new2@example.com",
						PermissionSetARN: "arn:new", PermissionSetName: "New", AccountID: "222"},
				},
			}
			Expect(repo.SaveResult(ctx, second)).To(Succeed())

			latest, err := repo.GetLatest(ctx)
			Expect(err).NotTo(HaveOccurred())
			Expect(latest).NotTo(BeNil())
			Expect(latest.ScannedAt).To(BeTemporally("~", now, time.Second))
			Expect(latest.TotalUsers).To(Equal(2))
			Expect(latest.Assignments).To(HaveLen(2))
			Expect(latest.Assignments[0].UserDisplayName).To(Equal("New1"))
		})
	})
})
