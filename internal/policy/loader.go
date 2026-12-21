package policy

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"glassier/internal/domain"
	"glassier/internal/policy/v1alpha1"
	"go.yaml.in/yaml/v3"
)

type versionProbe struct {
	Version string `yaml:"version"`
}

// LoadPolicies reads all YAML files from dir, probes each for a version field,
// and dispatches to the appropriate version package for parsing and conversion.
func LoadPolicies(dir string) (*domain.PolicyConfig, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("reading policies directory: %w", err)
	}

	merged := &domain.PolicyConfig{}

	for _, entry := range entries {
		if entry.IsDir() || (!strings.HasSuffix(entry.Name(), ".yaml") && !strings.HasSuffix(entry.Name(), ".yml")) {
			continue
		}

		data, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			return nil, fmt.Errorf("reading %s: %w", entry.Name(), err)
		}

		pc, err := parseFile(data, entry.Name())
		if err != nil {
			return nil, err
		}

		merged.Policies = append(merged.Policies, pc.Policies...)
	}

	return merged, nil
}

func parseFile(data []byte, filename string) (*domain.PolicyConfig, error) {
	var probe versionProbe
	if err := yaml.Unmarshal(data, &probe); err != nil {
		return nil, fmt.Errorf("probing version in %s: %w", filename, err)
	}

	if probe.Version == "" {
		return nil, fmt.Errorf("parsing %s: missing required 'version' field", filename)
	}

	switch probe.Version {
	case "v1alpha1":
		var pc v1alpha1.PolicyConfig
		if err := yaml.Unmarshal(data, &pc); err != nil {
			return nil, fmt.Errorf("parsing %s: %w", filename, err)
		}
		return v1alpha1.Convert(&pc), nil
	default:
		return nil, fmt.Errorf("parsing %s: unsupported policy version %q", filename, probe.Version)
	}
}
