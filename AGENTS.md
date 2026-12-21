# Glassier

## Project Overview
Break glass policy system for temporary elevated IAM access.

## Tech Stack
- Go 1.23+, Gin, HTMX, Cobra, uber-go/fx
- Bun ORM (SQLite for dev), caarlos0/env, yaml.v3
- zitadel/oidc, slack-go/slack, aws-sdk-go-v2
- Zap, Sentry, OpenTelemetry, Prometheus
- gocron, Ginkgo/Gomega

## Conventions
- Repository pattern with interfaces in `internal/repository/`
- Domain types in `internal/domain/` — no external dependencies
- All business logic in `internal/service/`
- HTTP handlers in `internal/handler/` — thin, delegate to services
- Slack package is a thin adapter over services
- IAM provider is an interface for cloud-provider swapping
- Testing with Ginkgo/Gomega, TDD approach
- YAML policies in `policies/` directory

## Commands
- Run: `go run ./cmd/glassier serve`
- Test: `go run github.com/onsi/ginkgo/v2/ginkgo ./...`
- Build: `go build -o bin/glassier ./cmd/glassier`
- Lint: `golangci-lint run`
- Do NOT use `go build ./...` — it will also build magefiles

## UI Rules
- Do not use `hx-confirm` dialogs — no confirmation popups for actions

## Frontend

You can run the app with correct envs using `task run:dev` and access WEB UI using Playwright CLI.

To login you can use `user@example.com` and `password` as credentials.

## Commits and pull requests

- Write commit messages and PR titles as [Conventional Commits](https://www.conventionalcommits.org): `feat:`, `fix:`, `chore:`, `docs:` and so on.
- The PR title is what counts for releases. Release Drafter labels a PR from its title (and branch name), not from its commits: `feat…` gets `feature` (minor bump), `fix…` gets `fix` (patch bump). Anything else is a patch.
- Mark a breaking change with `!` or a `BREAKING CHANGE:` footer, and also add the `breaking` label to the PR by hand. Release Drafter does not read `!` or the footer, so without the label the release is not a major.
