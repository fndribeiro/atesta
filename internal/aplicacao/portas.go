// Package aplicacao define as portas (interfaces) que os casos de uso usam.
// Os adaptadores concretos (AWS, memória, portais) ficam em internal/infra e
// internal/conectores, e dependem destas interfaces, nunca o contrário.
package aplicacao

import (
	"context"
	"errors"
	"time"

	"github.com/fndribeiro/atesta/internal/dominio/advogado"
	"github.com/fndribeiro/atesta/internal/dominio/certidao"
	"github.com/fndribeiro/atesta/internal/dominio/consultado"
	"github.com/fndribeiro/atesta/internal/dominio/pedido"
)

// Erros que os conectores devolvem. A classificação decide se há nova
// tentativa (ErrPortalIndisponivel) ou se a falha vai direto ao advogado.
var (
	ErrDesafioInvalido    = errors.New("resposta do captcha incorreta ou expirada")
	ErrPortalIndisponivel = errors.New("portal indisponível no momento")
	ErrDadosRecusados     = errors.New("portal recusou os dados do consultado")
)

// Erros de persistência.
var (
	ErrNaoEncontrado    = errors.New("registro não encontrado")
	ErrConflitoDeVersao = errors.New("registro alterado por outro processo")
)

// TipoDesafio diz se o portal exige alguma ação humana antes de emitir.
type TipoDesafio int

const (
	SemDesafio TipoDesafio = iota
	DesafioCaptcha
)

// Desafio é um captcha obtido do portal, exibido ao advogado.
type Desafio struct {
	Token       string
	Imagem      []byte
	TipoImagem  string // ex.: image/jpeg
	Audio       []byte // opcional (acessibilidade)
	TipoAudio   string // ex.: audio/wav
	ExpiraEm    time.Time
	CodigoPorta string // conector que gerou o desafio
}

// RespostaDesafio é o que o advogado digitou para um desafio.
type RespostaDesafio struct {
	Token    string
	Resposta string
}

// Conector emite a certidão de um portal. Adicionar um portal = implementar
// esta interface em um pacote novo e registrá-lo no Catalogo.
type Conector interface {
	Codigo() string
	Nome() string
	Desafio() TipoDesafio
	Emitir(ctx context.Context, c consultado.Consultado, r RespostaDesafio) (certidao.Certidao, error)
}

// ConectorComDesafio é implementado pelos conectores com Desafio() != SemDesafio.
type ConectorComDesafio interface {
	Conector
	NovoDesafio(ctx context.Context) (Desafio, error)
}

type RepositorioAdvogados interface {
	BuscarPorID(ctx context.Context, id string) (advogado.Advogado, error)
	BuscarPorEmail(ctx context.Context, email string) (advogado.Advogado, error)
	// Criar falha com ErrConflitoDeVersao se o e-mail já tiver conta.
	Criar(ctx context.Context, a advogado.Advogado) error
	Atualizar(ctx context.Context, a advogado.Advogado) error
}

type RepositorioPedidos interface {
	Buscar(ctx context.Context, id string) (*pedido.Pedido, error)
	ListarPorAdvogado(ctx context.Context, advogadoID string, limite int) ([]*pedido.Pedido, error)
	// Salvar grava com trava otimista: falha com ErrConflitoDeVersao se a
	// versão gravada não for p.Versao, e incrementa p.Versao em caso de sucesso.
	Salvar(ctx context.Context, p *pedido.Pedido) error
}

// TokensLogin guarda apenas o hash do token do link mágico.
type TokensLogin interface {
	Guardar(ctx context.Context, hash, email string, expiraEm time.Time) error
	// Consumir apaga e devolve o token de forma atômica (uso único).
	Consumir(ctx context.Context, hash string) (email string, expiraEm time.Time, err error)
}

// Sessoes guarda apenas o hash do identificador de sessão.
type Sessoes interface {
	Criar(ctx context.Context, hash, advogadoID string, expiraEm time.Time) error
	Buscar(ctx context.Context, hash string) (advogadoID string, expiraEm time.Time, err error)
	Apagar(ctx context.Context, hash string) error
}

// LimitadorTaxa conta eventos por chave em uma janela de tempo.
type LimitadorTaxa interface {
	Permitir(ctx context.Context, chave string, limite int, janela time.Duration) (bool, error)
}

type Armazenamento interface {
	Guardar(ctx context.Context, chave string, conteudo []byte, tipo string) error
	Ler(ctx context.Context, chave string) ([]byte, error)
	Apagar(ctx context.Context, chaves ...string) error
}

// Anexo de e-mail.
type Anexo struct {
	Nome     string
	Tipo     string
	Conteudo []byte
}

// Mensagem de e-mail em texto simples (sem HTML: menos superfície e menos
// chance de cair em spam por formatação).
type Mensagem struct {
	Para    string
	Assunto string
	Texto   string
	Anexos  []Anexo
}

type Mensageiro interface {
	Enviar(ctx context.Context, m Mensagem) error
}

// FilaPedidos entrega o pedido ao trabalhador assíncrono.
type FilaPedidos interface {
	Publicar(ctx context.Context, pedidoID string) error
}

// Relogio permite testar expirações sem depender da hora real.
type Relogio func() time.Time

// GeradorID cria identificadores opacos.
type GeradorID func() string
