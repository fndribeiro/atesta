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
  region = var.regiao
  default_tags { tags = { projeto = "atesta", ambiente = "prod", gerenciado_por = "terraform" } }
}

variable "regiao" {
  type    = string
  default = "sa-east-1"
}

variable "email_remetente" {
  description = "Endereço que envia links e certidões. Sem domínio próprio, use um e-mail seu (o SES manda um link de verificação)."
  type        = string
}

variable "email_alertas" {
  description = "Quem recebe os alarmes (confirmação por e-mail na primeira vez)."
  type        = string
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
