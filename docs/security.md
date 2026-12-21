# Security

This document describes the security features implemented in Glassier and identifies areas for future improvement.

## Implemented Security Features

### Authentication (OIDC)

Glassier uses OpenID Connect (OIDC) for user authentication via the `zitadel/oidc/v3` library.

**Implementation details:**
- OIDC Relying Party (RP) setup with client credentials
- ID token validation and claims extraction
- Redirect URL validation for secure cookie configuration

**Files:** [auth_handler.go](../internal/handler/auth_handler.go), [router.go](../internal/handler/router.go)

### Session Management

User sessions are managed via signed cookies with security-focused defaults.

**Implementation details:**
- Signed session cookies using HMAC-SHA256
- Session expiration: 8 hours
- `HttpOnly` flag enabled (prevents JavaScript access)
- `SameSite=Lax` mode (partial CSRF protection)
- `Secure` flag automatically enabled when using HTTPS
- Constant-time HMAC verification to prevent timing attacks

**Files:** [auth.go](../internal/middleware/auth.go)

### Authorization Middleware

All routes are protected by authentication middleware except explicitly public paths.

**Public paths (no authentication required):**
- `/health` - Health check endpoint
- `/metrics` - Prometheus metrics
- `/auth/*` - Authentication flow endpoints

**Files:** [auth.go](../internal/middleware/auth.go)

### Input Validation

Request validation is implemented at multiple layers.

**Implementation details:**
- Huma API framework provides schema validation with `minLength`, `required` tags
- Business logic validation for policy existence, permission sets, group membership
- Duration constraint validation (requested vs. maximum allowed)
- YAML policy file validation on load

**Files:** [request_handler.go](../internal/handler/request_handler.go), [request.go](../internal/service/request.go), [policy_loader.go](../internal/config/policy_loader.go)

### Slack Transport Security

Glassier serves no Slack HTTP endpoints. Slack delivers commands, interactions and events over an outbound Socket Mode websocket authenticated by the app-level token (`SLACK_APP_TOKEN`).

**Files:** [socketmode.go](../internal/slack/socketmode.go)

### CORS (Cross-Origin Resource Sharing)

Cross-origin requests are restricted to explicitly allowed origins using `gin-contrib/cors`.

**Implementation details:**
- Allowed origins configured via `CORS_ALLOWED_ORIGINS` env var (comma-separated)
- Falls back to `BASE_URL` when not set
- Credentials (cookies) allowed for authenticated cross-origin requests
- Preflight responses cached for 24 hours
- Disallowed origins receive HTTP 403

**Files:** [app.go](../internal/app/app.go), [config.go](../internal/config/config.go)

### Security Headers

HTTP security headers are enforced via `gin-contrib/secure`, designed for deployment behind a reverse proxy that terminates SSL.

**Headers set:**

| Header | Value | Purpose |
|--------|-------|---------|
| `Strict-Transport-Security` | `max-age=315360000; includeSubdomains` | Enforce HTTPS (via `X-Forwarded-Proto`) |
| `X-Frame-Options` | `DENY` | Prevent clickjacking |
| `X-Content-Type-Options` | `nosniff` | Prevent MIME sniffing |
| `X-XSS-Protection` | `1; mode=block` | Legacy XSS filter |
| `X-Download-Options` | `noopen` | Prevent IE file execution |
| `Referrer-Policy` | `strict-origin-when-cross-origin` | Control referrer disclosure |
| `Content-Security-Policy` | See below | Prevent XSS and injection attacks |

**CSP policy:**
```
default-src 'self';
script-src 'self' 'unsafe-inline' https://unpkg.com https://cdn.jsdelivr.net;
style-src 'self' 'unsafe-inline';
connect-src 'self';
img-src 'self' data:;
font-src 'self';
base-uri 'self';
form-action 'self';
frame-ancestors 'none'
```

**Configuration:**
- `SECURE_DEV_MODE=true` disables all security headers for local development
- SSL redirect is off (reverse proxy handles TLS termination)
- HSTS is activated when the reverse proxy sets `X-Forwarded-Proto: https`

**Files:** [app.go](../internal/app/app.go), [config.go](../internal/config/config.go)

### Error Handling & Observability

Secure error handling prevents information leakage while maintaining observability.

**Implementation details:**
- Sentry integration captures errors without exposing internal details to users
- OpenTelemetry tracing for request tracking
- Prometheus metrics without high-cardinality labels
- Structured logging with Zap

**Files:** [app.go](../internal/app/app.go)

### Database Security

SQL injection is prevented through the ORM layer.

**Implementation details:**
- Bun ORM handles query parameterization
- No raw SQL queries with user input

## Reporting Security Vulnerabilities

If you discover a security vulnerability, please report it privately via [GitHub private vulnerability reporting](https://github.com/AirHelp-OSP/glassier/security/advisories/new) instead of using the public issue tracker. All security vulnerabilities will be promptly addressed.
