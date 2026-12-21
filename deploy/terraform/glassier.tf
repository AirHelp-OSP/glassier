module "ecs_service" {
  source  = "terraform-aws-modules/ecs/aws//modules/service"
  version = "7.7.0"

  name        = "glassier"
  cluster_arn = module.ecs_cluster.arn

  cpu                = 256
  memory             = 512
  desired_count      = 1
  enable_autoscaling = false

  volume = {
    config = {}
  }

  container_definitions = {
    init = {
      image                  = "public.ecr.aws/aws-cli/aws-cli:2.24.0"
      essential              = false
      readonlyRootFilesystem = false
      entrypoint             = ["/bin/sh", "-c"]
      # The parameter version is part of the command, so a changed policy file rolls out a new task definition.
      command = [join(" && ", [
        for file, parameter in aws_ssm_parameter.policy :
        "aws ssm get-parameter --region ${data.aws_region.current.region} --name ${parameter.name}:${parameter.version} --query Parameter.Value --output text > /config/${file}"
      ])]
      mountPoints = [
        {
          sourceVolume  = "config"
          containerPath = "/config"
        }
      ]
    }

    glassier = {
      image                  = "ghcr.io/airhelp-osp/glassier:X.Y.Z"
      readonlyRootFilesystem = false
      portMappings = [
        {
          name          = "http"
          containerPort = 8080
          hostPort      = 8080
          protocol      = "tcp"
        }
      ]
      environment = [
        { name = "POLICIES_PATH", value = "/config" },
        { name = "AWS_REGION", value = "eu-west-1" },
        { name = "AWS_SSO_INSTANCE_ARN", value = "arn:aws:sso:::instance/ssoins-0123456789abcdef" },
        { name = "AWS_IDENTITY_STORE_ID", value = "d-0123456789" },
        { name = "BASE_URL", value = "https://glassier.example.com" },
        { name = "OIDC_ISSUER", value = "https://idp.example.com" },
        { name = "OIDC_REDIRECT_URL", value = "https://glassier.example.com/auth/callback" },
        { name = "ADMIN_GROUP", value = "platform" },
      ]
      secrets = [
        { name = "DATABASE_URL", valueFrom = "/glassier/DATABASE_URL" },
        { name = "OIDC_CLIENT_ID", valueFrom = "/glassier/OIDC_CLIENT_ID" },
        { name = "OIDC_CLIENT_SECRET", valueFrom = "/glassier/OIDC_CLIENT_SECRET" },
        { name = "SESSION_SECRET", valueFrom = "/glassier/SESSION_SECRET" },
        { name = "SLACK_BOT_TOKEN", valueFrom = "/glassier/SLACK_BOT_TOKEN" },
        { name = "SLACK_APP_TOKEN", valueFrom = "/glassier/SLACK_APP_TOKEN" },
      ]
      mountPoints = [
        {
          sourceVolume  = "config"
          containerPath = "/config"
          readOnly      = true
        }
      ]
      dependsOn = [
        {
          containerName = "init"
          condition     = "SUCCESS"
        }
      ]
    }
  }

  subnet_ids = ["subnet-0123456789abcdef0", "subnet-0fedcba9876543210"]
  security_group_egress_rules = {
    all = {
      ip_protocol = "-1"
      cidr_ipv4   = "0.0.0.0/0"
    }
  }

  task_exec_ssm_param_arns = [
    "arn:aws:ssm:${data.aws_region.current.region}:${data.aws_caller_identity.current.account_id}:parameter/glassier/*"
  ]
  task_exec_iam_role_policies = {
    kms-decrypt = aws_iam_policy.execution.arn
  }
  tasks_iam_role_policies = {
    glassier = aws_iam_policy.task.arn
  }
}
