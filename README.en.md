# Atesta

> Certificates for lawyers, without the queue. · [Versão em português](README.md)

To check a person's or company's background and debts, a Brazilian lawyer today visits more than ten
government portals, types the same data into each one, and downloads one certificate at a time. With
**Atesta**, the lawyer enters the CPF or CNPJ once, taps **Issue certificates**, and receives **a
single email with every certificate attached**.

- **Passwordless:** sign-in by magic link sent to the email.
- **Invite only:** sign-up is closed; the administrator creates accounts.
- **Mobile first:** works on phones and desktops; installable as an app (PWA).
- **Asynchronous:** the lawyer can close the page; the email arrives when the portals respond.
- **Privacy (LGPD):** certificates are deleted from our servers right after delivery; the queried
  document expires from the database in 30 days; nothing goes to logs.

The code uses Portuguese names to match the Brazilian legal domain (CPF, CNPJ, certidão, pedido).

## Connectors

Each portal is a connector the lawyer turns on or off under **Conectores**. Accounts start with no
connector enabled: on first access, the **guide** (also in the menu) explains how to enable and use
the first connector and goes straight to the first issuance.

| Portal | Certificate | Status | Lawyer interaction |
|---|---|---|---|
| TST | Labor debt clearance certificate (CNDT) | ✅ available | Type the portal's captcha (1 field) |
| TRT 2nd Region | Labor lawsuits | 🔜 next | — |
| CJF | Unified Federal Justice certificate | 🔜 | — |
| TJSP (eSAJ) | State court, first instance | 🔜 | — |
| São Paulo City Hall | Municipal tax clearance | 🔜 | — |
| Federal Revenue/PGFN | Federal tax clearance (via SERPRO) | 🔜 | — |
| CNIB, ONR, CNB | Asset freezes, property and notary records | 🔜 | likely lawyer login |

Connectors are built **one at a time**, always choosing the path with the least user interaction.

## How it works

```mermaid
flowchart LR
  A[Lawyer<br/>phone/desktop] -->|HTTPS| CF[CloudFront]
  CF --> W[web Lambda<br/>Go]
  W -->|captcha right away| TST[TST portal]
  W --> DB[(DynamoDB)]
  W --> S3[(S3<br/>temporary certificates)]
  W --> Q[[SQS]]
  Q --> T[worker Lambda<br/>Go]
  T -->|other portals in parallel| P[Portals]
  T --> SES[SES] -->|1 email with attachments| A
```

1. The lawyer types the CPF/CNPJ (alphanumeric CNPJ supported) and, when a portal requires it, the captcha.
2. Captcha portals are queried immediately (the TST captcha expires in 60 s); a wrong captcha shows a
   new one at once.
3. The request goes to a queue; the worker queries the other portals in parallel, retrying when a
   portal is unstable.
4. A single email goes out with every certificate and a summary of what failed and why.

## Architecture

- **Go** (standard library for HTTP, templates, crypto, MIME email and logging), DDD + Clean
  Architecture. External dependencies: AWS SDK v2 and aws-lambda-go.
- **AWS sa-east-1** (data stays in Brazil): arm64 Lambda, Function URL behind CloudFront, on-demand
  DynamoDB with TTL, S3 with lifecycle rules, SQS + DLQ, SES, SSM Parameter Store, CloudWatch.
- **Terraform** for all infrastructure; **GitHub Actions** with OIDC (no AWS keys stored in GitHub).
- Principles: 12-factor, SOLID, DRY, KISS, YAGNI; TDD focused on business risks.

## Running locally

Requirements: Go 1.27+. For `make verificar`, also Docker and Terraform.

```bash
make dev        # http://localhost:8080 with in-memory data; account: dev@atesta.local
```

Emails (sign-in link and certificates) are written to `tmp/emails/*.eml` and also logged. Issuing a
certificate calls the real TST portal.

```bash
make testar             # unit tests
make testar-integracao  # AWS adapters against DynamoDB Local
make verificar          # everything that runs before each push
```

Configuration is environment-only (`ATESTA_*` variables); see the table in the
[Portuguese README](README.md#configuração).

## Deployment

1. **Once**, with the Atesta account profile: `AWS_PROFILE=atesta terraform -chdir=infra/bootstrap init && AWS_PROFILE=atesta terraform -chdir=infra/bootstrap apply -var conta_aws=<account id>`
   (creates the state bucket and the GitHub OIDC role). The `conta_aws` variable is a guard: Terraform
   refuses to run if the credentials belong to another account. The GitHub role only accepts the
   repository's immutable OIDC `sub` (with the owner and repo IDs, variable `sub_oidc_repositorio`): if the
   repository is transferred or recreated, check the value with
   `gh api repos/<owner>/<repo>/actions/oidc/customization/sub --jq .sub_claim_prefix`.
2. In GitHub, create the `prod` environment with required reviewers and the variables
   `AWS_CONTA`, `AWS_ROLE_DEPLOY`, `TF_STATE_BUCKET`, `EMAIL_REMETENTE`, `EMAIL_ALERTAS` and, optionally, `EMAIL_DMARC`.
3. Every push to `main` with green CI that changes something shipped to production (`cmd/`,
   non-test `internal/`, `go.mod`/`go.sum`, `Makefile`, `infra/prod/` or `deploy.yml`) makes CI call
   the `deploy` workflow: after approval, `terraform plan` and `apply`. Docs, tests, CI and bootstrap
   don't ask for approval; to force a deploy, run `deploy` by hand (Actions → deploy → Run workflow).
4. Add the records from the `dns_email` output (`terraform -chdir=infra/prod output dns_email`) to the
   sender domain's DNS: 3 DKIM CNAMEs, the MAIL FROM (`envio.<domain>`) MX and SPF, and DMARC (starts at `p=none`; reports go to the optional `EMAIL_DMARC` variable, default `EMAIL_ALERTAS`, which must be
   in the sender's domain or in a domain that publishes the `_report._dmarc` authorization; the plan warns otherwise). Check the first reports and, once clean, raise it to `p=quarantine`. SES verifies
   the domain on its own. Also confirm the SNS alert subscription.
5. Request SES production access in the console and wait for approval before using the system; check with
   `AWS_PROFILE=atesta aws sesv2 get-account --region sa-east-1 --query ProductionAccessEnabled` (must be
   `true`; the region is the `regiao` variable, default `sa-east-1`). Until then no email goes out:
   the Lambdas' send permission covers only the domain identity, and in the sandbox SES answers
   `AccessDenied` (see `infra/prod/email.tf`).
6. Register each lawyer (closed sign-up) with your AWS credentials:
   `make cadastrar EMAIL=ana@firm.com.br`. New accounts start with no connector enabled; on first
   access, a guide walks the lawyer through enabling the first one.
7. Custom domain (optional), in two stages because DNS lives outside AWS:
   1. Re-apply `infra/bootstrap` (step 1) if it predates the ACM permissions; the deploy does not apply
      it. Create the `DOMINIO_APP` environment variable (e.g. `atesta.gatolegal.com.br`) and run the
      deploy; it requests the certificate (ACM, us-east-1). Publish both records from the `dns_app`
      output (`terraform -chdir=infra/prod output dns_app`): `validacao` and `dominio` (CNAME to
      CloudFront, which answers 403 until stage 2). Wait until the certificate is `ISSUED`.
   2. Create `DOMINIO_APP_ATIVO=true` and run the deploy: CloudFront starts serving the domain and email
      links start using it. Check: request a sign-in link and see that it points to the new domain. The
      `*.cloudfront.net` address keeps working (with CloudFront's default certificate).

`EMAIL_REMETENTE` is a plain address, e.g. `nao-responda@atesta.gatolegal.com.br`; the domain after the `@`
becomes the SES identity (2048-bit DKIM, aligned SPF and DMARC). New accounts start in the SES sandbox
(delivers only to verified addresses); hence step 5.

## Estimated cost

Up to about 1,000 requests/month, **under US$ 2/month** (services fit the always-free tier; SES usage
and the domain are paid). Paid options: AWS WAF (~US$ 6/month) and certificate aggregators for
portals with hard captchas.

## Security

Single-use magic links (only the hash is stored), `__Host-` HttpOnly/Secure/SameSite session cookie,
CSRF protection via `Sec-Fetch-Site`/`Origin`, strict CSP, closed sign-up, rate limits on link requests
and portal queries (60/hour per lawyer, with an alarm when hit), direct Lambda
access blocked, least-privilege IAM per function, encryption at rest and TLS only.
To report a vulnerability, open a private advisory (Security → Report a vulnerability).

## License

Not yet defined. All rights reserved until the commercial model is decided.
