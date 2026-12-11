# Duas Lambdas Go (arm64, provided.al2023): web (Function URL atrás do
# CloudFront) e trabalhador (consumidor da fila). Uma role por função, com o
# mínimo de permissões.

locals {
  ambiente_comum = merge({
    ATESTA_ADAPTADORES     = "aws"
    ATESTA_TABELA          = aws_dynamodb_table.principal.name
    ATESTA_BUCKET          = aws_s3_bucket.certidoes.bucket
    ATESTA_FILA_URL        = aws_sqs_queue.pedidos.url
    ATESTA_EMAIL_REMETENTE = "Atesta <${var.email_remetente}>"
    ATESTA_SSM_PREFIXO     = local.prefixo_ssm
    ATESTA_NIVEL_LOG       = var.nivel_log
    }, var.dominio_app_ativo ? {
    # Com domínio próprio a URL pública não depende do CloudFront, então vai
    # direto no ambiente (tem precedência sobre o SSM): a troca recicla as
    # instâncias e nenhuma fica com a URL antiga lida na partida. Não use
    # local.url_publica aqui: ela cita a distribuição e criaria um ciclo.
    ATESTA_URL_BASE = "https://${local.dominio_app}"
  } : {})
  timeout_trabalhador = 120
  arn_ssm             = "arn:aws:ssm:${var.regiao}:${data.aws_caller_identity.atual.account_id}:parameter${local.prefixo_ssm}"
}

data "aws_iam_policy_document" "lambda_assume" {
  statement {
    actions = ["sts:AssumeRole"]
    principals {
      type        = "Service"
      identifiers = ["lambda.amazonaws.com"]
    }
  }
}

# --- web

resource "aws_iam_role" "web" {
  name               = "${local.nome}-lambda-web"
  assume_role_policy = data.aws_iam_policy_document.lambda_assume.json
}

data "aws_iam_policy_document" "web" {
  statement {
    sid       = "Logs"
    actions   = ["logs:CreateLogStream", "logs:PutLogEvents"]
    resources = ["${aws_cloudwatch_log_group.web.arn}:*"]
  }
  statement {
    sid = "Dados"
    actions = ["dynamodb:GetItem", "dynamodb:PutItem", "dynamodb:UpdateItem", "dynamodb:DeleteItem",
    "dynamodb:Query", "dynamodb:ConditionCheckItem"]
    resources = [aws_dynamodb_table.principal.arn, "${aws_dynamodb_table.principal.arn}/index/gsi1"]
  }
  statement {
    sid       = "Certidoes"
    actions   = ["s3:PutObject"]
    resources = ["${aws_s3_bucket.certidoes.arn}/pedidos/*"]
  }
  statement {
    sid       = "Fila"
    actions   = ["sqs:SendMessage"]
    resources = [aws_sqs_queue.pedidos.arn]
  }
  statement {
    sid       = "Email"
    actions   = ["ses:SendEmail", "ses:SendRawEmail"]
    resources = local.ses_identidades_envio # ver email.tf
    condition {
      test     = "StringEquals"
      variable = "ses:FromAddress"
      values   = [var.email_remetente]
    }
  }
  statement {
    sid       = "Configuracao"
    actions   = ["ssm:GetParametersByPath"]
    resources = [local.arn_ssm]
  }
}

resource "aws_iam_role_policy" "web" {
  name   = "${local.nome}-web"
  role   = aws_iam_role.web.id
  policy = data.aws_iam_policy_document.web.json
}

resource "aws_cloudwatch_log_group" "web" {
  name              = "/aws/lambda/${local.nome}-web"
  retention_in_days = 30
}

resource "aws_lambda_function" "web" {
  function_name    = "${local.nome}-web"
  role             = aws_iam_role.web.arn
  runtime          = "provided.al2023"
  architectures    = ["arm64"]
  handler          = "bootstrap"
  filename         = "${var.artefatos}/web.zip"
  source_code_hash = filebase64sha256("${var.artefatos}/web.zip")
  memory_size      = 256
  timeout          = 30 # inclui a emissão síncrona dos portais com captcha
  environment { variables = local.ambiente_comum }
  depends_on = [aws_cloudwatch_log_group.web, aws_iam_role_policy.web]
}

# Pública, mas recusa (no código) quem não traz o cabeçalho secreto do CloudFront.
resource "aws_lambda_function_url" "web" {
  function_name      = aws_lambda_function.web.function_name
  authorization_type = "NONE"
}

# --- trabalhador

resource "aws_iam_role" "trabalhador" {
  name               = "${local.nome}-lambda-trabalhador"
  assume_role_policy = data.aws_iam_policy_document.lambda_assume.json
}

data "aws_iam_policy_document" "trabalhador" {
  statement {
    sid       = "Logs"
    actions   = ["logs:CreateLogStream", "logs:PutLogEvents"]
    resources = ["${aws_cloudwatch_log_group.trabalhador.arn}:*"]
  }
  statement {
    sid       = "Dados"
    actions   = ["dynamodb:GetItem", "dynamodb:PutItem"]
    resources = [aws_dynamodb_table.principal.arn]
  }
  statement {
    sid       = "Certidoes"
    actions   = ["s3:PutObject", "s3:GetObject", "s3:DeleteObject"]
    resources = ["${aws_s3_bucket.certidoes.arn}/pedidos/*"]
  }
  statement {
    sid       = "Fila"
    actions   = ["sqs:ReceiveMessage", "sqs:DeleteMessage", "sqs:GetQueueAttributes", "sqs:ChangeMessageVisibility"]
    resources = [aws_sqs_queue.pedidos.arn]
  }
  statement {
    sid       = "Email"
    actions   = ["ses:SendEmail", "ses:SendRawEmail"]
    resources = local.ses_identidades_envio # ver email.tf
    condition {
      test     = "StringEquals"
      variable = "ses:FromAddress"
      values   = [var.email_remetente]
    }
  }
  statement {
    sid       = "Configuracao"
    actions   = ["ssm:GetParametersByPath"]
    resources = [local.arn_ssm]
  }
}

resource "aws_iam_role_policy" "trabalhador" {
  name   = "${local.nome}-trabalhador"
  role   = aws_iam_role.trabalhador.id
  policy = data.aws_iam_policy_document.trabalhador.json
}

resource "aws_cloudwatch_log_group" "trabalhador" {
  name              = "/aws/lambda/${local.nome}-trabalhador"
  retention_in_days = 30
}

resource "aws_lambda_function" "trabalhador" {
  function_name    = "${local.nome}-trabalhador"
  role             = aws_iam_role.trabalhador.arn
  runtime          = "provided.al2023"
  architectures    = ["arm64"]
  handler          = "bootstrap"
  filename         = "${var.artefatos}/trabalhador.zip"
  source_code_hash = filebase64sha256("${var.artefatos}/trabalhador.zip")
  memory_size      = 256
  timeout          = local.timeout_trabalhador
  environment { variables = local.ambiente_comum }
  depends_on = [aws_cloudwatch_log_group.trabalhador, aws_iam_role_policy.trabalhador]
}

resource "aws_lambda_event_source_mapping" "pedidos" {
  event_source_arn        = aws_sqs_queue.pedidos.arn
  function_name           = aws_lambda_function.trabalhador.arn
  batch_size              = 1
  function_response_types = ["ReportBatchItemFailures"]
}

# --- configuração lida na partida (ver internal/infra/aws/ssm.go)

resource "random_password" "segredo_origem" {
  length  = 48
  special = false
}

resource "aws_ssm_parameter" "url_base" {
  name  = "${local.prefixo_ssm}/url_base"
  type  = "String"
  value = local.url_publica # ver borda.tf
}

resource "aws_ssm_parameter" "segredo_origem" {
  name  = "${local.prefixo_ssm}/segredo_origem"
  type  = "SecureString"
  value = random_password.segredo_origem.result
}
