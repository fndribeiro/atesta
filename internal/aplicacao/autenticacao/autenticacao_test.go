package autenticacao_test

import (
	"context"
	"errors"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/fndribeiro/atesta/internal/aplicacao"
	"github.com/fndribeiro/atesta/internal/aplicacao/autenticacao"
	"github.com/fndribeiro/atesta/internal/dominio/advogado"
	"github.com/fndribeiro/atesta/internal/infra/memoria"
)

type ambiente struct {
	servico *autenticacao.Servico
	caixa   *memoria.Caixa
	banco   *memoria.Banco
	agora   *time.Time
}

func novoAmbiente() *ambiente {
	agora := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	relogio := func() time.Time { return agora }
	banco := memoria.NovoBanco(relogio)
	caixa := &memoria.Caixa{}
	a := &ambiente{banco: banco, caixa: caixa, agora: &agora}
	a.servico = &autenticacao.Servico{
		Advogados:  banco,
		Tokens:     banco.Tokens(),
		Sessoes:    banco.Sessoes(),
		Limitador:  banco,
		Mensageiro: caixa,
		Agora:      func() time.Time { return *a.agora },
		URLBase:    "https://atesta.app",
	}
	banco.Agora = a.servico.Agora
	// Cadastro é fechado: a conta existe antes do primeiro login.
	adv, _ := advogado.Novo("adv1", "ana@adv.br", []string{"tst-cndt"}, agora)
	_ = banco.Criar(context.Background(), adv)
	return a
}

var regexToken = regexp.MustCompile(`token=([^\s]+)`)

func (a *ambiente) tokenDoUltimoEmail(t *testing.T) string {
	t.Helper()
	msgs := a.caixa.Todas()
	if len(msgs) == 0 {
		t.Fatal("nenhum e-mail enviado")
	}
	m := regexToken.FindStringSubmatch(msgs[len(msgs)-1].Texto)
	if m == nil {
		t.Fatal("e-mail sem link")
	}
	token, err := url.QueryUnescape(m[1])
	if err != nil {
		t.Fatal(err)
	}
	return token
}

func TestFluxoCompleto_ContaCadastradaAbreSessao(t *testing.T) {
	a := novoAmbiente()
	ctx := context.Background()

	if err := a.servico.SolicitarLink(ctx, "Ana@Adv.br", "1.1.1.1"); err != nil {
		t.Fatal(err)
	}
	msg := a.caixa.Todas()[0]
	if msg.Para != "ana@adv.br" || !strings.Contains(msg.Texto, "https://atesta.app/entrar/confirmar?token=") {
		t.Fatalf("e-mail inesperado: %+v", msg)
	}

	sessao, adv, err := a.servico.ConfirmarLink(ctx, a.tokenDoUltimoEmail(t))
	if err != nil {
		t.Fatal(err)
	}
	if adv.ID != "adv1" {
		t.Errorf("sessão aberta para a conta errada: %+v", adv)
	}
	got, err := a.servico.Autenticar(ctx, sessao)
	if err != nil || got.ID != adv.ID {
		t.Fatalf("Autenticar = %+v, %v", got, err)
	}

	if err := a.servico.Encerrar(ctx, sessao); err != nil {
		t.Fatal(err)
	}
	if _, err := a.servico.Autenticar(ctx, sessao); !errors.Is(err, autenticacao.ErrSessaoInvalida) {
		t.Errorf("sessão encerrada ainda autentica: %v", err)
	}
}

// Risco: link interceptado ou reenviado dá acesso a terceiros.
func TestLink_UsoUnico(t *testing.T) {
	a := novoAmbiente()
	ctx := context.Background()
	_ = a.servico.SolicitarLink(ctx, "ana@adv.br", "ip")
	token := a.tokenDoUltimoEmail(t)

	if _, _, err := a.servico.ConfirmarLink(ctx, token); err != nil {
		t.Fatal(err)
	}
	if _, _, err := a.servico.ConfirmarLink(ctx, token); !errors.Is(err, autenticacao.ErrLinkInvalido) {
		t.Errorf("segundo uso do link: erro = %v; esperado ErrLinkInvalido", err)
	}
}

func TestLink_Expira(t *testing.T) {
	a := novoAmbiente()
	ctx := context.Background()
	_ = a.servico.SolicitarLink(ctx, "ana@adv.br", "ip")
	token := a.tokenDoUltimoEmail(t)

	*a.agora = a.agora.Add(autenticacao.ValidadeLink)
	if _, _, err := a.servico.ConfirmarLink(ctx, token); !errors.Is(err, autenticacao.ErrLinkInvalido) {
		t.Errorf("link expirado: erro = %v; esperado ErrLinkInvalido", err)
	}
}

func TestSessao_Expira(t *testing.T) {
	a := novoAmbiente()
	ctx := context.Background()
	_ = a.servico.SolicitarLink(ctx, "ana@adv.br", "ip")
	sessao, _, _ := a.servico.ConfirmarLink(ctx, a.tokenDoUltimoEmail(t))

	*a.agora = a.agora.Add(autenticacao.ValidadeSessao)
	if _, err := a.servico.Autenticar(ctx, sessao); !errors.Is(err, autenticacao.ErrSessaoInvalida) {
		t.Errorf("sessão expirada: erro = %v; esperado ErrSessaoInvalida", err)
	}
}

func TestTokensForjados_SaoRecusadosSemConsultarOBanco(t *testing.T) {
	a := novoAmbiente()
	ctx := context.Background()
	for _, token := range []string{"", "abc", strings.Repeat("A", 43), strings.Repeat("A", 500), "' OR 1=1 --"} {
		if _, _, err := a.servico.ConfirmarLink(ctx, token); !errors.Is(err, autenticacao.ErrLinkInvalido) {
			t.Errorf("ConfirmarLink(%q) = %v", token, err)
		}
		if _, err := a.servico.Autenticar(ctx, token); !errors.Is(err, autenticacao.ErrSessaoInvalida) {
			t.Errorf("Autenticar(%q) = %v", token, err)
		}
	}
}

// Risco: o Atesta vira ferramenta de spam (e-mail bombing) e queima a
// reputação do remetente no SES.
func TestLimiteDeLinksPorEmail(t *testing.T) {
	a := novoAmbiente()
	ctx := context.Background()
	for i := range 3 {
		if err := a.servico.SolicitarLink(ctx, "ana@adv.br", "ip"); err != nil {
			t.Fatalf("pedido %d: %v", i+1, err)
		}
	}
	if err := a.servico.SolicitarLink(ctx, "ana@adv.br", "outro-ip"); !errors.Is(err, autenticacao.ErrMuitasTentativas) {
		t.Errorf("4º link em 15 min: erro = %v; esperado ErrMuitasTentativas", err)
	}
	if got := len(a.caixa.Todas()); got != 3 {
		t.Errorf("e-mails enviados = %d; esperado 3", got)
	}

	*a.agora = a.agora.Add(16 * time.Minute)
	if err := a.servico.SolicitarLink(ctx, "ana@adv.br", "ip"); err != nil {
		t.Errorf("depois da janela deveria liberar: %v", err)
	}
}

// Risco: cadastro fechado vazar (estranho entra) ou revelar quem é cliente.
func TestCadastroFechado_EmailSemContaNaoRecebeLink(t *testing.T) {
	a := novoAmbiente()
	ctx := context.Background()
	if err := a.servico.SolicitarLink(ctx, "estranho@x.com.br", "ip"); err != nil {
		t.Errorf("resposta deve ser igual à de quem tem conta; erro = %v", err)
	}
	if n := len(a.caixa.Todas()); n != 0 {
		t.Errorf("e-mails enviados a quem não tem conta = %d; esperado 0", n)
	}
	if _, err := a.banco.BuscarPorEmail(ctx, "estranho@x.com.br"); !errors.Is(err, aplicacao.ErrNaoEncontrado) {
		t.Error("nenhuma conta pode ser criada pelo login")
	}
}
