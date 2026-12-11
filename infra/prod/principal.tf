# Ambiente de produção do Atesta (sa-east-1: dados no Brasil e IP brasileiro
# para os portais). Estrutura por responsabilidade: dados, fila, computação,
# borda, e-mail e observabilidade, cada um em seu arquivo.

terraform {
  required_version = ">= 1.10"
  required_providers {
    aws    = { source = "hashicorp/aws", version = "~> 6.0" }
    random = { source = "hashicorp/random", version = "~> 3.6" }
  }
  # Preencha com a saída do bootstrap: terraform init -backend-config="bucket=atesta-tfstate-<conta>"
  backend "s3" {
    key          = "prod/terraform.tfstate"
    region       = "sa-east-1"
    encrypt      = true
    use_lockfile = true
  }
}

provider "aws" {
  region              = var.regiao
  allowed_account_ids = [var.conta_aws]
  default_tags { tags = { projeto = "atesta", ambiente = "prod", gerenciado_por = "terraform" } }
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

variable "email_remetente" {
  description = "Endereço que envia links e certidões (ex.: nao-responda@atesta.gatolegal.com.br). O domínio depois do @ vira a identidade do SES, com DKIM."
  type        = string
  validation {
    condition     = can(regex("^[a-z0-9._+-]+@[a-z0-9-]+(\\.[a-z0-9-]+)+$", var.email_remetente))
    error_message = "email_remetente deve ser um endereço simples em minúsculas (sem nome de exibição), ex.: nao-responda@atesta.gatolegal.com.br."
  }
}

variable "email_alertas" {
  description = "Quem recebe os alarmes (confirmação por e-mail na primeira vez)."
  type        = string
  validation {
    condition     = can(regex("^[a-z0-9._+-]+@[a-z0-9-]+(\\.[a-z0-9-]+)+$", var.email_alertas))
    error_message = "email_alertas deve ser um endereço simples em minúsculas."
  }
}

variable "email_dmarc" {
  description = <<-EOT
    Caixa que recebe os relatórios DMARC (rua), publicada no DNS. Vazio ou nulo: email_alertas.
    Use um alias dedicado (ex.: dmarc@gatolegal.com.br) para não misturar com os alarmes.
    Se o domínio dela não for o mesmo domínio organizacional do remetente, esse domínio precisa
    publicar <dominio-remetente>._report._dmarc.<dominio-dela> TXT "v=DMARC1" (RFC 7489, 7.1).
  EOT
  type        = string
  default     = null
  validation {
    condition     = var.email_dmarc == null || var.email_dmarc == "" || can(regex("^[a-z0-9._+-]+@[a-z0-9-]+(\\.[a-z0-9-]+)+$", var.email_dmarc))
    error_message = "email_dmarc deve ser um endereço simples em minúsculas."
  }
}

variable "artefatos" {
  description = "Diretório com web.zip e trabalhador.zip gerados por make build."
  type        = string
  default     = "../../dist"
}

variable "nivel_log" {
  type    = string
  default = "INFO"
}

locals {
  nome        = "atesta"
  prefixo_ssm = "/atesta/prod"
}

data "aws_caller_identity" "atual" {}
