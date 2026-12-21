package config_test

import (
	"os"
	"path/filepath"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"glassier/internal/config"
	"glassier/internal/domain"
)

var _ = Describe("PolicyLoader", func() {
	var tmpDir string

	BeforeEach(func() {
		tmpDir = GinkgoT().TempDir()
	})

	Describe("LoadPolicies", func() {
		It("loads a valid YAML policy file with account id", func() {
			yaml := `
version: v1alpha1
policies:
  - name: test-policy
    description: "Test policy"
    group: "test-group"
    accounts:
      - id: "123456789012"
    permission_sets:
      - name: "AdministratorAccess"
    approval:
      self: true
      required_count: 1
    duration:
      default: 1h
      max: 4h
`
			err := os.WriteFile(filepath.Join(tmpDir, "test.yaml"), []byte(yaml), 0600)
			Expect(err).NotTo(HaveOccurred())

			pc, err := config.LoadPolicies(tmpDir)
			Expect(err).NotTo(HaveOccurred())
			Expect(pc.Policies).To(HaveLen(1))
			Expect(pc.Policies[0].Name).To(Equal("test-policy"))
			Expect(pc.Policies[0].Group).To(Equal("test-group"))
			Expect(pc.Policies[0].Accounts).To(Equal([]domain.Account{{ID: "123456789012"}}))
			Expect(pc.Policies[0].PermissionSets).To(HaveLen(1))
			Expect(pc.Policies[0].PermissionSets[0].Name).To(Equal("AdministratorAccess"))
			Expect(pc.Policies[0].PermissionSets[0].ARN).To(BeEmpty()) // not yet resolved
			Expect(pc.Policies[0].Approval.Self).To(BeTrue())
			Expect(pc.Policies[0].Duration.Default.Hours()).To(Equal(1.0))
			Expect(pc.Policies[0].Duration.Max.Hours()).To(Equal(4.0))
		})

		It("loads a valid YAML policy file with account name", func() {
			yaml := `
version: v1alpha1
policies:
  - name: test-policy
    description: "Test policy"
    group: "test-group"
    accounts:
      - name: "production"
    permission_sets:
      - name: "ReadOnly"
    approval:
      self: true
      required_count: 1
    duration:
      default: 1h
      max: 4h
`
			err := os.WriteFile(filepath.Join(tmpDir, "test.yaml"), []byte(yaml), 0600)
			Expect(err).NotTo(HaveOccurred())

			pc, err := config.LoadPolicies(tmpDir)
			Expect(err).NotTo(HaveOccurred())
			Expect(pc.Policies).To(HaveLen(1))
			Expect(pc.Policies[0].Accounts).To(Equal([]domain.Account{{Name: "production"}}))
		})

		It("loads a policy with mixed account ids and names", func() {
			yaml := `
version: v1alpha1
policies:
  - name: test-policy
    description: "Test policy"
    group: "test-group"
    accounts:
      - id: "123456789012"
      - name: "staging"
    permission_sets:
      - name: "ReadOnly"
    approval:
      required_count: 1
    duration:
      default: 1h
      max: 4h
`
			err := os.WriteFile(filepath.Join(tmpDir, "test.yaml"), []byte(yaml), 0600)
			Expect(err).NotTo(HaveOccurred())

			pc, err := config.LoadPolicies(tmpDir)
			Expect(err).NotTo(HaveOccurred())
			Expect(pc.Policies[0].Accounts).To(HaveLen(2))
			Expect(pc.Policies[0].Accounts[0].ID).To(Equal("123456789012"))
			Expect(pc.Policies[0].Accounts[1].Name).To(Equal("staging"))
		})

		It("returns error for missing directory", func() {
			_, err := config.LoadPolicies("/nonexistent")
			Expect(err).To(HaveOccurred())
		})

		It("validates that group is required", func() {
			yaml := `
version: v1alpha1
policies:
  - name: bad-policy
    description: "Missing group"
    accounts:
      - id: "123456789012"
    permission_sets:
      - name: "Admin"
    approval:
      required_count: 1
    duration:
      default: 1h
      max: 4h
`
			err := os.WriteFile(filepath.Join(tmpDir, "bad.yaml"), []byte(yaml), 0600)
			Expect(err).NotTo(HaveOccurred())

			_, err = config.LoadPolicies(tmpDir)
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("group is required"))
		})

		It("validates that at least one account is required", func() {
			yaml := `
version: v1alpha1
policies:
  - name: bad-policy
    description: "Missing accounts"
    group: "some-group"
    permission_sets:
      - name: "Admin"
    approval:
      required_count: 1
    duration:
      default: 1h
      max: 4h
`
			err := os.WriteFile(filepath.Join(tmpDir, "bad.yaml"), []byte(yaml), 0600)
			Expect(err).NotTo(HaveOccurred())

			_, err = config.LoadPolicies(tmpDir)
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("account is required"))
		})

		It("validates that account must have either id or name", func() {
			yaml := `
version: v1alpha1
policies:
  - name: bad-policy
    description: "Empty account"
    group: "some-group"
    accounts:
      - {}
    permission_sets:
      - name: "Admin"
    approval:
      required_count: 1
    duration:
      default: 1h
      max: 4h
`
			err := os.WriteFile(filepath.Join(tmpDir, "bad.yaml"), []byte(yaml), 0600)
			Expect(err).NotTo(HaveOccurred())

			_, err = config.LoadPolicies(tmpDir)
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("either id or name"))
		})

		It("validates that at least one permission set is required", func() {
			yaml := `
version: v1alpha1
policies:
  - name: bad-policy
    description: "Missing permission sets"
    group: "some-group"
    accounts:
      - id: "123456789012"
    approval:
      required_count: 1
    duration:
      default: 1h
      max: 4h
`
			err := os.WriteFile(filepath.Join(tmpDir, "bad.yaml"), []byte(yaml), 0600)
			Expect(err).NotTo(HaveOccurred())

			_, err = config.LoadPolicies(tmpDir)
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("permission_set is required"))
		})

		It("validates default duration does not exceed max", func() {
			yaml := `
version: v1alpha1
policies:
  - name: bad-duration
    description: "Bad duration"
    group: "some-group"
    accounts:
      - id: "123456789012"
    permission_sets:
      - name: "Admin"
    approval:
      required_count: 1
    duration:
      default: 8h
      max: 4h
`
			err := os.WriteFile(filepath.Join(tmpDir, "bad.yaml"), []byte(yaml), 0600)
			Expect(err).NotTo(HaveOccurred())

			_, err = config.LoadPolicies(tmpDir)
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("duration"))
		})
	})
})
