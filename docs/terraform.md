# Terraform & IAM Configuration

This document provides example Terraform configuration for deploying Glassier on AWS ECS with the required IAM permissions.

For a complete example with the ECS cluster, service, task definition and Parameter Store configuration, see [`deploy/terraform`](../deploy/terraform).

## IAM Roles

Glassier requires two IAM roles:

- **Task role** (`glassier`) — used by the running container to manage SSO account assignments and IAM resources
- **Execution role** (`glassier-execution`) — used by ECS to pull container images and write logs

## Example Configuration

```hcl
data "aws_caller_identity" "current" {}

# ---------------------
# Task Role
# ---------------------

resource "aws_iam_role" "glassier" {
  name = "glassier"
  path = "/"

  assume_role_policy = jsonencode({
    Version = "2012-10-17"
    Statement = [
      {
        Effect = "Allow"
        Principal = {
          Service = "ecs-tasks.amazonaws.com"
        }
        Action = "sts:AssumeRole"
      }
    ]
  })

  tags = {
    Purpose     = "Break-glass SSO access management"
    Description = "IAM task role for emergency read-only access via direct permission set assignment"
  }
}

resource "aws_iam_role_policy" "glassier_break_glass" {
  name = "BreakGlassAccountAssignment"
  role = aws_iam_role.glassier.name

  policy = jsonencode({
    Version = "2012-10-17"
    Statement = [
      {
        Effect = "Allow"
        Action = [
          "sso:CreateAccountAssignment",
          "sso:DeleteAccountAssignment",
          "sso:DescribeAccountAssignmentCreationStatus",
          "sso:DescribeAccountAssignmentDeletionStatus"
        ]
        Resource = [
          aws_ssoadmin_permission_set.admin_break_glass.arn,
          "arn:aws:sso:::account/${data.aws_caller_identity.current.account_id}",
          "arn:aws:sso:::instance/*",
        ]
      },
      {
        Effect = "Allow"
        Action = [
          "identitystore:ListUsers",
          "identitystore:DescribeUser",
          "identitystore:GetUserId",
          "identitystore:GetGroupId",
          "identitystore:ListGroupMemberships",
          "sso:ListInstances",
          "sso:ListPermissionSets",
          "sso:ListAccountsForProvisionedPermissionSet",
          "sso:DescribePermissionSet",
          "sso:ListAccountAssignments",
        ]
        Resource = "*"
      },
      {
        Effect = "Allow"
        Action = [
          "organizations:ListAccounts",
          "organizations:DescribeAccount",
        ]
        Resource = "*"
      },
      {
        Effect = "Allow"
        Action = [
          "iam:GetSAMLProvider"
        ]
        Resource = "arn:aws:iam::${data.aws_caller_identity.current.account_id}:saml-provider/AWSSSO_*_DO_NOT_DELETE"
      },
      {
        Effect = "Allow"
        Action = [
          "iam:CreateRole",
          "iam:GetRole",
          "iam:DeleteRole",
          "iam:AttachRolePolicy",
          "iam:DetachRolePolicy",
          "iam:PutRolePolicy",
          "iam:DeleteRolePolicy",
          "iam:ListRolePolicies",
          "iam:ListAttachedRolePolicies"
        ]
        Resource = "arn:aws:iam::${data.aws_caller_identity.current.account_id}:role/aws-reserved/sso.amazonaws.com/*"
      }
    ]
  })
}

# ---------------------
# Execution Role
# ---------------------

resource "aws_iam_role" "glassier_execution" {
  name = "glassier-execution"
  path = "/"

  assume_role_policy = jsonencode({
    Version = "2012-10-17"
    Statement = [
      {
        Effect = "Allow"
        Principal = {
          Service = "ecs-tasks.amazonaws.com"
        }
        Action = "sts:AssumeRole"
      }
    ]
  })

  tags = {
    Purpose     = "Break-glass SSO access management"
    Description = "ECS execution role for pulling images and writing logs"
  }
}

resource "aws_iam_role_policy_attachment" "glassier_execution" {
  role       = aws_iam_role.glassier_execution.name
  policy_arn = "arn:aws:iam::aws:policy/service-role/AmazonECSTaskExecutionRolePolicy"
}
```

## ECS Task Definition

Reference the roles in your ECS task definition:

```hcl
resource "aws_ecs_task_definition" "glassier" {
  # ...
  task_role_arn      = aws_iam_role.glassier.arn
  execution_role_arn = aws_iam_role.glassier_execution.arn
  # ...
}
```

## Permission Breakdown

| Permission Group | Purpose |
|---|---|
| `sso:CreateAccountAssignment`, `sso:DeleteAccountAssignment` | Grant and revoke temporary SSO access |
| `sso:Describe*Status` | Poll assignment creation/deletion status |
| `identitystore:*` | Look up users and group memberships in IAM Identity Center |
| `sso:List*`, `sso:Describe*` | Enumerate permission sets and account assignments |
| `organizations:ListAccounts`, `organizations:DescribeAccount` | Resolve AWS account aliases to account IDs at startup |
| `iam:GetSAMLProvider` | Read SSO SAML provider configuration |
| `iam:*Role*` | Manage SSO-provisioned roles under `aws-reserved/sso.amazonaws.com/` |
