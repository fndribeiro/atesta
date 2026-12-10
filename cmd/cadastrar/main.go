// Comando cadastrar: cria a conta de um advogado (o cadastro é fechado).
// Roda na máquina do administrador, com as credenciais AWS dele:
//
//	go run ./cmd/cadastrar -email ana@escritorio.com.br
//	go run ./cmd/cadastrar -tabela atesta -email ana@escritorio.com.br
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"

	"github.com/fndribeiro/atesta/internal/aplicacao"
	"github.com/fndribeiro/atesta/internal/aplicacao/perfil"
	"github.com/fndribeiro/atesta/internal/configuracao"
	awsinfra "github.com/fndribeiro/atesta/internal/infra/aws"
	"github.com/fndribeiro/atesta/internal/montagem"
)

func main() {
	email := flag.String("email", "", "e-mail do advogado")
	tabela := flag.String("tabela", "atesta", "tabela DynamoDB")
	regiao := flag.String("regiao", "sa-east-1", "região AWS")
	flag.Parse()
	if *email == "" {
		flag.Usage()
		os.Exit(2)
	}

	ctx := context.Background()
	awsCfg, err := config.LoadDefaultConfig(ctx, config.WithRegion(*regiao))
	if err != nil {
		sair(err)
	}
	cfg, err := configuracao.Carregar(func(string) string { return "" })
	if err != nil {
		sair(err)
	}
	s := &perfil.Servico{
		Advogados: &awsinfra.Dynamo{Cliente: dynamodb.NewFromConfig(awsCfg), Tabela: *tabela, Agora: time.Now},
		Catalogo:  montagem.Catalogo(cfg),
		Agora:     time.Now,
		NovoID:    aplicacao.NovoID,
	}
	adv, err := s.Cadastrar(ctx, *email)
	if err != nil {
		sair(err)
	}
	fmt.Printf("cadastrado: %s (sem conectores; o guia aparece no primeiro acesso)\n", adv.Email)
}

func sair(err error) {
	fmt.Fprintln(os.Stderr, "erro:", err)
	os.Exit(1)
}
