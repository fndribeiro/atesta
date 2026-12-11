output "url" {
  description = "Endereço público do Atesta."
  value       = local.url_publica
}

output "dns_app" {
  description = "Registros do domínio próprio a cadastrar no DNS (registro.br) na etapa 1, antes de ligar dominio_app_ativo: validação do certificado e o domínio apontando para o CloudFront."
  value = concat(
    [for v in local.validacao_app : { finalidade = "validacao", tipo = v.resource_record_type, nome = v.resource_record_name, valor = v.resource_record_value }],
    local.com_dominio_app ? [{ finalidade = "dominio", tipo = "CNAME", nome = "${local.dominio_app}.", valor = "${aws_cloudfront_distribution.web.domain_name}." }] : [],
  )
}

output "tabela" { value = aws_dynamodb_table.principal.name }
output "bucket_certidoes" { value = aws_s3_bucket.certidoes.bucket }
output "fila" { value = aws_sqs_queue.pedidos.url }

output "dns_email" {
  description = "Registros a cadastrar no DNS do domínio do remetente (registro.br) para o SES verificar o domínio."
  value       = local.dns_email
}
