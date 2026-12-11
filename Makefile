# Atesta: atalhos de desenvolvimento, verificação e deploy.
# Ferramentas de análise rodam via "go run pkg@versão" ou Docker: não entram no go.mod.

GOVULNCHECK := golang.org/x/vuln/cmd/govulncheck@latest
GOSEC       := github.com/securego/gosec/v2/cmd/gosec@latest
TRIVY       := docker run --rm -v $(CURDIR):/src -w /src aquasec/trivy:latest
GITLEAKS    := docker run --rm -v $(CURDIR):/src -w /src zricethezav/gitleaks:latest
BUILD       := CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -ldflags="-s -w" -tags lambda.norpc

EMAIL_DEV ?= dev@atesta.local

# "make" sem alvo só testa: nunca sobe servidor (ferramentas como o autobuild do CodeQL rodam "make").
.DEFAULT_GOAL := testar

.PHONY: dev cadastrar testar testar-integracao verificar formato vet vulnerabilidades gosec iac segredos build infra-plan infra-apply

dev: ## roda local em memória (conta: EMAIL_DEV); e-mails viram .eml em tmp/emails
	ATESTA_ADVOGADOS_DEV=$(EMAIL_DEV) go run ./cmd/web

cadastrar: ## cria conta em produção (cadastro fechado): make cadastrar EMAIL=ana@escritorio.com.br
	go run ./cmd/cadastrar -email "$(EMAIL)"

testar:
	go test -race -count=1 ./...

testar-integracao: ## adaptadores AWS contra o DynamoDB Local (Docker)
	docker run -d --rm --name atesta-dynamo -p 8000:8000 amazon/dynamodb-local:latest -jar DynamoDBLocal.jar -inMemory
	for i in 1 2 3 4 5 6 7 8 9 10 11 12 13 14 15; do curl -s -o /dev/null http://localhost:8000 && break; sleep 1; done
	ATESTA_TESTE_DYNAMO=http://localhost:8000 go test -race -count=1 -tags integracao ./internal/infra/aws/; \
	  status=$$?; docker stop atesta-dynamo >/dev/null; exit $$status

verificar: formato vet testar testar-integracao vulnerabilidades gosec iac segredos ## tudo que roda antes de cada push
	@echo "verificar: OK"

formato:
	@test -z "$$(gofmt -l .)" || (gofmt -l . && echo "rode: gofmt -w ." && exit 1)
	terraform fmt -check -recursive infra

vet:
	go vet ./...

vulnerabilidades:
	go run $(GOVULNCHECK) ./...

gosec:
	go run $(GOSEC) -quiet -exclude-dir=internal/aplicacao/testes ./...

iac: build
	terraform -chdir=infra/bootstrap init -backend=false -input=false >/dev/null
	terraform -chdir=infra/bootstrap validate
	terraform -chdir=infra/prod init -backend=false -input=false >/dev/null
	terraform -chdir=infra/prod validate
	$(TRIVY) config --exit-code 1 --severity HIGH,CRITICAL --skip-dirs .terraform infra

segredos:
	$(GITLEAKS) detect --no-git --source /src --config /src/.gitleaks.toml --no-banner --redact

build: ## binários Lambda (linux/arm64) em dist/
	mkdir -p dist/web dist/trabalhador
	$(BUILD) -o dist/web/bootstrap ./cmd/web
	$(BUILD) -o dist/trabalhador/bootstrap ./cmd/trabalhador
	rm -f dist/web.zip dist/trabalhador.zip
	cd dist/web && zip -q -X ../web.zip bootstrap
	cd dist/trabalhador && zip -q -X ../trabalhador.zip bootstrap

infra-plan: build
	terraform -chdir=infra/prod plan -var-file=prod.tfvars -out=plano.tfplan

infra-apply:
	terraform -chdir=infra/prod apply plano.tfplan
