# Glassier on AWS ECS (Fargate)

An example Terraform configuration that runs Glassier as a Fargate service, built on the
[terraform-aws-modules/ecs](https://registry.terraform.io/modules/terraform-aws-modules/ecs/aws) cluster and service modules.

It has not been applied as-is. Treat it as a starting point and review the plan before you use it.

## What it creates

- An ECS cluster named `infra` and a Fargate service with one task.
- A task definition with two containers. `init` reads the policy files from Parameter Store and writes them to a shared volume, then `glassier` starts with `POLICIES_PATH` pointing at that volume.
- One Parameter Store parameter per policy file in `policies/`.
- The task execution role and the task role, a security group and a CloudWatch log group per container (all created by the service module).

## Files

| File | Contents |
|---|---|
| `data.tf` | Data sources: account, region and the Parameter Store KMS key |
| `ecs-cluster.tf` | The ECS cluster |
| `glassier.tf` | The Glassier service and task definition |
| `policies.tf` | The Parameter Store parameters that hold the policy files |
| `iam.tf` | The IAM policies attached to the task execution role and the task role |
| `versions.tf` | Version constraints |
| `policies/` | Example policy files: self-approved read-only access and break-glass administrator access that needs an approval. Replace them with your own |

## What you bring

- **Network.** Private subnets with outbound internet access. Glassier talks to Slack over Socket Mode, an outbound websocket, so Slack needs no inbound URL.
- **Access to the web UI.** Out of scope for this example: the service has no load balancer and its security group has no ingress rule. To reach the web UI and the OIDC callback (`BASE_URL`, `OIDC_REDIRECT_URL`), put your own load balancer or private connectivity in front of port `8080` (health check path `/health`) and allow it in the security group of the service (`module.ecs_service.security_group_id`).
- **Database.** A PostgreSQL database reachable from the subnets. The default SQLite file would be lost on every task restart. Allow the security group of the service in the database security group.
- **AWS account.** Deploy in the IAM Identity Center management account or in its delegated administrator account. `AWS_REGION` must be the region of the Identity Center instance.
- **Secrets.** Terraform does not manage the secret values, so they stay out of the state. Create one `SecureString` parameter per entry of the `secrets` list in `glassier.tf` before the first apply:

  ```sh
  aws ssm put-parameter --type SecureString --name /glassier/DATABASE_URL --value 'postgres://user:password@host:5432/glassier'
  aws ssm put-parameter --type SecureString --name /glassier/OIDC_CLIENT_ID --value '...'
  aws ssm put-parameter --type SecureString --name /glassier/OIDC_CLIENT_SECRET --value '...'
  aws ssm put-parameter --type SecureString --name /glassier/SESSION_SECRET --value "$(openssl rand -hex 32)"
  aws ssm put-parameter --type SecureString --name /glassier/SLACK_BOT_TOKEN --value 'xoxb-...'
  aws ssm put-parameter --type SecureString --name /glassier/SLACK_APP_TOKEN --value 'xapp-...'
  ```

## Usage

There are no input variables. The values in the `.tf` files are placeholders: replace the image tag, the subnet IDs and the environment variables in `glassier.tf` with your own.

```sh
terraform init
terraform apply
```

Adjust the groups, accounts and permission sets in `policies/` to your IAM Identity Center setup before the first apply. Changing a policy file and applying again registers a new task definition and redeploys the service.

## IAM

| Role | Permissions | Why |
|---|---|---|
| Task execution role | `ssm:GetParameters` on `/glassier/*`, `kms:Decrypt` on the Parameter Store key, image pull and logs | ECS injects the secrets into the container |
| Task role | `ssm:GetParameter` on `/glassier/policies/*` | The init container reads the policy files |
| Task role | IAM Identity Center, Identity Store, Organizations and SSO role permissions | Same policy as [`docs/aws-iam-policy.json`](../../docs/aws-iam-policy.json) |

To limit which permission sets Glassier can assign, narrow the `permissionSet` resource in `iam.tf` as described in the main README.

## Notes

- A standard Parameter Store parameter holds up to 4 KB. Split larger policy files, or set `tier = "Advanced"` on `aws_ssm_parameter.policy` for up to 8 KB.
- If the parameters are encrypted with a customer managed key, change the alias in `data.tf`.
