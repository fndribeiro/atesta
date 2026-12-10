// Package montagem é a raiz de composição: liga casos de uso, conectores e
// adaptadores conforme a configuração. Único lugar que conhece todos eles.
package montagem

import (
	"context"
	"crypto/tls"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"time"

	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/sesv2"
	"github.com/aws/aws-sdk-go-v2/service/sqs"

	"github.com/fndribeiro/atesta/internal/aplicacao"
	"github.com/fndribeiro/atesta/internal/aplicacao/autenticacao"
	"github.com/fndribeiro/atesta/internal/aplicacao/emissao"
	"github.com/fndribeiro/atesta/internal/aplicacao/perfil"
	"github.com/fndribeiro/atesta/internal/conectores/tst"
	"github.com/fndribeiro/atesta/internal/configuracao"
	awsinfra "github.com/fndribeiro/atesta/internal/infra/aws"
	"github.com/fndribeiro/atesta/internal/infra/email"
	"github.com/fndribeiro/atesta/internal/infra/memoria"
	"github.com/fndribeiro/atesta/internal/web"
)

// Aplicacao expõe o que os executáveis precisam.
type Aplicacao struct {
	Web     http.Handler
	Emissao *emissao.Servico
	Perfil  *perfil.Servico
}

type portas struct {
	advogados  aplicacao.RepositorioAdvogados
	pedidos    aplicacao.RepositorioPedidos
	tokens     aplicacao.TokensLogin
	sessoes    aplicacao.Sessoes
	limitador  aplicacao.LimitadorTaxa
	arquivos   aplicacao.Armazenamento
	fila       aplicacao.FilaPedidos
	mensageiro aplicacao.Mensageiro
}

// Configuracao lê o ambiente e, se ATESTA_SSM_PREFIXO estiver definido,
// completa com os parâmetros do SSM (produção).
func Configuracao(ctx context.Context) (configuracao.Config, error) {
	getenv := os.Getenv
	if prefixo := os.Getenv("ATESTA_SSM_PREFIXO"); prefixo != "" {
		var err error
		if getenv, err = awsinfra.AmbienteComSSM(ctx, prefixo, os.Getenv); err != nil {
			return configuracao.Config{}, err
		}
	}
	return configuracao.Carregar(getenv)
}

// Catalogo registra os conectores disponíveis. Novo portal = uma linha aqui.
func Catalogo(cfg configuracao.Config) *aplicacao.Catalogo {
	return aplicacao.NovoCatalogo(
		tst.Novo(clientePortais(cfg.URLBase), cfg.TSTURL, time.Now),
	)
}

// Montar cria a aplicação completa.
func Montar(ctx context.Context, cfg configuracao.Config, log *slog.Logger) (*Aplicacao, error) {
	catalogo := Catalogo(cfg)

	var p portas
	var filaMemoria *memoria.Fila
	switch cfg.Adaptadores {
	case "aws":
		var err error
		if p, err = portasAWS(ctx, cfg); err != nil {
			return nil, err
		}
	default:
		banco := memoria.NovoBanco(time.Now)
		filaMemoria = &memoria.Fila{Erro: func(id string, err error) { log.Error("processar pedido", "pedido", id, "erro", err) }}
		p = portas{
			advogados: banco, pedidos: banco.Pedidos(), tokens: banco.Tokens(), sessoes: banco.Sessoes(),
			limitador: banco, arquivos: banco.Arquivos(), fila: filaMemoria,
			mensageiro: &email.Arquivo{Diretorio: cfg.DiretorioEmails, Remetente: cfg.EmailRemetente, Log: log},
		}
	}

	emi := &emissao.Servico{
		Catalogo: catalogo, Pedidos: p.pedidos, Advogados: p.advogados, Armazenamento: p.arquivos,
		Fila: p.fila, Mensageiro: p.mensageiro, Limitador: p.limitador, Agora: time.Now, NovoID: aplicacao.NovoID, Log: log,
		Tentativas: 3, Espera: 2 * time.Second,
	}
	if filaMemoria != nil {
		filaMemoria.Processar = emi.Processar
	}

	perf := &perfil.Servico{Advogados: p.advogados, Catalogo: catalogo, Agora: time.Now, NovoID: aplicacao.NovoID}
	if cfg.Adaptadores == "memoria" {
		for _, e := range cfg.AdvogadosDev {
			if _, err := perf.Cadastrar(ctx, e); err != nil {
				return nil, fmt.Errorf("cadastrar %q (ATESTA_ADVOGADOS_DEV): %w", e, err)
			}
		}
	}

	servidor := &web.Servidor{
		Autenticacao: &autenticacao.Servico{
			Advogados: p.advogados, Tokens: p.tokens, Sessoes: p.sessoes, Limitador: p.limitador,
			Mensageiro: p.mensageiro, Agora: time.Now, URLBase: cfg.URLBase,
		},
		Emissao: emi, Perfil: perf, Catalogo: catalogo,
		Log: log, URLBase: cfg.URLBase, SegredoOrigem: cfg.SegredoOrigem,
	}
	h, err := servidor.Rotas()
	if err != nil {
		return nil, fmt.Errorf("montar rotas: %w", err)
	}
	return &Aplicacao{Web: h, Emissao: emi, Perfil: perf}, nil
}

func portasAWS(ctx context.Context, cfg configuracao.Config) (portas, error) {
	awsCfg, err := config.LoadDefaultConfig(ctx)
	if err != nil {
		return portas{}, fmt.Errorf("configuração AWS: %w", err)
	}
	dynamo := &awsinfra.Dynamo{Cliente: dynamodb.NewFromConfig(awsCfg), Tabela: cfg.Tabela, Agora: time.Now}
	return portas{
		advogados: dynamo, pedidos: dynamo.Pedidos(), tokens: dynamo.Tokens(), sessoes: dynamo.Sessoes(), limitador: dynamo,
		arquivos:   &awsinfra.S3{Cliente: s3.NewFromConfig(awsCfg), Bucket: cfg.Bucket},
		fila:       &awsinfra.SQS{Cliente: sqs.NewFromConfig(awsCfg), FilaURL: cfg.FilaURL},
		mensageiro: &awsinfra.SES{Cliente: sesv2.NewFromConfig(awsCfg), Remetente: cfg.EmailRemetente},
	}, nil
}

// clientePortais tem timeout, TLS >= 1.2 e se identifica (boa vizinhança
// com os portais públicos).
func clientePortais(urlBase string) *http.Client {
	transporte := http.DefaultTransport.(*http.Transport).Clone()
	transporte.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12}
	return &http.Client{
		Timeout:   25 * time.Second,
		Transport: identificado{base: transporte, agente: "Atesta/1.0 (+" + urlBase + ")"},
	}
}

type identificado struct {
	base   http.RoundTripper
	agente string
}

func (i identificado) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("User-Agent", i.agente)
	return i.base.RoundTrip(r)
}
