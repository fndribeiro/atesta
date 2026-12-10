package pedido_test

import (
	"errors"
	"testing"
	"time"

	"github.com/fndribeiro/atesta/internal/dominio/consultado"
	"github.com/fndribeiro/atesta/internal/dominio/pedido"
)

var agora = time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)

func novoPedido(t *testing.T, conectores ...string) *pedido.Pedido {
	t.Helper()
	c, err := consultado.Novo("529.982.247-25")
	if err != nil {
		t.Fatal(err)
	}
	p, err := pedido.Novo("p1", "adv1", c, conectores, agora)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestNovo_ExigeConectoresDistintos(t *testing.T) {
	c, _ := consultado.Novo("529.982.247-25")
	if _, err := pedido.Novo("p1", "adv1", c, nil, agora); !errors.Is(err, pedido.ErrSemConectores) {
		t.Errorf("sem conectores: erro = %v; esperado ErrSemConectores", err)
	}
	p, err := pedido.Novo("p1", "adv1", c, []string{"a", "a", "b"}, agora)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Emissoes) != 2 {
		t.Errorf("Emissoes = %d; esperado 2 (sem duplicar o mesmo portal)", len(p.Emissoes))
	}
}

// Risco: certidão emitida duas vezes, falha sobrescrevendo sucesso, ou
// e-mail enviado antes de todos os portais responderem.
func TestCicloDeVida(t *testing.T) {
	p := novoPedido(t, "a", "b")

	if p.Concluido() {
		t.Fatal("pedido recém-criado não pode estar concluído")
	}
	if err := p.MarcarEnviado(agora); !errors.Is(err, pedido.ErrNaoConcluido) {
		t.Errorf("enviar antes de concluir: erro = %v; esperado ErrNaoConcluido", err)
	}

	if err := p.RegistrarEmissao("a", "arquivos/p1/a.pdf"); err != nil {
		t.Fatal(err)
	}
	if err := p.RegistrarFalha("a", "portal fora do ar"); !errors.Is(err, pedido.ErrEmissaoEncerrada) {
		t.Errorf("falha depois de emitida: erro = %v; esperado ErrEmissaoEncerrada", err)
	}
	if err := p.RegistrarEmissao("x", "k"); !errors.Is(err, pedido.ErrConectorDesconhecido) {
		t.Errorf("conector fora do pedido: erro = %v; esperado ErrConectorDesconhecido", err)
	}

	if err := p.RegistrarFalha("b", "CPF recusado"); err != nil {
		t.Fatal(err)
	}
	if !p.Concluido() {
		t.Fatal("todas as emissões encerradas: pedido deveria estar concluído")
	}
	if got := p.Pendentes(); len(got) != 0 {
		t.Errorf("Pendentes = %v; esperado vazio", got)
	}
	if err := p.MarcarEnviado(agora); err != nil {
		t.Fatal(err)
	}
	if err := p.MarcarEnviado(agora); !errors.Is(err, pedido.ErrJaEnviado) {
		t.Errorf("enviar duas vezes: erro = %v; esperado ErrJaEnviado", err)
	}
}

func TestPendentes_SoOsQueFaltam(t *testing.T) {
	p := novoPedido(t, "a", "b", "c")
	_ = p.RegistrarEmissao("b", "k")
	got := p.Pendentes()
	if len(got) != 2 || got[0] != "a" || got[1] != "c" {
		t.Errorf("Pendentes = %v; esperado [a c]", got)
	}
}

// Risco: IDOR. Um advogado não pode ver o pedido (e o CPF) de outro.
func TestPertenceA(t *testing.T) {
	p := novoPedido(t, "a")
	if !p.PertenceA("adv1") || p.PertenceA("adv2") || p.PertenceA("") {
		t.Error("PertenceA deve aceitar só o dono do pedido")
	}
}
