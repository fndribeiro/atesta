# SES: identidade de DOMÍNIO do remetente (ex.: atesta.gatolegal.com.br), com
# DKIM de 2048 bits e MAIL FROM próprio para alinhar SPF e DKIM ao domínio
# (DMARC passa). O domínio vem do e-mail remetente (parte depois do @).
#
# O DNS do domínio fica fora da AWS (registro.br): depois do apply, cadastre
# os registros da saída "dns_email" e aguarde o SES verificar. Até lá, e
# enquanto a conta estiver no sandbox, o SES não entrega para os advogados.

locals {
  dominio_email    = split("@", var.email_remetente)[1]
  dominio_mailfrom = "envio.${local.dominio_email}"
  # Recurso das permissões de envio das Lambdas: só a identidade do domínio.
  # Requisito para enviar: conta SES fora do sandbox (README, passo 5). No
  # sandbox o SES também autoriza contra a identidade do destinatário
  # verificado, e todo envio falha com AccessDenied (o erro não cita o
  # sandbox); para voltar a enviar no sandbox, reverter para "...:identity/*".
  # Se um dia o envio usar configuration set, o ARN dele também entra aqui.
  ses_identidades_envio = [aws_sesv2_email_identity.dominio.arn]
  email_dmarc           = coalesce(var.email_dmarc, var.email_alertas)
  dominio_dmarc         = split("@", local.email_dmarc)[1]
}

resource "aws_sesv2_email_identity" "dominio" {
  email_identity = local.dominio_email
  dkim_signing_attributes {
    next_signing_key_length = "RSA_2048_BIT"
  }
}

# Bounces e reclamações voltam para envio.<domínio> (MX do SES) e o SPF é
# avaliado nesse subdomínio. Se o MX sumir, o SES volta a usar amazonses.com
# em vez de parar de enviar.
resource "aws_sesv2_email_identity_mail_from_attributes" "dominio" {
  email_identity         = aws_sesv2_email_identity.dominio.email_identity
  mail_from_domain       = local.dominio_mailfrom
  behavior_on_mx_failure = "USE_DEFAULT_VALUE"
}

locals {
  dns_email = concat(
    [for token in aws_sesv2_email_identity.dominio.dkim_signing_attributes[0].tokens : {
      tipo  = "CNAME"
      nome  = "${token}._domainkey.${local.dominio_email}"
      valor = "${token}.dkim.amazonses.com"
    }],
    [
      { tipo = "MX", nome = local.dominio_mailfrom, valor = "10 feedback-smtp.${var.regiao}.amazonses.com" },
      { tipo = "TXT", nome = local.dominio_mailfrom, valor = "v=spf1 include:amazonses.com ~all" },
      # DMARC começa em p=none com relatórios (rua): com os relatórios limpos por
      # algumas semanas, subir para p=quarantine. Ver a variável email_dmarc.
      { tipo = "TXT", nome = "_dmarc.${local.dominio_email}", valor = "v=DMARC1; p=none; adkim=s; aspf=r; rua=mailto:${local.email_dmarc}" },
    ],
  )
}

# Aviso (não bloqueia o plan): relatórios DMARC para outro domínio só chegam
# se esse domínio publicar a autorização _report._dmarc (RFC 7489, 7.1).
check "dmarc_mesmo_dominio" {
  assert {
    condition = anytrue([
      local.dominio_dmarc == local.dominio_email,
      endswith(local.dominio_email, ".${local.dominio_dmarc}"),
      endswith(local.dominio_dmarc, ".${local.dominio_email}"),
    ])
    error_message = "email_dmarc (${local.email_dmarc}) está fora do domínio do remetente: publique ${local.dominio_email}._report._dmarc.<domínio dele> TXT \"v=DMARC1\" ou os relatórios serão descartados."
  }
}
