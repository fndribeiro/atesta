output "url" {
  description = "Endereço público do Atesta."
  value       = "https://${aws_cloudfront_distribution.web.domain_name}"
}

output "tabela" { value = aws_dynamodb_table.principal.name }
output "bucket_certidoes" { value = aws_s3_bucket.certidoes.bucket }
output "fila" { value = aws_sqs_queue.pedidos.url }

output "dns_email" {
  description = "Registros a cadastrar no DNS do domínio do remetente (registro.br) para o SES verificar o domínio."
  value       = local.dns_email
}
