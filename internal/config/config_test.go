package config_test

import (
	"testing"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"glassier/internal/config"
)

func TestConfig(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "Config Suite")
}

var _ = Describe("Config", func() {
	Describe("Load", func() {
		It("loads defaults when no env vars set", func() {
			cfg, err := config.Load()
			Expect(err).NotTo(HaveOccurred())
			Expect(cfg.Port).To(Equal(8080))
			Expect(cfg.DatabaseURL).To(Equal("file:glassier.db"))
			Expect(cfg.PoliciesPath).To(Equal("policies"))
			Expect(cfg.LogLevel).To(Equal("info"))
		})
	})
})
