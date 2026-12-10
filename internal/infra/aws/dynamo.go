// Package aws implementa as portas com serviços gerenciados da AWS.
//
// DynamoDB em tabela única: pk/sk genéricos, um índice (gsi1) para listar
// pedidos por advogado e o atributo "expira" (epoch) como TTL nativo.
//
//	ADV#<id>        ADV     perfil do advogado (JSON em "dados")
//	EMAIL#<email>   EMAIL   índice de unicidade do e-mail → id
//	PED#<id>        PED     pedido (JSON em "dados", "versao" para trava otimista)
//	LOGIN#<hash>    LOGIN   token do link mágico (só o hash)
//	SESSAO#<hash>   SESSAO  sessão (só o hash)
//	TAXA#<chave>#<janela> TAXA  contador do limitador
package aws

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"

	"github.com/fndribeiro/atesta/internal/aplicacao"
	"github.com/fndribeiro/atesta/internal/dominio/advogado"
	"github.com/fndribeiro/atesta/internal/dominio/consultado"
	"github.com/fndribeiro/atesta/internal/dominio/pedido"
)

// RetencaoPedidos limita quanto tempo o documento do consultado fica guardado.
const RetencaoPedidos = 30 * 24 * time.Hour

// Dynamo implementa os repositórios, tokens, sessões e o limitador.
type Dynamo struct {
	Cliente *dynamodb.Client
	Tabela  string
	Agora   aplicacao.Relogio
}

type av = types.AttributeValue

func s(v string) av { return &types.AttributeValueMemberS{Value: v} }
func n(v int64) av  { return &types.AttributeValueMemberN{Value: strconv.FormatInt(v, 10)} }

func chave(pk, sk string) map[string]av { return map[string]av{"pk": s(pk), "sk": s(sk)} }

func texto(item map[string]av, nome string) string {
	if v, ok := item[nome].(*types.AttributeValueMemberS); ok {
		return v.Value
	}
	return ""
}

func numero(item map[string]av, nome string) int64 {
	if v, ok := item[nome].(*types.AttributeValueMemberN); ok {
		i, _ := strconv.ParseInt(v.Value, 10, 64)
		return i
	}
	return 0
}

func condicaoFalhou(err error) bool {
	var cond *types.ConditionalCheckFailedException
	var trans *types.TransactionCanceledException
	return errors.As(err, &cond) || errors.As(err, &trans)
}

func (d *Dynamo) obter(ctx context.Context, pk, sk string) (map[string]av, error) {
	out, err := d.Cliente.GetItem(ctx, &dynamodb.GetItemInput{
		TableName: &d.Tabela, Key: chave(pk, sk), ConsistentRead: aws.Bool(true),
	})
	if err != nil {
		return nil, err
	}
	if len(out.Item) == 0 {
		return nil, aplicacao.ErrNaoEncontrado
	}
	return out.Item, nil
}

// --- RepositorioAdvogados

type advogadoDTO struct {
	ID         string    `json:"id"`
	Email      string    `json:"email"`
	Conectores []string  `json:"conectores"`
	CriadoEm   time.Time `json:"criadoEm"`
}

func itemAdvogado(a advogado.Advogado) (map[string]av, error) {
	dados, err := json.Marshal(advogadoDTO{a.ID, a.Email, a.ConectoresAtivos, a.CriadoEm})
	if err != nil {
		return nil, err
	}
	item := chave("ADV#"+a.ID, "ADV")
	item["dados"] = s(string(dados))
	return item, nil
}

func lerAdvogado(item map[string]av) (advogado.Advogado, error) {
	var dto advogadoDTO
	if err := json.Unmarshal([]byte(texto(item, "dados")), &dto); err != nil {
		return advogado.Advogado{}, fmt.Errorf("advogado corrompido: %w", err)
	}
	return advogado.Advogado{ID: dto.ID, Email: dto.Email, ConectoresAtivos: dto.Conectores, CriadoEm: dto.CriadoEm}, nil
}

func (d *Dynamo) BuscarPorID(ctx context.Context, id string) (advogado.Advogado, error) {
	item, err := d.obter(ctx, "ADV#"+id, "ADV")
	if err != nil {
		return advogado.Advogado{}, err
	}
	return lerAdvogado(item)
}

func (d *Dynamo) BuscarPorEmail(ctx context.Context, email string) (advogado.Advogado, error) {
	item, err := d.obter(ctx, "EMAIL#"+email, "EMAIL")
	if err != nil {
		return advogado.Advogado{}, err
	}
	return d.BuscarPorID(ctx, texto(item, "advogado"))
}

// Criar grava o perfil e reserva o e-mail numa transação: dois primeiros
// acessos simultâneos não criam duas contas.
func (d *Dynamo) Criar(ctx context.Context, a advogado.Advogado) error {
	item, err := itemAdvogado(a)
	if err != nil {
		return err
	}
	email := chave("EMAIL#"+a.Email, "EMAIL")
	email["advogado"] = s(a.ID)
	naoExiste := aws.String("attribute_not_exists(pk)")
	_, err = d.Cliente.TransactWriteItems(ctx, &dynamodb.TransactWriteItemsInput{
		TransactItems: []types.TransactWriteItem{
			{Put: &types.Put{TableName: &d.Tabela, Item: item, ConditionExpression: naoExiste}},
			{Put: &types.Put{TableName: &d.Tabela, Item: email, ConditionExpression: naoExiste}},
		},
	})
	if condicaoFalhou(err) {
		return aplicacao.ErrConflitoDeVersao
	}
	return err
}

func (d *Dynamo) Atualizar(ctx context.Context, a advogado.Advogado) error {
	item, err := itemAdvogado(a)
	if err != nil {
		return err
	}
	_, err = d.Cliente.PutItem(ctx, &dynamodb.PutItemInput{
		TableName: &d.Tabela, Item: item, ConditionExpression: aws.String("attribute_exists(pk)"),
	})
	if condicaoFalhou(err) {
		return aplicacao.ErrNaoEncontrado
	}
	return err
}

// --- RepositorioPedidos

// Pedidos expõe o repositório de pedidos.
func (d *Dynamo) Pedidos() aplicacao.RepositorioPedidos { return pedidos{d} }

type pedidos struct{ d *Dynamo }

type pedidoDTO struct {
	ID         string           `json:"id"`
	AdvogadoID string           `json:"advogadoId"`
	Documento  string           `json:"documento"`
	Emissoes   []pedido.Emissao `json:"emissoes"`
	CriadoEm   time.Time        `json:"criadoEm"`
	EnviadoEm  *time.Time       `json:"enviadoEm,omitempty"`
}

func lerPedido(item map[string]av) (*pedido.Pedido, error) {
	var dto pedidoDTO
	if err := json.Unmarshal([]byte(texto(item, "dados")), &dto); err != nil {
		return nil, fmt.Errorf("pedido corrompido: %w", err)
	}
	c, err := consultado.Novo(dto.Documento)
	if err != nil {
		return nil, fmt.Errorf("pedido %s com documento corrompido: %w", dto.ID, err)
	}
	return &pedido.Pedido{
		ID: dto.ID, AdvogadoID: dto.AdvogadoID, Consultado: c, Emissoes: dto.Emissoes,
		CriadoEm: dto.CriadoEm, EnviadoEm: dto.EnviadoEm, Versao: int(numero(item, "versao")),
	}, nil
}

func (r pedidos) Buscar(ctx context.Context, id string) (*pedido.Pedido, error) {
	item, err := r.d.obter(ctx, "PED#"+id, "PED")
	if err != nil {
		return nil, err
	}
	return lerPedido(item)
}

func (r pedidos) ListarPorAdvogado(ctx context.Context, advogadoID string, limite int) ([]*pedido.Pedido, error) {
	out, err := r.d.Cliente.Query(ctx, &dynamodb.QueryInput{
		TableName:                 &r.d.Tabela,
		IndexName:                 aws.String("gsi1"),
		KeyConditionExpression:    aws.String("gsi1pk = :adv"),
		ExpressionAttributeValues: map[string]av{":adv": s("ADV#" + advogadoID)},
		ScanIndexForward:          aws.Bool(false),
		Limit:                     aws.Int32(int32(min(limite, 100))), // #nosec G115 -- limitado a 100
	})
	if err != nil {
		return nil, err
	}
	lista := make([]*pedido.Pedido, 0, len(out.Items))
	for _, item := range out.Items {
		p, err := lerPedido(item)
		if err != nil {
			return nil, err
		}
		lista = append(lista, p)
	}
	return lista, nil
}

func (r pedidos) Salvar(ctx context.Context, p *pedido.Pedido) error {
	dados, err := json.Marshal(pedidoDTO{p.ID, p.AdvogadoID, p.Consultado.Documento.Numero(), p.Emissoes, p.CriadoEm, p.EnviadoEm})
	if err != nil {
		return err
	}
	item := chave("PED#"+p.ID, "PED")
	item["dados"] = s(string(dados))
	item["versao"] = n(int64(p.Versao + 1))
	item["gsi1pk"] = s("ADV#" + p.AdvogadoID)
	item["gsi1sk"] = s(p.CriadoEm.UTC().Format(time.RFC3339Nano))
	item["expira"] = n(p.CriadoEm.Add(RetencaoPedidos).Unix())

	entrada := &dynamodb.PutItemInput{TableName: &r.d.Tabela, Item: item}
	if p.Versao == 0 {
		entrada.ConditionExpression = aws.String("attribute_not_exists(pk)")
	} else {
		entrada.ConditionExpression = aws.String("versao = :v")
		entrada.ExpressionAttributeValues = map[string]av{":v": n(int64(p.Versao))}
	}
	_, err = r.d.Cliente.PutItem(ctx, entrada)
	if condicaoFalhou(err) {
		return aplicacao.ErrConflitoDeVersao
	}
	if err != nil {
		return err
	}
	p.Versao++
	return nil
}

// --- TokensLogin e Sessoes

func (d *Dynamo) Tokens() aplicacao.TokensLogin { return segredos{d, "LOGIN", "email"} }
func (d *Dynamo) Sessoes() aplicacao.Sessoes    { return segredos{d, "SESSAO", "advogado"} }

// segredos guarda um valor por hash, com TTL. Serve a tokens e sessões.
type segredos struct {
	d     *Dynamo
	tipo  string
	campo string
}

func (g segredos) gravar(ctx context.Context, hash, valor string, expiraEm time.Time) error {
	item := chave(g.tipo+"#"+hash, g.tipo)
	item[g.campo] = s(valor)
	item["expira"] = n(expiraEm.Unix())
	_, err := g.d.Cliente.PutItem(ctx, &dynamodb.PutItemInput{TableName: &g.d.Tabela, Item: item})
	return err
}

func (g segredos) Guardar(ctx context.Context, hash, email string, expiraEm time.Time) error {
	return g.gravar(ctx, hash, email, expiraEm)
}

func (g segredos) Criar(ctx context.Context, hash, advogadoID string, expiraEm time.Time) error {
	return g.gravar(ctx, hash, advogadoID, expiraEm)
}

// Consumir apaga e devolve numa única operação condicional: só um dos
// pedidos concorrentes vê o item existir (uso único garantido pelo banco).
func (g segredos) Consumir(ctx context.Context, hash string) (string, time.Time, error) {
	out, err := g.d.Cliente.DeleteItem(ctx, &dynamodb.DeleteItemInput{
		TableName: &g.d.Tabela, Key: chave(g.tipo+"#"+hash, g.tipo), ReturnValues: types.ReturnValueAllOld,
		ConditionExpression: aws.String("attribute_exists(pk)"),
	})
	if condicaoFalhou(err) {
		return "", time.Time{}, aplicacao.ErrNaoEncontrado
	}
	if err != nil {
		return "", time.Time{}, err
	}
	if len(out.Attributes) == 0 {
		return "", time.Time{}, aplicacao.ErrNaoEncontrado
	}
	return texto(out.Attributes, g.campo), time.Unix(numero(out.Attributes, "expira"), 0), nil
}

func (g segredos) Buscar(ctx context.Context, hash string) (string, time.Time, error) {
	item, err := g.d.obter(ctx, g.tipo+"#"+hash, g.tipo)
	if err != nil {
		return "", time.Time{}, err
	}
	return texto(item, g.campo), time.Unix(numero(item, "expira"), 0), nil
}

func (g segredos) Apagar(ctx context.Context, hash string) error {
	_, err := g.d.Cliente.DeleteItem(ctx, &dynamodb.DeleteItemInput{TableName: &g.d.Tabela, Key: chave(g.tipo+"#"+hash, g.tipo)})
	return err
}

// --- LimitadorTaxa (janela fixa, contador atômico)

func (d *Dynamo) Permitir(ctx context.Context, chaveTaxa string, limite int, janela time.Duration) (bool, error) {
	agora := d.Agora()
	inicio := agora.Truncate(janela)
	out, err := d.Cliente.UpdateItem(ctx, &dynamodb.UpdateItemInput{
		TableName:        &d.Tabela,
		Key:              chave("TAXA#"+chaveTaxa+"#"+strconv.FormatInt(inicio.Unix(), 10), "TAXA"),
		UpdateExpression: aws.String("ADD contagem :um SET expira = :expira"),
		ExpressionAttributeValues: map[string]av{
			":um": n(1), ":expira": n(inicio.Add(2 * janela).Unix()),
		},
		ReturnValues: types.ReturnValueUpdatedNew,
	})
	if err != nil {
		return false, err
	}
	return numero(out.Attributes, "contagem") <= int64(limite), nil
}
