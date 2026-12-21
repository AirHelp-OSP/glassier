package policy_test

import (
	"os"
	"path/filepath"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"glassier/internal/domain"
	"glassier/internal/policy"
)

var _ = Describe("LoadPolicies", func() {
	var tmpDir string

	BeforeEach(func() {
		tmpDir = GinkgoT().TempDir()
	})

	It("loads a v1alpha1 policy file", func() {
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

		pc, err := policy.LoadPolicies(tmpDir)
		Expect(err).NotTo(HaveOccurred())
		Expect(pc.Policies).To(HaveLen(1))
		Expect(pc.Policies[0].Name).To(Equal("test-policy"))
		Expect(pc.Policies[0].Group).To(Equal("test-group"))
		Expect(pc.Policies[0].Accounts).To(Equal([]domain.Account{{ID: "123456789012"}}))
		Expect(pc.Policies[0].PermissionSets).To(HaveLen(1))
		Expect(pc.Policies[0].PermissionSets[0].Name).To(Equal("AdministratorAccess"))
		Expect(pc.Policies[0].Approval.Self).To(BeTrue())
		Expect(pc.Policies[0].Duration.Default.Hours()).To(Equal(1.0))
		Expect(pc.Policies[0].Duration.Max.Hours()).To(Equal(4.0))
	})

	It("still loads a policy that carries the slack block removed from the schema", func() {
		yaml := `
version: v1alpha1
policies:
  - name: loud
    group: g
    accounts: [{id: "123456789012"}]
    permission_sets: [{name: Admin}]
    approval: {self: true, required_count: 0}
    duration: {default: 1h, max: 4h}
    slack:
      notify_approvers: true
      notify_requester: true
`
		Expect(os.WriteFile(filepath.Join(tmpDir, "test.yaml"), []byte(yaml), 0600)).To(Succeed())

		pc, err := policy.LoadPolicies(tmpDir)
		Expect(err).NotTo(HaveOccurred())
		Expect(pc.Policies).To(HaveLen(1))
	})

	It("rejects files without a version field", func() {
		yaml := `
policies:
  - name: test-policy
    description: "Test"
    group: "g"
    accounts:
      - id: "123"
    permission_sets:
      - name: "Admin"
    approval:
      required_count: 1
    duration:
      default: 1h
      max: 4h
`
		err := os.WriteFile(filepath.Join(tmpDir, "test.yaml"), []byte(yaml), 0600)
		Expect(err).NotTo(HaveOccurred())

		_, err = policy.LoadPolicies(tmpDir)
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("missing required 'version' field"))
	})

	It("rejects files with unsupported version", func() {
		yaml := `
version: v99
policies: []
`
		err := os.WriteFile(filepath.Join(tmpDir, "test.yaml"), []byte(yaml), 0600)
		Expect(err).NotTo(HaveOccurred())

		_, err = policy.LoadPolicies(tmpDir)
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("unsupported policy version"))
	})

	It("merges policies from multiple versioned files", func() {
		yaml1 := `
version: v1alpha1
policies:
  - name: policy-a
    description: "A"
    group: "g"
    accounts:
      - id: "111"
    permission_sets:
      - name: "Admin"
    approval:
      required_count: 1
    duration:
      default: 1h
      max: 4h
`
		yaml2 := `
version: v1alpha1
policies:
  - name: policy-b
    description: "B"
    group: "g"
    accounts:
      - id: "222"
    permission_sets:
      - name: "ReadOnly"
    approval:
      required_count: 1
    duration:
      default: 1h
      max: 2h
`
		Expect(os.WriteFile(filepath.Join(tmpDir, "a.yaml"), []byte(yaml1), 0600)).To(Succeed())
		Expect(os.WriteFile(filepath.Join(tmpDir, "b.yaml"), []byte(yaml2), 0600)).To(Succeed())

		pc, err := policy.LoadPolicies(tmpDir)
		Expect(err).NotTo(HaveOccurred())
		Expect(pc.Policies).To(HaveLen(2))
	})

	It("returns error for missing directory", func() {
		_, err := policy.LoadPolicies("/nonexistent")
		Expect(err).To(HaveOccurred())
	})

	It("skips non-YAML files", func() {
		Expect(os.WriteFile(filepath.Join(tmpDir, "readme.txt"), []byte("hello"), 0600)).To(Succeed())
		Expect(os.WriteFile(filepath.Join(tmpDir, "schema.json"), []byte("{}"), 0600)).To(Succeed())

		pc, err := policy.LoadPolicies(tmpDir)
		Expect(err).NotTo(HaveOccurred())
		Expect(pc.Policies).To(BeEmpty())
	})
})
