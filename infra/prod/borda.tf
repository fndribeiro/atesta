# CloudFront na frente da Function URL: HTTPS, compressão, cache dos
# estáticos e, no futuro, domínio próprio e WAF. Injeta o cabeçalho secreto
# que a aplicação exige (acesso direto à Function URL é recusado).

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

  # Domínio próprio: trocar por certificado ACM (us-east-1) + aliases.
  viewer_certificate {
    cloudfront_default_certificate = true
  }
}
