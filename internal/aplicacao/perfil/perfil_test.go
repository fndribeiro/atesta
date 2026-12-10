package perfil_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/gatolegal/atesta/internal/aplicacao"
	"github.com/gatolegal/atesta/internal/aplicacao/perfil"
	"github.com/gatolegal/atesta/internal/aplicacao/testes"
	"github.com/gatolegal/atesta/internal/dominio/advogado"
	"github.com/gatolegal/atesta/internal/infra/memoria"
)

// Risco: código de conector forjado no formulário ser gravado no perfil.
func TestConfigurarConectores(t *testing.T) {
	ctx := context.Background()
	banco := memoria.NovoBanco(time.Now)
	adv, _ := advogado.Novo("adv1", "ana@adv.br", nil, time.Now())
	_ = banco.Criar(ctx, adv)
	s := &perfil.Servico{Advogados: banco, Catalogo: aplicacao.NovoCatalogo(&testes.ConectorFalso{Cod: "tst"})}

	if _, err := s.ConfigurarConectores(ctx, adv, []string{"tst", "../../etc"}); !errors.Is(err, perfil.ErrConectorInexistente) {
		t.Errorf("erro = %v; esperado ErrConectorInexistente", err)
	}
	if _, err := s.ConfigurarConectores(ctx, adv, []string{"tst"}); err != nil {
		t.Fatal(err)
	}
	gravado, _ := banco.BuscarPorID(ctx, "adv1")
	if len(gravado.ConectoresAtivos) != 1 {
		t.Errorf("ConectoresAtivos = %v", gravado.ConectoresAtivos)
	}
}

// Risco: cadastro duplicado, ou conta emitindo em portal que o advogado não
// escolheu (a conta nasce sem conectores; o guia de primeiro acesso ativa).
func TestCadastrar(t *testing.T) {
	ctx := context.Background()
	banco := memoria.NovoBanco(time.Now)
	s := &perfil.Servico{Advogados: banco, Catalogo: aplicacao.NovoCatalogo(&testes.ConectorFalso{Cod: "tst"}), Agora: time.Now, NovoID: aplicacao.NovoID}

	adv, err := s.Cadastrar(ctx, "Ana@Adv.br")
	if err != nil || adv.Email != "ana@adv.br" || len(adv.ConectoresAtivos) != 0 {
		t.Fatalf("Cadastrar = %+v, %v", adv, err)
	}
	if _, err := s.Cadastrar(ctx, "ana@adv.br"); !errors.Is(err, perfil.ErrJaCadastrado) {
		t.Errorf("segundo cadastro: erro = %v; esperado ErrJaCadastrado", err)
	}
	if _, err := s.Cadastrar(ctx, "não é e-mail"); !errors.Is(err, advogado.ErrEmailInvalido) {
		t.Errorf("e-mail inválido: erro = %v", err)
	}
}
