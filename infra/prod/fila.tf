# SQS: pedidos para o trabalhador; após 5 falhas, DLQ (que dispara alarme).

resource "aws_sqs_queue" "pedidos_dlq" {
  name                      = "${local.nome}-pedidos-dlq"
  message_retention_seconds = 1209600 # 14 dias para investigar
  sqs_managed_sse_enabled   = true
}

resource "aws_sqs_queue" "pedidos" {
  name                       = "${local.nome}-pedidos"
  visibility_timeout_seconds = 6 * local.timeout_trabalhador # recomendação da AWS
  message_retention_seconds  = 86400
  sqs_managed_sse_enabled    = true
  redrive_policy = jsonencode({
    deadLetterTargetArn = aws_sqs_queue.pedidos_dlq.arn
    maxReceiveCount     = 5
  })
}
