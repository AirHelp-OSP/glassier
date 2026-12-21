resource "aws_iam_policy" "execution" {
  name = "glassier-execution"

  policy = jsonencode({
    Version = "2012-10-17"
    Statement = [
      {
        Sid      = "DecryptSecureStringParameters"
        Effect   = "Allow"
        Action   = ["kms:Decrypt"]
        Resource = data.aws_kms_alias.ssm.target_key_arn
      }
    ]
  })
}

resource "aws_iam_policy" "task" {
  name = "glassier-task"

  policy = jsonencode({
    Version = "2012-10-17"
    Statement = [
      {
        Sid      = "ReadPolicyFiles"
        Effect   = "Allow"
        Action   = ["ssm:GetParameter"]
        Resource = "arn:aws:ssm:${data.aws_region.current.region}:${data.aws_caller_identity.current.account_id}:parameter/glassier/policies/*"
      },
      {
        Sid    = "ManageAccountAssignments"
        Effect = "Allow"
        Action = [
          "sso:CreateAccountAssignment",
          "sso:DeleteAccountAssignment",
          "sso:DescribeAccountAssignmentCreationStatus",
          "sso:DescribeAccountAssignmentDeletionStatus"
        ]
        Resource = [
          "arn:aws:sso:::account/*",
          "arn:aws:sso:::instance/*",
          "arn:aws:sso:::permissionSet/*/*"
        ]
      },
      {
        Sid    = "ReadIdentityStoreAndSSO"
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
          "sso:ListAccountAssignments"
        ]
        Resource = "*"
      },
      {
        Sid    = "ReadOrganizationsAccounts"
        Effect = "Allow"
        Action = [
          "organizations:ListAccounts",
          "organizations:DescribeAccount"
        ]
        Resource = "*"
      },
      {
        Sid      = "ReadSAMLProvider"
        Effect   = "Allow"
        Action   = ["iam:GetSAMLProvider"]
        Resource = "arn:aws:iam::*:saml-provider/AWSSSO_*_DO_NOT_DELETE"
      },
      {
        Sid    = "ManageSSOProvisionedRoles"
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
        Resource = "arn:aws:iam::*:role/aws-reserved/sso.amazonaws.com/*"
      }
    ]
  })
}
