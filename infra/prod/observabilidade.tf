# Alarmes por e-mail (SNS): DLQ com mensagens, erros nos logs e portais
# falhando. Métricas saem dos logs JSON (metric filters): sem agente, sem SDK.

# Alarmes não têm dados pessoais; a chave gerenciada aws/sns não aceita publicação do CloudWatch.
# trivy:ignore:AWS-0095 -- chave KMS própria custa US$ 1/mês (opção paga)
resource "aws_sns_topic" "alertas" {
  name = "${local.nome}-alertas"
}

resource "aws_sns_topic_subscription" "email" {
  topic_arn = aws_sns_topic.alertas.arn
  protocol  = "email"
  endpoint  = var.email_alertas
}

resource "aws_cloudwatch_metric_alarm" "dlq" {
  alarm_name          = "${local.nome}-pedidos-na-dlq"
  alarm_description   = "Pedido não processado após 5 tentativas: o advogado não recebeu o e-mail."
  namespace           = "AWS/SQS"
  metric_name         = "ApproximateNumberOfMessagesVisible"
  dimensions          = { QueueName = aws_sqs_queue.pedidos_dlq.name }
  statistic           = "Maximum"
  period              = 300
  evaluation_periods  = 1
  threshold           = 0
  comparison_operator = "GreaterThanThreshold"
  treat_missing_data  = "notBreaching"
  alarm_actions       = [aws_sns_topic.alertas.arn]
}

resource "aws_cloudwatch_log_metric_filter" "erros" {
  for_each       = { web = aws_cloudwatch_log_group.web.name, trabalhador = aws_cloudwatch_log_group.trabalhador.name }
  name           = "${local.nome}-erros-${each.key}"
  log_group_name = each.value
  pattern        = "{ $.level = \"ERROR\" }"
  metric_transformation {
    name          = "Erros"
    namespace     = "Atesta"
    value         = "1"
    default_value = "0"
  }
}

resource "aws_cloudwatch_metric_alarm" "erros" {
  alarm_name          = "${local.nome}-erros"
  alarm_description   = "Erros na aplicação (logs com level=ERROR)."
  namespace           = "Atesta"
  metric_name         = "Erros"
  statistic           = "Sum"
  period              = 300
  evaluation_periods  = 1
  threshold           = 0
  comparison_operator = "GreaterThanThreshold"
  treat_missing_data  = "notBreaching"
  alarm_actions       = [aws_sns_topic.alertas.arn]
}

# Taxa de falha por portal: sinal de que o portal mudou e o conector quebrou.
resource "aws_cloudwatch_log_metric_filter" "emissoes_falhas" {
  for_each       = { web = aws_cloudwatch_log_group.web.name, trabalhador = aws_cloudwatch_log_group.trabalhador.name }
  name           = "${local.nome}-emissoes-falhas-${each.key}"
  log_group_name = each.value
  pattern        = "{ $.evento = \"emissao\" && $.situacao = \"falhou\" }"
  metric_transformation {
    name          = "EmissoesComFalha"
    namespace     = "Atesta"
    value         = "1"
    default_value = "0"
  }
}

resource "aws_cloudwatch_metric_alarm" "emissoes_falhas" {
  alarm_name          = "${local.nome}-portais-falhando"
  alarm_description   = "5+ emissões falharam em 1 hora: verifique se algum portal mudou."
  namespace           = "Atesta"
  metric_name         = "EmissoesComFalha"
  statistic           = "Sum"
  period              = 3600
  evaluation_periods  = 1
  threshold           = 5
  comparison_operator = "GreaterThanOrEqualToThreshold"
  treat_missing_data  = "notBreaching"
  alarm_actions       = [aws_sns_topic.alertas.arn]
}

# Limite de 60 consultas/hora por advogado (internal/aplicacao/emissao): se
# disparar com frequência, o limite está barrando uso legítimo e deve subir.
resource "aws_cloudwatch_log_metric_filter" "limite_portais" {
  name           = "${local.nome}-limite-portais"
  log_group_name = aws_cloudwatch_log_group.web.name
  pattern        = "{ $.evento = \"limite_portais\" }"
  metric_transformation {
    name          = "LimitePortaisAtingido"
    namespace     = "Atesta"
    value         = "1"
    default_value = "0"
  }
}

resource "aws_cloudwatch_metric_alarm" "limite_portais" {
  alarm_name          = "${local.nome}-limite-portais-atingido"
  alarm_description   = "Algum advogado bateu o limite de consultas aos portais na última hora. Avalie subir LimiteChamadasPortais."
  namespace           = "Atesta"
  metric_name         = "LimitePortaisAtingido"
  statistic           = "Sum"
  period              = 3600
  evaluation_periods  = 1
  threshold           = 0
  comparison_operator = "GreaterThanThreshold"
  treat_missing_data  = "notBreaching"
  alarm_actions       = [aws_sns_topic.alertas.arn]
}
