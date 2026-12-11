# Atesta

> Certidões para advogados, sem fila. · [English version](README.en.md)

Para checar antecedentes e débitos de uma pessoa ou empresa, o advogado hoje entra em mais de dez
portais, digita os mesmos dados em cada um e baixa uma certidão por vez. No **Atesta**, ele informa o
CPF ou CNPJ uma vez, clica em **Emitir certidões** e recebe **um único e-mail com todas as certidões
anexadas**.

- **Sem senha:** login por link mágico enviado ao e-mail.
- **Acesso por convite:** o cadastro é fechado; o administrador cria as contas.
- **Mobile first:** funciona no celular e no computador; pode ser instalado como app (PWA).
- **Assíncrono:** o advogado pode fechar a tela; o e-mail chega quando os portais responderem.
- **Privacidade (LGPD):** as certidões são apagadas dos servidores logo após o envio; o documento do
  consultado expira do banco em 30 dias; nada vai para logs.

## Conectores

Cada portal é um conector que o advogado liga ou desliga em **Conectores**. A conta nasce sem
conectores ativos: no primeiro acesso, o **guia** (também no menu) explica como ativar e usar o
primeiro conector e leva direto à primeira emissão.

| Portal | Certidão | Situação | Interação do advogado |
|---|---|---|---|
| TST | Certidão Negativa de Débitos Trabalhistas (CNDT) | ✅ disponível | Digitar o captcha do portal (1 campo) |
| TRT 2ª Região | Ações trabalhistas | 🔜 próximo | — |
| CJF | Certidão unificada da Justiça Federal | 🔜 | — |
| TJSP (eSAJ) | Certidões de 1ª instância | 🔜 | — |
| Prefeitura de SP | Tributos mobiliários/imobiliários | 🔜 | — |
| Receita/PGFN | CND federal (via SERPRO) | 🔜 | — |
| CNIB, ONR, CNB | Indisponibilidade, registro de imóveis, notas | 🔜 | provavelmente login do advogado |

Os conectores são desenvolvidos **um por vez**, sempre pelo caminho que exige menos interação.

## Como funciona

```mermaid
flowchart LR
  A[Advogado<br/>celular/computador] -->|HTTPS| CF[CloudFront]
  CF --> W[Lambda web<br/>Go]
  W -->|captcha na hora| TST[Portal TST]
  W --> DB[(DynamoDB)]
  W --> S3[(S3<br/>certidões temporárias)]
  W --> Q[[SQS]]
  Q --> T[Lambda trabalhador<br/>Go]
  T -->|demais portais em paralelo| P[Portais]
  T --> SES[SES] -->|1 e-mail com anexos| A
```

1. O advogado digita o CPF/CNPJ (com CNPJ alfanumérico) e, quando o portal exige, o captcha.
2. Portais com captcha são consultados na hora (o captcha do TST vale 60 s); um captcha errado mostra
   outro imediatamente.
3. O pedido vai para a fila; o trabalhador consulta os demais portais em paralelo, com novas tentativas
   quando o portal está instável.
4. Um único e-mail sai com todas as certidões e um resumo do que falhou e por quê.

## Arquitetura

- **Go** (biblioteca padrão para HTTP, templates, criptografia, e-mail MIME e logs), DDD + Clean
  Architecture. Dependências externas: AWS SDK v2 e aws-lambda-go.
- **AWS sa-east-1** (dados no Brasil): Lambda arm64, Function URL atrás do CloudFront, DynamoDB
  on-demand com TTL, S3 com lifecycle, SQS + DLQ, SES, SSM Parameter Store, CloudWatch.
- **Terraform** para toda a infraestrutura; **GitHub Actions** com OIDC (sem chaves da AWS no GitHub).
- Princípios: 12-factor, SOLID, DRY, KISS, YAGNI; TDD focado em riscos de negócio.

```
cmd/web, cmd/trabalhador     executáveis (local e Lambda)
internal/dominio             CPF/CNPJ, consultado, pedido, certidão, advogado
internal/aplicacao           casos de uso e portas
internal/conectores/tst      conector da CNDT
internal/infra               AWS, memória, e-mail MIME, adaptador Lambda
internal/web                 páginas, CSS e JS sem framework
infra/bootstrap, infra/prod  Terraform
```

## Rodando localmente

Requisitos: Go 1.27+. Para `make verificar`, também Docker e Terraform.

```bash
make dev        # http://localhost:8080 com dados em memória; conta: dev@atesta.local
make dev EMAIL_DEV=voce@exemplo.com.br
```

Os e-mails (link de acesso e certidões) são gravados em `tmp/emails/*.eml` e também aparecem no log.
A emissão consulta o portal real do TST.

```bash
make testar             # testes unitários
make testar-integracao  # adaptadores AWS contra o DynamoDB Local
make verificar          # tudo que roda antes de cada push
```

## Configuração

| Variável | Padrão | Uso |
|---|---|---|
| `ATESTA_URL_BASE` | `http://localhost:8080` | URL pública (links e proteção CSRF) |
| `ATESTA_PORTA` | `8080` | Porta local |
| `ATESTA_ENDERECO` | `127.0.0.1` | Interface local; use `0.0.0.0` só para testar no celular pela rede |
| `ATESTA_ADAPTADORES` | `memoria` | `memoria` (dev) ou `aws` |
| `ATESTA_EMAIL_REMETENTE` | `Atesta <nao-responda@atesta.local>` | Remetente dos e-mails |
| `ATESTA_DIRETORIO_EMAILS` | `tmp/emails` | Onde gravar os `.eml` em dev |
| `ATESTA_TABELA`, `ATESTA_BUCKET`, `ATESTA_FILA_URL` | — | Recursos AWS (produção) |
| `ATESTA_SEGREDO_ORIGEM` | — | Cabeçalho secreto do CloudFront (produção) |
| `ATESTA_SSM_PREFIXO` | — | Lê os parâmetros acima do SSM (produção) |
| `ATESTA_TST_URL` | portal oficial | Base do portal da CNDT |
| `ATESTA_NIVEL_LOG` | `INFO` | `DEBUG`, `INFO`, `WARN`, `ERROR` |
| `ATESTA_ADVOGADOS_DEV` | — | Só em dev: e-mails (separados por vírgula) cadastrados ao subir |

## Deploy

1. **Uma vez**, com o profile da conta do Atesta: `AWS_PROFILE=atesta terraform -chdir=infra/bootstrap init && AWS_PROFILE=atesta terraform -chdir=infra/bootstrap apply -var conta_aws=<id da conta>`
   (cria o bucket do state e a role OIDC do GitHub). A variável `conta_aws` é uma trava: o Terraform
   recusa rodar se as credenciais forem de outra conta. A role do GitHub só aceita o `sub` OIDC imutável
   do repositório (com os IDs do dono e do repo, variável `sub_oidc_repositorio`): se o repositório for
   transferido ou recriado, confira o valor com
   `gh api repos/<dono>/<repo>/actions/oidc/customization/sub --jq .sub_claim_prefix`.
2. No GitHub, crie o environment `prod` com aprovação obrigatória e as variáveis `AWS_CONTA`, `AWS_ROLE_DEPLOY`,
   `TF_STATE_BUCKET`, `EMAIL_REMETENTE`, `EMAIL_ALERTAS` e, opcional, `EMAIL_DMARC`.
3. A cada push na `main` com CI verde que mude algo que vai para produção (`cmd/`, `internal/` sem
   testes, `go.mod`/`go.sum`, `Makefile`, `infra/prod/` ou `deploy.yml`), o CI chama o workflow `deploy`:
   depois da aprovação, `terraform plan` e `apply`. Docs, testes, CI e bootstrap não pedem aprovação;
   para forçar um deploy, rode o `deploy` à mão (Actions → deploy → Run workflow).
4. Cadastre no DNS do domínio do remetente os registros da saída `dns_email`
   (`terraform -chdir=infra/prod output dns_email`): 3 CNAMEs de DKIM, MX e SPF do MAIL FROM
   (`envio.<domínio>`) e DMARC (começa em `p=none`; os relatórios vão para a variável opcional `EMAIL_DMARC`, padrão `EMAIL_ALERTAS`, que deve
   estar no domínio do remetente ou num domínio que publique a autorização `_report._dmarc`; o plan avisa se não estiver). Confira os primeiros relatórios e, limpos, suba para `p=quarantine`. O SES verifica o domínio sozinho. Confirme também a assinatura de alertas (SNS).
5. Peça a saída do sandbox do SES no console e aguarde a aprovação antes de usar o sistema; confira com
   `AWS_PROFILE=atesta aws sesv2 get-account --region sa-east-1 --query ProductionAccessEnabled` (tem de
   ser `true`; a região é a da variável `regiao`, padrão `sa-east-1`). Até lá nenhum e-mail sai:
   a permissão de envio das Lambdas cobre só a identidade do domínio, e no sandbox o SES responde
   `AccessDenied` (ver `infra/prod/email.tf`).
6. Cadastre cada advogado (cadastro fechado), com suas credenciais AWS:
   `make cadastrar EMAIL=ana@escritorio.com.br`. A conta nasce sem conectores ativos; no primeiro acesso,
   um guia explica cada passo e ativa o primeiro conector.
7. Domínio próprio (opcional), em duas etapas porque o DNS fica fora da AWS:
   1. Reaplique o `infra/bootstrap` (passo 1) se ele for anterior às permissões do ACM; o deploy não o
      aplica. Crie a variável `DOMINIO_APP` no environment (ex.: `atesta.gatolegal.com.br`) e rode o
      deploy; ele pede o certificado (ACM, us-east-1). Publique no DNS os dois registros da saída
      `dns_app` (`terraform -chdir=infra/prod output dns_app`): `validacao` e `dominio` (CNAME para o
      CloudFront, que responde 403 até a etapa 2). Espere o certificado ficar `ISSUED`.
   2. Crie `DOMINIO_APP_ATIVO=true` e rode o deploy: o CloudFront passa a atender o domínio e os links do
      e-mail passam a usá-lo. Confira: peça um link de acesso e veja se ele aponta para o domínio novo.
      O endereço `*.cloudfront.net` continua respondendo (com o certificado padrão do CloudFront).

`EMAIL_REMETENTE` é um endereço simples, ex.: `nao-responda@atesta.gatolegal.com.br`; o domínio depois do
`@` vira a identidade do SES (DKIM 2048 bits, SPF e DMARC alinhados). Conta nova fica no sandbox do SES
(só entrega para endereços verificados); por isso o passo 5.

## Custos estimados

Até cerca de 1.000 pedidos/mês, **menos de US$ 2/mês** (os serviços cabem no free tier permanente;
pagam-se SES por uso e o domínio). Opcionais pagos: AWS WAF (~US$ 6/mês) e agregadores de certidões
para portais com captcha difícil.

## Segurança

Link mágico de uso único (só o hash é guardado), sessão em cookie `__Host-` HttpOnly/Secure/SameSite,
proteção CSRF por `Sec-Fetch-Site`/`Origin`, CSP restritiva, cadastro fechado, limitação de envio de
links e de consultas aos portais (60/hora por advogado, com alarme quando atingido), acesso
direto à Lambda bloqueado, IAM de menor privilégio por função, criptografia em repouso e só TLS.
Vulnerabilidades: abra uma issue privada (Security → Report a vulnerability).

## Licença

Ainda não definida. Todos os direitos reservados até a definição do modelo comercial.
