# Atesta: regras do projeto

Micro SaaS que emite certidões em vários portais (conectores) e entrega todas por e-mail ao advogado.
Leia o README.md para o contexto de produto.

## Regras inegociáveis

1. **Push só com autorização expressa do dono do repositório.** Antes de cada push:
   1. `make verificar` sem erros (formato, vet, testes com `-race`, integração no DynamoDB Local,
      govulncheck, gosec, terraform validate, trivy, gitleaks).
   2. Revisão de red flags: OWASP Top 10 (injeção, autenticação/sessão, IDOR, SSRF, XSS, CSRF,
      cabeçalhos, upload), testes que faltam para riscos de negócio, desempenho (alocações, payload,
      chamadas ao DynamoDB).
   3. Conferir se `README.md`, `README.en.md` e o site de arquitetura (GitHub Pages: diagramas, recursos,
      custos) precisam de atualização.
   4. Apresentar relatório + diff e **esperar o code review**. Commit/push só depois do "pode".
   5. Commits semânticos ([Conventional Commits](https://www.conventionalcommits.org/)):
      `tipo(escopo): descrição`, tipo em inglês (`feat`, `fix`, `docs`, `refactor`, `test`, `perf`,
      `build`, `ci`, `chore`, `revert`), escopo e descrição em português; `!` ou rodapé
      `BREAKING CHANGE:` para mudança incompatível; um assunto por commit. Autor e push pela conta
      GitHub `gatolegal` (dona do repositório).
2. **Um conector por vez.** Só comece a análise de um portal novo quando o anterior estiver funcional
   em produção. Antes de codar, documente a análise do portal no comentário do pacote do conector
   (endpoints, login, captcha, formato da resposta, erros reais gravados em `testdata/`).
3. **Assíncrono sempre que possível.** Etapa síncrona só quando o portal exigir ação humana
   (captcha, login do advogado) que não dá para automatizar.
4. **Código em português** (linguagem do domínio jurídico). Nomes técnicos consagrados podem ficar em inglês.

## Arquitetura (DDD + Clean Architecture)

- `internal/dominio/`: entidades e value objects puros (sem dependências externas).
- `internal/aplicacao/`: casos de uso e portas (interfaces). Não importa infra.
- `internal/conectores/<portal>/`: um pacote por portal, implementando `aplicacao.Conector`.
  Registro em `internal/montagem/montagem.go` (`NovoCatalogo`).
- `internal/infra/`: adaptadores (AWS, memória, e-mail, Lambda).
- `internal/web/`: HTTP, templates, estáticos.
- `internal/montagem/`: raiz de composição (único lugar que conhece tudo).
- `infra/`: Terraform (`bootstrap/` uma vez; `prod/` por responsabilidade).

Preferir a biblioteca padrão do Go. Dependência externa nova exige justificativa no PR.

## Testes

TDD focado em **risco de negócio**, não em índice de cobertura. Cada teste diz no comentário qual
risco cobre. Conectores são testados com `httptest` e respostas reais gravadas em `testdata/`.
Adaptadores AWS têm testes `//go:build integracao` contra o DynamoDB Local.

## Comandos

- `make dev`: roda local (memória; conta `dev@atesta.local`; e-mails em `tmp/emails/*.eml`).
- `make cadastrar EMAIL=...`: cria conta em produção. **Cadastro é fechado** (decisão do dono): não
  criar autocadastro sem pedido explícito.
- `make testar` / `make testar-integracao` / `make verificar`.
- `make build`: zips das Lambdas em `dist/`.
- `make infra-plan` / `make infra-apply`: Terraform de produção (precisa de `infra/prod/prod.tfvars`).

## Configuração (12-factor)

Tudo por variáveis `ATESTA_*` (ver `internal/configuracao`). Em produção, `ATESTA_SSM_PREFIXO`
completa a configuração com o SSM Parameter Store (URL pública e segredo de origem).

## Effort recomendado

Suba o effort conforme o custo de um erro: `low` para mecânico, `medium` para telas e domínio
simples, `high` para conectores, IaC/IAM, e-mail e red flags, `xhigh` para autenticação e conectores
com login/certificado do advogado.
