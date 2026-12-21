# Contributing to Glassier

Thank you for your interest in contributing to Glassier! This guide will help you get started.

## Prerequisites

- [Go 1.23+](https://go.dev/dl/)
- [Task](https://taskfile.dev/) (task runner)
- [Docker](https://docs.docker.com/get-docker/) and Docker Compose
- [golangci-lint](https://golangci-lint.run/welcome/install/)

## Getting Started

```bash
# Clone the repository
git clone https://github.com/AirHelp-OSP/glassier.git
cd glassier

# Install Go dependencies
go mod download

# Build
go build -o bin/glassier ./cmd/glassier

# Run tests
go run github.com/onsi/ginkgo/v2/ginkgo ./...

# Run linter
golangci-lint run
```

## Development Workflow

### Branch Naming

Use descriptive branch names with a prefix:

- `feat/` — new features
- `fix/` — bug fixes
- `docs/` — documentation changes
- `refactor/` — code refactoring
- `test/` — test additions or changes

Example: `feat/add-gcp-iam-provider`

### Commit Messages

Write clear, concise commit messages:

- Use the imperative mood ("Add feature" not "Added feature")
- Start with a short summary (50 characters or less)
- Add a blank line and detailed description if needed

### Running the App Locally

```bash
# Run with Task
task run:dev
```

## Pull Request Process

1. Fork the repository and create your branch from `master`
2. Make your changes and ensure all tests pass
3. Add tests for any new functionality
4. Run the linter and fix any issues
5. Update documentation if your changes affect user-facing behavior
6. Open a pull request with a clear description of the changes

### PR Expectations

- All CI checks must pass
- New code should have test coverage using Ginkgo/Gomega
- Keep PRs focused — one feature or fix per PR
- Respond to review feedback promptly

## Code Style

- Run `go fmt` on all Go files
- Run `golangci-lint run` before submitting
- Follow existing patterns in the codebase:
  - Repository interfaces in `internal/repository/`
  - Domain types in `internal/domain/` (no external dependencies)
  - Business logic in `internal/service/`
  - HTTP handlers in `internal/handler/` (thin, delegate to services)
- Write tests using Ginkgo/Gomega with a TDD approach

## Policy Contributions

Glassier uses YAML policy files in the `policies/` directory. When contributing policies:

- Follow the existing policy schema
- Include clear descriptions
- Document any required IAM Identity Center groups
- Test that policies load correctly

## Questions?

- Open a [GitHub Discussion](https://github.com/AirHelp-OSP/glassier/discussions) for general questions
- Open an [Issue](https://github.com/AirHelp-OSP/glassier/issues) for bugs or feature requests
- Report security vulnerabilities privately via [GitHub private vulnerability reporting](https://github.com/AirHelp-OSP/glassier/security/advisories/new)
