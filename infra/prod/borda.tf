# CloudFront na frente da Function URL: HTTPS, compressão, cache dos
# estáticos, domínio próprio e, no futuro, WAF. Injeta o cabeçalho secreto
# que a aplicação exige (acesso direto à Function URL é recusado).
#
# Domínio próprio em duas etapas, porque o DNS fica fora da AWS (registro.br):
#  1. dominio_app preenchido: pede o certificado. Publique os dois registros
#     da saída dns_app (validação e domínio → CloudFront; até a etapa 2 o
#     domínio só responde 403) e espere o ACM emitir.
#  2. dominio_app_ativo = true: alias no CloudFront, certificado no lugar do
#     padrão e URL pública (links do e-mail, origem do CSRF) no domínio
#     próprio. Com o DNS já publicado, os links funcionam desde o apply.
# O domínio *.cloudfront.net continua respondendo, com o certificado padrão
# do CloudFront, que aceita TLS 1.0 e não dá para endurecer: exceção à regra
# de TLS >= 1.2 só nesse endereço; o domínio próprio exige TLS 1.2.

locals {
  dominio_app     = var.dominio_app == null ? "" : var.dominio_app
  com_dominio_app = local.dominio_app != ""
  url_publica     = var.dominio_app_ativo ? "https://${local.dominio_app}" : "https://${aws_cloudfront_distribution.web.domain_name}"
  validacao_app   = local.com_dominio_app ? tolist(aws_acm_certificate.app[0].domain_validation_options) : []
}

resource "aws_acm_certificate" "app" {
  count             = local.com_dominio_app ? 1 : 0
  provider          = aws.us_east_1
  domain_name       = local.dominio_app
  validation_method = "DNS"
  key_algorithm     = "RSA_2048"
  lifecycle { create_before_destroy = true }
}

# Só espera a emissão (não cria DNS): o CNAME é publicado à mão no registro.br.
resource "aws_acm_certificate_validation" "app" {
  count                   = var.dominio_app_ativo ? 1 : 0
  provider                = aws.us_east_1
  certificate_arn         = aws_acm_certificate.app[0].arn
  validation_record_fqdns = [for v in local.validacao_app : v.resource_record_name]
  timeouts { create = "10m" }
}

data "aws_cloudfront_cache_policy" "sem_cache" {
  name = "Managed-CachingDisabled"
}

data "aws_cloudfront_cache_policy" "otimizado" {
  name = "Managed-CachingOptimized"
}

# Repassa só o necessário: o Host não (a Function URL exige o dela), o IP do
# cliente (limitador) e os cabeçalhos usados pela proteção CSRF.
resource "aws_cloudfront_origin_request_policy" "web" {
  name = "${local.nome}-web"
  cookies_config { cookie_behavior = "all" }
  query_strings_config { query_string_behavior = "all" }
  headers_config {
    header_behavior = "whitelist"
    headers {
      items = ["Origin", "Sec-Fetch-Site", "Content-Type", "Accept", "Accept-Language", "User-Agent", "CloudFront-Viewer-Address"]
    }
  }
}

# trivy:ignore:AWS-0011 -- WAF é opção paga (~US$ 6/mês); no MVP há limitação de taxa na aplicação.
resource "aws_cloudfront_distribution" "web" {
  enabled         = true
  comment         = "Atesta"
  aliases         = var.dominio_app_ativo ? [local.dominio_app] : []
  is_ipv6_enabled = true
  http_version    = "http2and3"
  price_class     = "PriceClass_All" # inclui os pontos de presença na América do Sul

  origin {
    origin_id   = "web"
    domain_name = trimsuffix(trimprefix(aws_lambda_function_url.web.function_url, "https://"), "/")
    custom_origin_config {
      http_port              = 80
      https_port             = 443
      origin_protocol_policy = "https-only"
      origin_ssl_protocols   = ["TLSv1.2"]
    }
    custom_header {
      name  = "X-Atesta-Origem"
      value = random_password.segredo_origem.result
    }
  }

  default_cache_behavior {
    target_origin_id         = "web"
    viewer_protocol_policy   = "redirect-to-https"
    allowed_methods          = ["GET", "HEAD", "OPTIONS", "PUT", "POST", "PATCH", "DELETE"]
    cached_methods           = ["GET", "HEAD"]
    compress                 = true
    cache_policy_id          = data.aws_cloudfront_cache_policy.sem_cache.id
    origin_request_policy_id = aws_cloudfront_origin_request_policy.web.id
  }

  ordered_cache_behavior {
    path_pattern           = "/estaticos/*"
    target_origin_id       = "web"
    viewer_protocol_policy = "redirect-to-https"
    allowed_methods        = ["GET", "HEAD"]
    cached_methods         = ["GET", "HEAD"]
    compress               = true
    cache_policy_id        = data.aws_cloudfront_cache_policy.otimizado.id
  }

  restrictions {
    geo_restriction { restriction_type = "none" }
  }

  viewer_certificate {
    cloudfront_default_certificate = !var.dominio_app_ativo
    acm_certificate_arn            = var.dominio_app_ativo ? aws_acm_certificate_validation.app[0].certificate_arn : null
    ssl_support_method             = var.dominio_app_ativo ? "sni-only" : null
    minimum_protocol_version       = var.dominio_app_ativo ? "TLSv1.2_2021" : "TLSv1"
  }
}
