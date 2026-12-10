//go:build integracao

// Testes contra o DynamoDB Local (make testar-integracao). Cobrem o que só o
// banco real garante: condições atômicas (conta única, trava otimista, uso
// único do token) e o formato gravado.
package aws_test

import (
	"context"
	"errors"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"

	"github.com/fndribeiro/atesta/internal/aplicacao"
	"github.com/fndribeiro/atesta/internal/dominio/advogado"
	"github.com/fndribeiro/atesta/internal/dominio/consultado"
	"github.com/fndribeiro/atesta/internal/dominio/pedido"
	awsinfra "github.com/fndribeiro/atesta/internal/infra/aws"
)

func novoDynamo(t *testing.T) *awsinfra.Dynamo {
	t.Helper()
	endpoint := os.Getenv("ATESTA_TESTE_DYNAMO")
	if endpoint == "" {
		t.Skip("defina ATESTA_TESTE_DYNAMO (ex.: http://localhost:8000)")
	}
	ctx := context.Background()
	cliente := dynamodb.New(dynamodb.Options{
		Region: "sa-east-1", BaseEndpoint: aws.String(endpoint),
		Credentials: credentials.NewStaticCredentialsProvider("local", "local", ""),
	})
	tabela := "atesta-teste-" + aplicacao.NovoID()
	s := func(v string) *string { return &v }
	_, err := cliente.CreateTable(ctx, &dynamodb.CreateTableInput{
		TableName:   &tabela,
		BillingMode: types.BillingModePayPerRequest,
		AttributeDefinitions: []types.AttributeDefinition{
			{AttributeName: s("pk"), AttributeType: types.ScalarAttributeTypeS},
			{AttributeName: s("sk"), AttributeType: types.ScalarAttributeTypeS},
			{AttributeName: s("gsi1pk"), AttributeType: types.ScalarAttributeTypeS},
			{AttributeName: s("gsi1sk"), AttributeType: types.ScalarAttributeTypeS},
		},
		KeySchema: []types.KeySchemaElement{
			{AttributeName: s("pk"), KeyType: types.KeyTypeHash},
			{AttributeName: s("sk"), KeyType: types.KeyTypeRange},
		},
		GlobalSecondaryIndexes: []types.GlobalSecondaryIndex{{
			IndexName: s("gsi1"),
			KeySchema: []types.KeySchemaElement{
				{AttributeName: s("gsi1pk"), KeyType: types.KeyTypeHash},
				{AttributeName: s("gsi1sk"), KeyType: types.KeyTypeRange},
			},
			Projection: &types.Projection{ProjectionType: types.ProjectionTypeAll},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	return &awsinfra.Dynamo{Cliente: cliente, Tabela: tabela, Agora: time.Now}
}

func TestAdvogado_ContaUnicaPorEmailMesmoEmCorrida(t *testing.T) {
	d := novoDynamo(t)
	ctx := context.Background()
	var wg sync.WaitGroup
	erros := make([]error, 5)
	for i := range erros {
		wg.Go(func() {
			a, _ := advogado.Novo(aplicacao.NovoID(), "ana@adv.br", []string{"tst-cndt"}, time.Now())
			erros[i] = d.Criar(ctx, a)
		})
	}
	wg.Wait()
	criados := 0
	for _, err := range erros {
		switch {
		case err == nil:
			criados++
		case !errors.Is(err, aplicacao.ErrConflitoDeVersao):
			t.Fatalf("erro inesperado: %v", err)
		}
	}
	if criados != 1 {
		t.Fatalf("contas criadas = %d; esperado 1", criados)
	}
	a, err := d.BuscarPorEmail(ctx, "ana@adv.br")
	if err != nil || len(a.ConectoresAtivos) != 1 {
		t.Fatalf("BuscarPorEmail = %+v, %v", a, err)
	}
	a.DefinirConectores(nil)
	if err := d.Atualizar(ctx, a); err != nil {
		t.Fatal(err)
	}
}

func TestPedido_TravaOtimistaEListagem(t *testing.T) {
	d := novoDynamo(t)
	repo := d.Pedidos()
	ctx := context.Background()
	c, _ := consultado.Novo("12.ABC.345/01DE-35")
	p, _ := pedido.Novo("p1", "adv1", c, []string{"tst-cndt"}, time.Now())

	if err := repo.Salvar(ctx, p); err != nil || p.Versao != 1 {
		t.Fatalf("primeiro Salvar: %v, versão %d", err, p.Versao)
	}
	copia, _ := repo.Buscar(ctx, "p1")
	_ = p.RegistrarEmissao("tst-cndt", "pedidos/p1/tst-cndt.pdf")
	if err := repo.Salvar(ctx, p); err != nil {
		t.Fatal(err)
	}
	_ = copia.RegistrarFalha("tst-cndt", "atrasado")
	if err := repo.Salvar(ctx, copia); !errors.Is(err, aplicacao.ErrConflitoDeVersao) {
		t.Errorf("gravação com versão velha: erro = %v; esperado ErrConflitoDeVersao", err)
	}

	lido, err := repo.Buscar(ctx, "p1")
	if err != nil || lido.Emissoes[0].Situacao != pedido.Emitida || lido.Consultado.Documento.Formatado() != "12.ABC.345/01DE-35" {
		t.Fatalf("Buscar = %+v, %v", lido, err)
	}
	lista, err := repo.ListarPorAdvogado(ctx, "adv1", 10)
	if err != nil || len(lista) != 1 {
		t.Fatalf("ListarPorAdvogado = %d, %v", len(lista), err)
	}
	if outros, _ := repo.ListarPorAdvogado(ctx, "adv2", 10); len(outros) != 0 {
		t.Error("listagem vazou pedido de outro advogado")
	}
}

func TestToken_UsoUnicoMesmoEmCorrida(t *testing.T) {
	d := novoDynamo(t)
	tokens := d.Tokens()
	ctx := context.Background()
	_ = tokens.Guardar(ctx, "hash", "ana@adv.br", time.Now().Add(time.Minute))

	var wg sync.WaitGroup
	sucessos := make([]bool, 5)
	for i := range sucessos {
		wg.Go(func() {
			_, _, err := tokens.Consumir(ctx, "hash")
			sucessos[i] = err == nil
		})
	}
	wg.Wait()
	n := 0
	for _, ok := range sucessos {
		if ok {
			n++
		}
	}
	if n != 1 {
		t.Errorf("token consumido %d vezes; esperado 1", n)
	}
}

func TestLimitador(t *testing.T) {
	d := novoDynamo(t)
	ctx := context.Background()
	for i := range 3 {
		ok, err := d.Permitir(ctx, "chave", 3, time.Hour)
		if err != nil || !ok {
			t.Fatalf("pedido %d: %v %v", i+1, ok, err)
		}
	}
	if ok, _ := d.Permitir(ctx, "chave", 3, time.Hour); ok {
		t.Error("4º pedido deveria ser barrado")
	}
}
