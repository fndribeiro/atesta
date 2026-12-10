// Package perfil cuida das preferências do advogado (conectores ativos).
package perfil

import (
	"context"
	"errors"

	"github.com/fndribeiro/atesta/internal/aplicacao"
	"github.com/fndribeiro/atesta/internal/dominio/advogado"
)

var (
	ErrConectorInexistente = errors.New("conector inexistente")
	ErrJaCadastrado        = errors.New("e-mail já cadastrado")
)

// Servico cadastra e configura o perfil do advogado.
type Servico struct {
	Advogados aplicacao.RepositorioAdvogados
	Catalogo  *aplicacao.Catalogo
	Agora     aplicacao.Relogio
	NovoID    aplicacao.GeradorID
}

// Cadastrar cria a conta (cadastro fechado: só o administrador chama, via
// cmd/cadastrar). A conta nasce sem conectores: no primeiro acesso, o guia
// leva o advogado a escolher os portais (cada um tem exigências próprias).
func (s *Servico) Cadastrar(ctx context.Context, email string) (advogado.Advogado, error) {
	adv, err := advogado.Novo(s.NovoID(), email, nil, s.Agora())
	if err != nil {
		return advogado.Advogado{}, err
	}
	err = s.Advogados.Criar(ctx, adv)
	if errors.Is(err, aplicacao.ErrConflitoDeVersao) {
		return advogado.Advogado{}, ErrJaCadastrado
	}
	return adv, err
}

// ConfigurarConectores grava a seleção, recusando códigos fora do catálogo.
func (s *Servico) ConfigurarConectores(ctx context.Context, adv advogado.Advogado, codigos []string) (advogado.Advogado, error) {
	for _, codigo := range codigos {
		if _, ok := s.Catalogo.Buscar(codigo); !ok {
			return adv, ErrConectorInexistente
		}
	}
	adv.DefinirConectores(codigos)
	return adv, s.Advogados.Atualizar(ctx, adv)
}
