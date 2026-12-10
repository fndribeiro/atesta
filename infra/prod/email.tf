# SES: identidade do remetente. Sem domínio próprio, verifica um endereço de
# e-mail (chega um link de confirmação). Com domínio: trocar por identidade
# de domínio com DKIM, SPF e DMARC, e pedir a saída do sandbox (no sandbox o
# SES só entrega para endereços verificados).

resource "aws_sesv2_email_identity" "remetente" {
  email_identity = var.email_remetente
}
