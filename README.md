<!-- TODO: Add project logo -->
<!-- <p align="center">
  <img src="docs/assets/logo.png" alt="Glassier Logo" width="200">
</p> -->

<h1 align="center">Glassier</h1>

<p align="center">
  <strong>Break glass access management for cloud infrastructure</strong>
</p>

<p align="center">
  <a href="https://goreportcard.com/report/github.com/AirHelp-OSP/glassier"><img src="https://goreportcard.com/badge/github.com/AirHelp-OSP/glassier" alt="Go Report Card"></a>
  <a href="https://github.com/AirHelp-OSP/glassier/releases"><img src="https://img.shields.io/github/v/release/AirHelp-OSP/glassier" alt="Release"></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/License-Apache%202.0-blue.svg" alt="License"></a>
  <a href="https://golang.org/doc/go1.23"><img src="https://img.shields.io/badge/Go-1.23+-00ADD8?logo=go" alt="Go Version"></a>
</p>

<p align="center">
  <a href="#features">Features</a> •
  <a href="#screenshots">Screenshots</a> •
  <a href="#quick-start">Quick Start</a> •
  <a href="#documentation">Documentation</a> •
  <a href="#contributing">Contributing</a>
</p>

---

Glassier is a break glass policy system for temporary elevated IAM access. Users request emergency access via Slack or web UI, approvers approve via Slack, and Glassier provisions a scoped IAM role with automatic expiry.

**Supported cloud providers:**
- AWS (via IAM Identity Center)

## Features

- **Multi-channel access requests** — Request break glass access via Slack slash commands or web UI
- **Policy-as-code** — YAML-driven configuration for teams, roles, approval rules, and duration limits
- **Slack-native approvals** — Interactive approve/deny buttons directly in Slack
- **Scoped IAM provisioning** — Automatic IAM role creation scoped to the requesting user
- **Auto-expiry** — Sessions automatically expire and IAM roles are revoked
- **Full audit trail** — Complete audit log of all requests, approvals, and IAM actions
- **Enterprise SSO** — OIDC authentication with any compliant identity provider
- **Observability built-in** — OpenTelemetry traces, Prometheus metrics, Sentry error tracking

## Screenshots

<p align="center">
  <img src="docs/assets/screenshots/dashboard-light.png" alt="Dashboard - light theme" width="45%">
  <img src="docs/assets/screenshots/dashboard-dark.png" alt="Dashboard - dark theme" width="45%">
</p>

<p align="center">
  <img src="docs/assets/screenshots/request-light.png" alt="New request - light theme" width="45%">
  <img src="docs/assets/screenshots/request-dark.png" alt="New request - dark theme" width="45%">
</p>

## Quick Start

### Prerequisites

- Go 1.25+
- Docker and Docker Compose
- AWS account with IAM Identity Center configured
- Slack workspace with bot permissions

### Installation

```bash
# Clone the repository
git clone https://github.com/AirHelp-OSP/glassier.git
cd glassier

# Build the binary
go build -o bin/glassier ./cmd/glassier

# Or use Docker
docker build -t glassier .
```

### Running locally

```bash
# Start the server
go run ./cmd/glassier serve
```

## Deployment

### Container image

Release images are published to the GitHub Container Registry and can be pulled without building anything:

```bash
docker pull ghcr.io/airhelp-osp/glassier:latest
```

> **Warning:** `latest` moves with every release. In production, pin the image to the latest available semver version, for example `ghcr.io/airhelp-osp/glassier:X.Y.Z`. The versions are listed on the [releases page](https://github.com/AirHelp-OSP/glassier/releases).

### AWS ECS

[`deploy/terraform`](deploy/terraform) is a Terraform example that runs Glassier on AWS ECS (Fargate). It creates the ECS cluster, the service and its task definition, stores the policy files in Parameter Store, reads the secrets from Parameter Store and sets up the IAM permissions. See its [README](deploy/terraform/README.md) for what you need to bring.

## Documentation

### How It Works

1. **Request** — User requests break glass access via Slack or web UI
2. **Validate** — Glassier validates the request against YAML policy
3. **Notify** — Approval notification sent to designated approvers in Slack
4. **Approve** — Approver approves or denies via Slack buttons
5. **Activate** — User activates the approved request, Glassier provisions IAM access
6. **Access** — User accesses the target account via the provisioned permission set
7. **Expire** — Session auto-expires after the configured duration, IAM access is revoked

#### Request Lifecycle

```mermaid
stateDiagram-v2
    [*] --> Pending: User creates request

    Pending --> Approved: Approver approves
    Pending --> Denied: Approver denies

    Approved --> Active: User activates
    Approved --> Expired: Not activated within 24h (cron)
    Approved --> Expired: User or approver deactivates

    Active --> Revoked: Session duration expires (cron)
    Active --> Revoked: User or approver revokes manually

    Denied --> [*]
    Expired --> [*]
    Revoked --> [*]
```

#### Approval Flow

```mermaid
flowchart TD
    A[Approve/Deny action received] --> B{Is approver the requester?}
    B -- Yes --> C{policy.approval.self = true?}
    C -- Yes --> D[Allowed]
    C -- No --> E[Rejected: self-approval not allowed]
    B -- No --> F{Email in policy.approval.users?}
    F -- Yes --> D
    F -- No --> G{Member of policy.approval.groups?}
    G -- Yes --> D
    G -- No --> H[Rejected: not authorized for this policy]
    D --> I[Update request status]
    I --> J[Create audit log]
    J --> K[Update Slack message]
```

### Background Jobs

Glassier runs two scheduled background jobs to manage request and session lifecycle:

| Job | Frequency | Purpose |
| --- | --------- | ------- |
| **Session cleanup** | Every 1 minute | Revokes expired active sessions |
| **Stale approval expiry** | Every 1 hour | Expires approved requests not activated within 24 hours |

#### Session Cleanup

Runs every **1 minute**. Finds all sessions where `expires_at <= now` and `revoked_at IS NULL`, then for each:

1. Calls IAM provider to delete the account assignment (removes the provisioned role)
2. Marks the session as revoked in the database
3. Updates the parent request status to `revoked`
4. Creates audit log entries (`session_revoked`, `role_revoked`) with actor `system`
5. Sends Slack notification

#### Stale Approval Expiry

Runs every **1 hour**. Finds all requests with status `approved` where `updated_at` is older than **24 hours**, then for each:

1. Updates request status to `expired`
2. Creates audit log entry (`request_expired`) with actor `system` and detail "Approved request expired after 24h without activation"
3. Sends Slack notification

This prevents approved requests from sitting indefinitely without activation. Users must activate within 24 hours or re-request access.

### Authorization Model

#### Who can request access

A user can create a break glass request for a policy only if they are a member of the policy's `group` in AWS IAM Identity Center (e.g., `group: "Admin"` means only members of the "Admin" group can request that policy).

#### Who can approve/deny

Approval is governed by the `approval` section of each policy:

- `groups` — list of Identity Center group names whose members can approve or deny requests
- `users` — list of individual user emails who can approve or deny requests
- `self` — if `true`, the requester can approve their own request
- `required_count` — number of approvals required before the request can be activated

#### Who can revoke a session

An active session can be revoked by:

- **The requesting user** — the person who originally created the request (self-revoke)
- **Approver group members or designated users** — any user who belongs to one of the policy's `groups` or is listed in `users`
- **System** — the scheduler automatically revokes sessions when they expire

### Policy Configuration

Policies are defined in YAML files in the `policies/` directory:

```yaml
policies:
  - name: admin
    description: "Emergency admin access to production"
    group: "Admin"                    # who can request
    account_ids:
      - "123456789012"
    permission_sets:
      - name: "AdministratorAccess"
        arn: "arn:aws:sso:::permissionSet/ssoins-xxx/ps-admin"
    approval:
      self: false
      groups:                         # who can approve/deny/revoke
        - "platform-eng-leads"
      users:
        - "admin@example.com"
      required_count: 1
    duration:
      default: 1h
      max: 4h
```

### Notifications

Slack notifications are direct messages only, and each user chooses their own under **Settings → Notifications** (the gear icon at the bottom of the sidebar). Every notification is off until the user turns it on; policies no longer configure them.

<p align="center">
  <img src="docs/assets/screenshots/settings-icon.png" alt="Settings gear icon at the bottom of the sidebar" width="35%">
  <img src="docs/assets/screenshots/settings-notifications.png" alt="Settings - Notifications" width="60%">
</p>

| Group    | Notification                                  | Sent to                                                         |
| -------- | --------------------------------------------- | --------------------------------------------------------------- |
| Personal | My request was approved                       | The requester, when someone else approves their request         |
| Personal | My session started                            | The requester                                                   |
| Personal | 15 minutes before my session ends             | The requester, once for each expiry                             |
| Personal | My session ended                              | The requester, when the access expires or is revoked            |
| Personal | My request is waiting for my own approval     | The requester, for a policy with `self: true`                   |
| Team     | Someone from my team needs an approval        | The policy's approvers                                          |
| Team     | Someone from my team asks to extend a session | The policy's approvers                                          |
| Team     | Someone from my team started a session        | The policy's approvers                                          |
| Team     | Someone from my team ended a session          | The policy's approvers                                          |

Your team is everyone whose requests you can approve: you are in the policy's approver `users` or a member of one of its approver `groups`. Users are matched to Slack by email, and the requester never gets a team notification about their own request. Approval starts the session right away, so a requester who turned on both "request approved" and "session started" gets one message.

<details>
<summary>Example Slack messages for each notification</summary>

These are mock renderings of the message payloads Glassier sends, with example data. They are not screenshots from Slack.

<img src="docs/assets/screenshots/notification-my-request-approved.png" alt="Example Slack message: My request was approved" width="60%">

<img src="docs/assets/screenshots/notification-my-session-started.png" alt="Example Slack message: My session started" width="60%">

<img src="docs/assets/screenshots/notification-my-session-expiring.png" alt="Example Slack message: 15 minutes before my session ends" width="60%">

<img src="docs/assets/screenshots/notification-my-session-ended.png" alt="Example Slack message: My session ended" width="60%">

<img src="docs/assets/screenshots/notification-my-request-pending.png" alt="Example Slack message: My request is waiting for my own approval" width="60%">

<img src="docs/assets/screenshots/notification-team-approval-needed.png" alt="Example Slack message: Someone from my team needs an approval" width="60%">

<img src="docs/assets/screenshots/notification-team-extension-needed.png" alt="Example Slack message: Someone from my team asks to extend a session" width="60%">

<img src="docs/assets/screenshots/notification-team-session-started.png" alt="Example Slack message: Someone from my team started a session" width="60%">

<img src="docs/assets/screenshots/notification-team-session-ended.png" alt="Example Slack message: Someone from my team ended a session" width="60%">

</details>

### Identity Mapping

Glassier uses the **user email address** as the primary identifier to link identities across all integrated systems:

| System                      | How email is used                                           |
| --------------------------- | ----------------------------------------------------------- |
| **OIDC**                    | Identifies you in the web UI                                |
| **Slack**                   | Matches you when using slash commands or approving requests |
| **AWS IAM Identity Center** | Looks up group memberships and provisions break glass roles |

All group references in policies (e.g., `group` for requesters, `groups` for approvers) refer to **AWS IAM Identity Center group memberships**. The `users` field allows designating individual approvers by email. Glassier queries Identity Center to determine which groups a user belongs to based on their email.

> **Important:** All three systems must have the same email address for a user to function correctly. If your Slack email differs from your OIDC or AWS Identity Center email, requests and approvals will fail to match.

### Providers

#### AWS

Glassier integrates with **AWS IAM Identity Center** (formerly AWS SSO) to grant temporary elevated access. It does this by creating and deleting **account assignments** — the link between a user, a permission set, and an AWS account.

When Glassier provisions access, the following happens:

1. Glassier calls `sso:CreateAccountAssignment` to assign the configured **permission set** to the **user** on the target **AWS account**
2. IAM Identity Center receives the assignment and provisions an `AWSReservedSSO_*` IAM role in the target account — this role corresponds to the permission set and contains the policies defined in it
3. The user can now assume the provisioned role (e.g. via the AWS SSO portal or CLI) and has the permissions defined by the permission set
4. When the session expires (or is revoked), Glassier calls `sso:DeleteAccountAssignment`, and IAM Identity Center removes the provisioned role from the target account

This means Glassier **never directly creates IAM roles or attaches policies**. It only manages SSO account assignments, and IAM Identity Center handles all IAM role lifecycle operations under the hood.

#### IAM Permissions

Glassier requires specific IAM permissions to manage SSO account assignments and IAM roles. See [`docs/aws-iam-policy.json`](docs/aws-iam-policy.json) for the full IAM policy, and [`docs/terraform.md`](docs/terraform.md) for a complete Terraform example with ECS task and execution roles. A full ECS (Fargate) deployment example lives in [`deploy/terraform`](deploy/terraform).

> **Note:** The policy includes IAM role management permissions (`iam:CreateRole`, `iam:DeleteRole`, etc.) scoped to the path `arn:aws:iam::*:role/aws-reserved/sso.amazonaws.com/*`. Although Glassier holds these permissions, it **cannot** create or modify roles in this path itself — this path is reserved exclusively for AWS IAM Identity Center. Any direct attempt to manage roles there will be rejected with:
>
> ```
> Cannot perform the operation on the protected role 'AWSReservedSSO_<RoleName>' - this role is only modifiable by AWS
> ```
>
> These permissions are required because AWS IAM Identity Center **delegates** role provisioning through the caller's IAM credentials. When Glassier creates an SSO account assignment, Identity Center creates the corresponding `AWSReservedSSO_*` role on Glassier's behalf, using Glassier's IAM permissions to do so.

#### Restricting Permission Sets

You can limit which permission sets Glassier is allowed to assign by scoping the `sso:CreateAccountAssignment` and `sso:DeleteAccountAssignment` actions in the IAM policy to specific permission set ARNs. Instead of allowing all permission sets:

```json
"Resource": [
  "arn:aws:sso:::permissionSet/*/*"
]
```

List only the permission sets you want Glassier to manage:

```json
"Resource": [
  "arn:aws:sso:::permissionSet/ssoins-xxx/ps-readonly",
  "arn:aws:sso:::permissionSet/ssoins-xxx/ps-admin"
]
```

This acts as a guardrail at the IAM level — even if a policy YAML file references a permission set not included in this list, AWS will deny the assignment.

### Configuration

Glassier is configured via environment variables:

| Variable                      | Description                        | Required |
| ----------------------------- | ---------------------------------- | -------- |
| `DATABASE_URL`                | Database connection string         | Yes      |
| `OIDC_ISSUER`                 | OIDC provider issuer URL           | Yes      |
| `OIDC_CLIENT_ID`              | OIDC client ID                     | Yes      |
| `OIDC_CLIENT_SECRET`          | OIDC client secret                 | Yes      |
| `OIDC_REQUIRE_EMAIL_VERIFIED` | Require `email_verified` claim     | No       |
| `SESSION_SECRET`              | Session cookie signing key         | Yes      |
| `SLACK_BOT_TOKEN`             | Slack bot OAuth token              | Yes      |
| `SLACK_APP_TOKEN`             | Slack app-level token for Socket Mode | No |
| `AWS_REGION`                  | AWS region for IAM Identity Center | Yes      |
| `AWS_SSO_INSTANCE_ARN`        | IAM Identity Center instance ARN   | Yes      |
| `SENTRY_DSN`                  | Sentry DSN for error tracking      | No       |
| `OTEL_EXPORTER_OTLP_ENDPOINT` | OpenTelemetry collector endpoint   | No       |

### Slack App Setup

Glassier includes a Slack app manifest at [`docs/slack/app.yaml`](docs/slack/app.yaml) for easy app creation:

1. Go to [api.slack.com/apps](https://api.slack.com/apps) and click **Create New App**
2. Select **From an app manifest**
3. Choose your workspace and click **Next**
4. Select **YAML** format and paste the contents of `docs/slack/app.yaml`
5. Click **Next**, review the summary, then click **Create**
6. On the **Basic Information** page, under **App-Level Tokens**, click **Generate Token and Scopes**, add the `connections:write` scope and generate → set as `SLACK_APP_TOKEN` (starts with `xapp-`)
7. Go to **OAuth & Permissions** in the sidebar, click **Install to Workspace**, and authorize the app
8. Copy the **Bot User OAuth Token** → set as `SLACK_BOT_TOKEN`

Besides `/glassier`, users can open the request form by sending the bot any direct message from its **Messages** tab, so the bot does not need to be invited to a channel. This needs the `im:history` scope and the `message.im` bot event, both in the manifest.

The manifest enables Socket Mode, so Glassier opens an outbound websocket to Slack and needs no public request URL. Without `SLACK_APP_TOKEN` it logs a warning at startup and runs without Slack commands, interactions and events.

## Tech Stack

| Component     | Technology                                    |
| ------------- | --------------------------------------------- |
| Backend       | Go, Gin, Cobra, uber-go/fx                    |
| Frontend      | Go templates + HTMX                           |
| Database      | Bun ORM (SQLite for dev, PostgreSQL for prod) |
| Auth          | zitadel/oidc                                  |
| Slack         | slack-go/slack                                |
| AWS           | aws-sdk-go-v2                                 |
| Config        | caarlos0/env + gopkg.in/yaml.v3               |
| Observability | Zap, Sentry, OpenTelemetry, Prometheus        |
| Scheduling    | gocron                                        |
| Testing       | Ginkgo/Gomega                                 |

## Security

For detailed information about security features, see [docs/security.md](docs/security.md).

> **Warning: Network Access**
>
> Glassier should **not** be directly accessible from the public internet. The web UI contains sensitive access management functionality and should only be exposed via:
> - **Cloudflare Tunnel (cloudflared)** — Zero-trust access without exposing ports
> - **VPN** — Restrict access to users connected to your corporate network
> - **Private network** — Deploy within a private subnet accessible only to internal users
>
> Slack is reached over an outbound Socket Mode websocket, so no endpoint needs to be public.

If you discover a security vulnerability, please report it privately via [GitHub private vulnerability reporting](https://github.com/AirHelp-OSP/glassier/security/advisories/new) instead of using the public issue tracker.

## License

This project is licensed under the Apache License 2.0 - see the [LICENSE](LICENSE) file for details. Copyright and third-party attributions are in [NOTICE](NOTICE) and [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md).

---

<p align="center">
  Made with ♥ by <a href="https://github.com/letsgodevops">Let's Go DevOps</a> @ <a href="https://www.airhelp.com">AirHelp</a>
</p>
