// Package autenticacao implementa o login sem senha por link mágico.
package autenticacao

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"time"

	"github.com/fndribeiro/atesta/internal/aplicacao"
	"github.com/fndribeiro/atesta/internal/dominio/advogado"
)

const (
	ValidadeLink   = 15 * time.Minute
	ValidadeSessao = 30 * 24 * time.Hour

	limiteLinksPorEmail = 3
	janelaPorEmail      = 15 * time.Minute
	limiteLinksPorIP    = 20
	janelaPorIP         = time.Hour
)

var (
	ErrLinkInvalido     = errors.New("link inválido ou expirado")
	ErrSessaoInvalida   = errors.New("sessão inválida ou expirada")
	ErrMuitasTentativas = errors.New("muitas solicitações; aguarde alguns minutos")
)

// Servico reúne as dependências do login.
type Servico struct {
	Advogados  aplicacao.RepositorioAdvogados
	Tokens     aplicacao.TokensLogin
	Sessoes    aplicacao.Sessoes
	Limitador  aplicacao.LimitadorTaxa
	Mensageiro aplicacao.Mensageiro
	Agora      aplicacao.Relogio
	URLBase    string // vem da configuração, nunca do cabeçalho Host
}

// SolicitarLink envia o link de acesso. O cadastro é fechado (contas criadas
// pelo administrador): e-mail sem conta não recebe nada, mas a resposta é a
// mesma, para não revelar quem é cliente.
func (s *Servico) SolicitarLink(ctx context.Context, email, ip string) error {
	email, err := advogado.NormalizarEmail(email)
	if err != nil {
		return err
	}
	for _, limite := range []struct {
		chave  string
		maximo int
		janela time.Duration
	}{
		{"link:email:" + email, limiteLinksPorEmail, janelaPorEmail},
		{"link:ip:" + ip, limiteLinksPorIP, janelaPorIP},
	} {
		ok, err := s.Limitador.Permitir(ctx, limite.chave, limite.maximo, limite.janela)
		if err != nil {
			return fmt.Errorf("limitador: %w", err)
		}
		if !ok {
			return ErrMuitasTentativas
		}
	}

	if _, err := s.Advogados.BuscarPorEmail(ctx, email); errors.Is(err, aplicacao.ErrNaoEncontrado) {
		return nil
	} else if err != nil {
		return fmt.Errorf("buscar advogado: %w", err)
	}

	token := aplicacao.NovoSegredo()
	if err := s.Tokens.Guardar(ctx, aplicacao.HashSegredo(token), email, s.Agora().Add(ValidadeLink)); err != nil {
		return fmt.Errorf("guardar token: %w", err)
	}
	link := s.URLBase + "/entrar/confirmar?token=" + url.QueryEscape(token)
	return s.Mensageiro.Enviar(ctx, mensagemDeLink(email, link))
}

// ConfirmarLink consome o token (uso único) e abre uma sessão.
func (s *Servico) ConfirmarLink(ctx context.Context, token string) (sessao string, adv advogado.Advogado, err error) {
	if !aplicacao.SegredoBemFormado(token) {
		return "", advogado.Advogado{}, ErrLinkInvalido
	}
	email, expiraEm, err := s.Tokens.Consumir(ctx, aplicacao.HashSegredo(token))
	if errors.Is(err, aplicacao.ErrNaoEncontrado) {
		return "", advogado.Advogado{}, ErrLinkInvalido
	}
	if err != nil {
		return "", advogado.Advogado{}, fmt.Errorf("consumir token: %w", err)
	}
	if !s.Agora().Before(expiraEm) {
		return "", advogado.Advogado{}, ErrLinkInvalido
	}

	adv, err = s.Advogados.BuscarPorEmail(ctx, email)
	if errors.Is(err, aplicacao.ErrNaoEncontrado) { // conta removida depois do pedido do link
		return "", advogado.Advogado{}, ErrLinkInvalido
	}
	if err != nil {
		return "", advogado.Advogado{}, err
	}
	sessao = aplicacao.NovoSegredo()
	if err := s.Sessoes.Criar(ctx, aplicacao.HashSegredo(sessao), adv.ID, s.Agora().Add(ValidadeSessao)); err != nil {
		return "", advogado.Advogado{}, fmt.Errorf("criar sessão: %w", err)
	}
	return sessao, adv, nil
}

// Autenticar devolve o advogado dono da sessão.
func (s *Servico) Autenticar(ctx context.Context, sessao string) (advogado.Advogado, error) {
	if !aplicacao.SegredoBemFormado(sessao) {
		return advogado.Advogado{}, ErrSessaoInvalida
	}
	hash := aplicacao.HashSegredo(sessao)
	id, expiraEm, err := s.Sessoes.Buscar(ctx, hash)
	if errors.Is(err, aplicacao.ErrNaoEncontrado) {
		return advogado.Advogado{}, ErrSessaoInvalida
	}
	if err != nil {
		return advogado.Advogado{}, fmt.Errorf("buscar sessão: %w", err)
	}
	if !s.Agora().Before(expiraEm) {
		_ = s.Sessoes.Apagar(ctx, hash)
		return advogado.Advogado{}, ErrSessaoInvalida
	}
	adv, err := s.Advogados.BuscarPorID(ctx, id)
	if errors.Is(err, aplicacao.ErrNaoEncontrado) {
		return advogado.Advogado{}, ErrSessaoInvalida
	}
	return adv, err
}

// Encerrar apaga a sessão (logout).
func (s *Servico) Encerrar(ctx context.Context, sessao string) error {
	if !aplicacao.SegredoBemFormado(sessao) {
		return nil
	}
	return s.Sessoes.Apagar(ctx, aplicacao.HashSegredo(sessao))
}

func mensagemDeLink(email, link string) aplicacao.Mensagem {
	return aplicacao.Mensagem{
		Para:    email,
		Assunto: "Seu link de acesso ao Atesta",
		Texto: "Olá!\n\nUse o link abaixo para entrar no Atesta. Ele vale por 15 minutos e só pode ser usado uma vez.\n\n" +
			link + "\n\nSe você não pediu este acesso, ignore este e-mail.\n",
	}
}
