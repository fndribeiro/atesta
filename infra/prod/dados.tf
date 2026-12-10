# DynamoDB (tabela única, TTL nativo) e S3 (certidões até o envio).

resource "aws_dynamodb_table" "principal" {
  name                        = local.nome
  billing_mode                = "PAY_PER_REQUEST"
  hash_key                    = "pk"
  range_key                   = "sk"
  deletion_protection_enabled = true

  attribute {
    name = "pk"
    type = "S"
  }
  attribute {
    name = "sk"
    type = "S"
  }
  attribute {
    name = "gsi1pk"
    type = "S"
  }
  attribute {
    name = "gsi1sk"
    type = "S"
  }

  global_secondary_index {
    name            = "gsi1"
    projection_type = "ALL"
    key_schema {
      attribute_name = "gsi1pk"
      key_type       = "HASH"
    }
    key_schema {
      attribute_name = "gsi1sk"
      key_type       = "RANGE"
    }
  }

  ttl {
    attribute_name = "expira"
    enabled        = true
  }

  point_in_time_recovery { enabled = true }
  server_side_encryption { enabled = true } # chave gerenciada pela AWS (sem custo de KMS próprio)
}

resource "aws_s3_bucket" "certidoes" {
  bucket = "${local.nome}-certidoes-${data.aws_caller_identity.atual.account_id}"
}

resource "aws_s3_bucket_ownership_controls" "certidoes" {
  bucket = aws_s3_bucket.certidoes.id
  rule { object_ownership = "BucketOwnerEnforced" }
}

resource "aws_s3_bucket_public_access_block" "certidoes" {
  bucket                  = aws_s3_bucket.certidoes.id
  block_public_acls       = true
  block_public_policy     = true
  ignore_public_acls      = true
  restrict_public_buckets = true
}

# trivy:ignore:AWS-0132 -- SSE-S3 (AES-256) e objetos apagados em até 3 dias; chave KMS própria custa US$ 1/mês (opção paga).
resource "aws_s3_bucket_server_side_encryption_configuration" "certidoes" {
  bucket = aws_s3_bucket.certidoes.id
  rule {
    apply_server_side_encryption_by_default { sse_algorithm = "AES256" }
  }
}

# LGPD: o código apaga as certidões depois do envio; isto é a rede de segurança.
resource "aws_s3_bucket_lifecycle_configuration" "certidoes" {
  bucket = aws_s3_bucket.certidoes.id
  rule {
    id     = "apagar-certidoes"
    status = "Enabled"
    filter {}
    expiration { days = 3 }
    abort_incomplete_multipart_upload { days_after_initiation = 1 }
  }
}

resource "aws_s3_bucket_policy" "certidoes" {
  bucket = aws_s3_bucket.certidoes.id
  policy = jsonencode({
    Version = "2012-10-17"
    Statement = [{
      Sid       = "SomenteTLS"
      Effect    = "Deny"
      Principal = "*"
      Action    = "s3:*"
      Resource  = [aws_s3_bucket.certidoes.arn, "${aws_s3_bucket.certidoes.arn}/*"]
      Condition = { Bool = { "aws:SecureTransport" = "false" } }
    }]
  })
}
