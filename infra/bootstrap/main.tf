# Bootstrap: aplicado UMA vez, localmente, por quem administra a conta.
# Cria o bucket do state remoto e a role que o GitHub Actions assume via OIDC
# (sem chaves de longa duração). O state deste diretório fica local
# (terraform.tfstate, ignorado no git); se perder, recupere com terraform import.

terraform {
  required_version = ">= 1.10"
  required_providers {
    aws = { source = "hashicorp/aws", version = "~> 6.0" }
  }
}

provider "aws" {
  region              = var.regiao
  allowed_account_ids = [var.conta_aws]
  default_tags { tags = { projeto = "atesta", gerenciado_por = "terraform" } }
}

variable "conta_aws" {
  description = "ID da conta AWS do Atesta (12 dígitos). Trava: o Terraform recusa rodar com credenciais de qualquer outra conta."
  type        = string
  validation {
    condition     = can(regex("^[0-9]{12}$", var.conta_aws))
    error_message = "conta_aws deve ter 12 dígitos."
  }
}

variable "regiao" {
  type    = string
  default = "sa-east-1"
}

variable "sub_oidc_repositorio" {
  description = <<-EOT
    Prefixo do "sub" do token OIDC do repositório autorizado a fazer deploy. O repositório usa o
    subject imutável do GitHub (dono@id/repo@id), que não é herdado por outro repositório com o
    mesmo nome depois de renomear ou transferir. Confira com:
    gh api repos/<dono>/<repo>/actions/oidc/customization/sub --jq .sub_claim_prefix
  EOT
  type        = string
  default     = "repo:gatolegal@367561438/atesta@1491429754"
}

data "aws_caller_identity" "atual" {}

locals {
  bucket_state = "atesta-tfstate-${data.aws_caller_identity.atual.account_id}"
}

resource "aws_s3_bucket" "state" {
  bucket = local.bucket_state
  lifecycle { prevent_destroy = true }
}

resource "aws_s3_bucket_versioning" "state" {
  bucket = aws_s3_bucket.state.id
  versioning_configuration { status = "Enabled" }
}

# trivy:ignore:AWS-0132 -- SSE-S3 (AES-256, chave da AWS) basta para o state; chave KMS própria custa US$ 1/mês (opção paga).
resource "aws_s3_bucket_server_side_encryption_configuration" "state" {
  bucket = aws_s3_bucket.state.id
  rule {
    apply_server_side_encryption_by_default { sse_algorithm = "AES256" }
  }
}

resource "aws_s3_bucket_public_access_block" "state" {
  bucket                  = aws_s3_bucket.state.id
  block_public_acls       = true
  block_public_policy     = true
  ignore_public_acls      = true
  restrict_public_buckets = true
}

resource "aws_s3_bucket_policy" "state" {
  bucket = aws_s3_bucket.state.id
  policy = jsonencode({
    Version = "2012-10-17"
    Statement = [{
      Sid       = "SomenteTLS"
      Effect    = "Deny"
      Principal = "*"
      Action    = "s3:*"
      Resource  = [aws_s3_bucket.state.arn, "${aws_s3_bucket.state.arn}/*"]
      Condition = { Bool = { "aws:SecureTransport" = "false" } }
    }]
  })
}

# --- OIDC do GitHub Actions

resource "aws_iam_openid_connect_provider" "github" {
  url            = "https://token.actions.githubusercontent.com"
  client_id_list = ["sts.amazonaws.com"]
}

# Só jobs do environment "prod" deste repositório (que exige aprovação
# manual no GitHub) assumem a role. PRs e forks não.
resource "aws_iam_role" "deploy" {
  name = "atesta-github-deploy"
  assume_role_policy = jsonencode({
    Version = "2012-10-17"
    Statement = [{
      Effect    = "Allow"
      Principal = { Federated = aws_iam_openid_connect_provider.github.arn }
      Action    = "sts:AssumeRoleWithWebIdentity"
      Condition = {
        StringEquals = {
          "token.actions.githubusercontent.com:aud" = "sts.amazonaws.com"
          "token.actions.githubusercontent.com:sub" = "${var.sub_oidc_repositorio}:environment:prod"
        }
      }
    }]
  })
}

# Permissões do deploy: restritas aos serviços e, onde a AWS permite, aos
# recursos com prefixo "atesta". CloudFront e SES não aceitam restrição por
# nome na criação.
resource "aws_iam_role_policy" "deploy" {
  name = "atesta-deploy"
  role = aws_iam_role.deploy.id
  policy = jsonencode({
    Version = "2012-10-17"
    Statement = [
      {
        Sid      = "State"
        Effect   = "Allow"
        Action   = ["s3:ListBucket", "s3:GetObject", "s3:PutObject", "s3:DeleteObject"]
        Resource = [aws_s3_bucket.state.arn, "${aws_s3_bucket.state.arn}/*"]
      },
      {
        Sid    = "RecursosAtesta"
        Effect = "Allow"
        Action = [
          "dynamodb:*", "sqs:*", "lambda:*", "logs:*", "sns:*", "ssm:*", "cloudwatch:*",
          "s3:CreateBucket", "s3:DeleteBucket", "s3:ListBucket", "s3:GetBucket*", "s3:PutBucket*", "s3:DeleteBucketPolicy",
          "s3:GetEncryptionConfiguration", "s3:PutEncryptionConfiguration", "s3:GetLifecycleConfiguration", "s3:PutLifecycleConfiguration",
          "s3:GetAccelerateConfiguration", "s3:GetReplicationConfiguration", "s3:GetAnalyticsConfiguration", "s3:GetInventoryConfiguration",
          "s3:GetIntelligentTieringConfiguration", "s3:GetMetricsConfiguration", "s3:GetObjectLockConfiguration", "s3:GetObject", "s3:DeleteObject",
        ]
        Resource = [
          "arn:aws:dynamodb:*:*:table/atesta*",
          "arn:aws:s3:::atesta-*",
          "arn:aws:s3:::atesta-*/*",
          "arn:aws:sqs:*:*:atesta*",
          "arn:aws:lambda:*:*:function:atesta*",
          "arn:aws:lambda:*:*:event-source-mapping:*",
          "arn:aws:logs:*:*:log-group:/aws/lambda/atesta*",
          "arn:aws:logs:*:*:log-group:/aws/lambda/atesta*:*",
          "arn:aws:sns:*:*:atesta*",
          "arn:aws:ssm:*:*:parameter/atesta/*",
          "arn:aws:cloudwatch:*:*:alarm:atesta*",
        ]
      },
      {
        Sid      = "SemRestricaoPorRecurso"
        Effect   = "Allow"
        Action   = ["lambda:CreateEventSourceMapping", "lambda:GetEventSourceMapping", "lambda:ListEventSourceMappings", "logs:DescribeLogGroups", "logs:PutMetricFilter", "logs:DescribeMetricFilters", "logs:DeleteMetricFilter", "cloudfront:*", "ses:*", "sqs:ListQueues", "cloudwatch:DescribeAlarms", "ssm:DescribeParameters", "acm:RequestCertificate", "acm:ListCertificates"]
        Resource = "*"
      },
      {
        # Certificado do domínio próprio (o CloudFront só aceita us-east-1).
        Sid      = "CertificadoApp"
        Effect   = "Allow"
        Action   = ["acm:DescribeCertificate", "acm:ListTagsForCertificate", "acm:AddTagsToCertificate", "acm:RemoveTagsFromCertificate", "acm:DeleteCertificate"]
        Resource = "arn:aws:acm:us-east-1:${data.aws_caller_identity.atual.account_id}:certificate/*"
      },
      {
        Sid      = "RolesDasLambdas"
        Effect   = "Allow"
        Action   = ["iam:GetRole", "iam:CreateRole", "iam:DeleteRole", "iam:UpdateAssumeRolePolicy", "iam:TagRole", "iam:UntagRole", "iam:ListRolePolicies", "iam:ListAttachedRolePolicies", "iam:GetRolePolicy", "iam:PutRolePolicy", "iam:DeleteRolePolicy", "iam:ListInstanceProfilesForRole", "iam:PassRole"]
        Resource = "arn:aws:iam::${data.aws_caller_identity.atual.account_id}:role/atesta-lambda-*"
      },
    ]
  })
}

output "bucket_state" { value = aws_s3_bucket.state.bucket }
output "role_deploy" { value = aws_iam_role.deploy.arn }
