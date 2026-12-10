package emissao_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/fndribeiro/atesta/internal/aplicacao"
	"github.com/fndribeiro/atesta/internal/aplicacao/emissao"
	"github.com/fndribeiro/atesta/internal/aplicacao/testes"
	"github.com/fndribeiro/atesta/internal/dominio/advogado"
	"github.com/fndribeiro/atesta/internal/dominio/documento"
	"github.com/fndribeiro/atesta/internal/infra/memoria"
)

const cpf = "529.982.247-25"

type ambiente struct {
	servico *emissao.Servico
	banco   *memoria.Banco
	caixa   *memoria.Caixa
	fila    *memoria.Fila
	adv     advogado.Advogado
}

func novoAmbiente(t *testing.T, conectores ...aplicacao.Conector) *ambiente {
	t.Helper()
	agora := func() time.Time { return time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC) }
	banco := memoria.NovoBanco(agora)
	cat := aplicacao.NovoCatalogo(conectores...)
	adv, err := advogado.Novo("adv1", "ana@adv.br", cat.Codigos(), agora())
	if err != nil {
		t.Fatal(err)
	}
	if err := banco.Criar(context.Background(), adv); err != nil {
		t.Fatal(err)
	}
	a := &ambiente{banco: banco, caixa: &memoria.Caixa{}, fila: &memoria.Fila{}, adv: adv}
	a.servico = &emissao.Servico{
		Catalogo:      cat,
		Pedidos:       banco.Pedidos(),
		Advogados:     banco,
		Armazenamento: banco.Arquivos(),
		Fila:          a.fila,
		Mensageiro:    a.caixa,
		Limitador:     banco,
		Agora:         agora,
		NovoID:        aplicacao.NovoID,
		Log:           slog.New(slog.NewTextHandler(io.Discard, nil)),
		Tentativas:    3,
		Espera:        time.Millisecond,
	}
	return a
}

func (a *ambiente) solicitarEProcessar(t *testing.T, respostas map[string]aplicacao.RespostaDesafio) string {
	t.Helper()
	ctx := context.Background()
	p, err := a.servico.Solicitar(ctx, a.adv, emissao.Entrada{Documento: cpf, Respostas: respostas})
	if err != nil {
		t.Fatalf("Solicitar: %v", err)
	}
	if err := a.servico.Processar(ctx, p.ID); err != nil {
		t.Fatalf("Processar: %v", err)
	}
	return p.ID
}

func TestFluxoFeliz_UmEmailComTodasAsCertidoesEArquivosApagados(t *testing.T) {
	tst := &testes.ConectorFalso{Cod: "tst", ComDesafio: true}
	trt := &testes.ConectorFalso{Cod: "trt"}
	a := novoAmbiente(t, tst, trt)

	a.solicitarEProcessar(t, map[string]aplicacao.RespostaDesafio{"tst": {Token: "tok", Resposta: "rb8b7v"}})

	msgs := a.caixa.Todas()
	if len(msgs) != 1 {
		t.Fatalf("e-mails = %d; esperado 1 consolidado", len(msgs))
	}
	m := msgs[0]
	if m.Para != "ana@adv.br" || len(m.Anexos) != 2 {
		t.Errorf("e-mail para %q com %d anexos; esperado ana@adv.br com 2", m.Para, len(m.Anexos))
	}
	if strings.Contains(m.Assunto, "52998224725") || strings.Contains(m.Assunto, cpf) {
		t.Errorf("assunto expõe o CPF completo: %q", m.Assunto)
	}
	if r := tst.Respostas(); len(r) != 1 || r[0].Resposta != "rb8b7v" {
		t.Errorf("captcha não chegou ao conector: %+v", r)
	}
	if n := a.banco.QuantidadeArquivos(); n != 0 {
		t.Errorf("restaram %d arquivos depois do envio (LGPD: devem ser apagados)", n)
	}
}

// Risco: captcha errado gerar pedido "meio emitido" ou e-mail incompleto.
func TestCaptchaErrado_NadaEGravadoENadaVaiParaAFila(t *testing.T) {
	tst := &testes.ConectorFalso{Cod: "tst", ComDesafio: true, Erros: []error{aplicacao.ErrDesafioInvalido}}
	a := novoAmbiente(t, tst, &testes.ConectorFalso{Cod: "trt"})

	respostas := map[string]aplicacao.RespostaDesafio{"tst": {Token: "tok", Resposta: "errado"}}
	_, err := a.servico.Solicitar(context.Background(), a.adv, emissao.Entrada{Documento: cpf, Respostas: respostas})
	var errDesafio *emissao.ErroDesafio
	if !errors.As(err, &errDesafio) || errDesafio.Conector != "tst" || !errors.Is(err, aplicacao.ErrDesafioInvalido) {
		t.Fatalf("erro = %v; esperado ErroDesafio do tst", err)
	}
	if len(a.fila.Publicados) != 0 || a.banco.QuantidadeArquivos() != 0 {
		t.Error("captcha errado não pode publicar pedido nem guardar arquivos")
	}
	pedidos, _ := a.servico.Listar(context.Background(), a.adv, 10)
	if len(pedidos) != 0 {
		t.Errorf("pedidos gravados = %d; esperado 0", len(pedidos))
	}
}

func TestDocumentoInvalido(t *testing.T) {
	a := novoAmbiente(t, &testes.ConectorFalso{Cod: "trt"})
	_, err := a.servico.Solicitar(context.Background(), a.adv, emissao.Entrada{Documento: "123"})
	if !errors.Is(err, documento.ErrInvalido) {
		t.Errorf("erro = %v; esperado documento.ErrInvalido", err)
	}
}

// Risco: uma falha num portal impedir a entrega das certidões dos outros.
func TestFalhaParcial_EmailSaiEListaAFalha(t *testing.T) {
	recusa := fmt.Errorf("%w: O CNPJ / CPF informado é inválido.", aplicacao.ErrDadosRecusados)
	a := novoAmbiente(t,
		&testes.ConectorFalso{Cod: "ok"},
		&testes.ConectorFalso{Cod: "recusa", Erros: []error{recusa}},
		&testes.ConectorFalso{Cod: "bug", Erros: []error{errors.New("nil pointer em tst.go:42")}},
	)
	a.solicitarEProcessar(t, nil)

	m := a.caixa.Todas()[0]
	if len(m.Anexos) != 1 {
		t.Errorf("anexos = %d; esperado 1", len(m.Anexos))
	}
	if !strings.Contains(m.Texto, "O CNPJ / CPF informado é inválido.") {
		t.Error("e-mail deve trazer o motivo dado pelo portal")
	}
	if strings.Contains(m.Texto, "tst.go:42") {
		t.Error("e-mail não pode expor detalhes internos de erros inesperados")
	}
	if !strings.Contains(m.Assunto, "2 falha(s)") {
		t.Errorf("assunto deve resumir as falhas: %q", m.Assunto)
	}
}

func TestPortalInstavel_TentaDeNovo(t *testing.T) {
	instavel := &testes.ConectorFalso{Cod: "trt", Erros: []error{aplicacao.ErrPortalIndisponivel, aplicacao.ErrPortalIndisponivel}}
	a := novoAmbiente(t, instavel)
	a.solicitarEProcessar(t, nil)

	if instavel.Chamadas() != 3 {
		t.Errorf("chamadas = %d; esperado 3 (2 falhas + sucesso)", instavel.Chamadas())
	}
	if len(a.caixa.Todas()[0].Anexos) != 1 {
		t.Error("certidão emitida na 3ª tentativa deveria estar anexada")
	}
}

func TestPortalForaDoAr_DesisteDepoisDasTentativas(t *testing.T) {
	fora := &testes.ConectorFalso{Cod: "trt", Erros: []error{aplicacao.ErrPortalIndisponivel, aplicacao.ErrPortalIndisponivel, aplicacao.ErrPortalIndisponivel}}
	a := novoAmbiente(t, fora)
	a.solicitarEProcessar(t, nil)

	if fora.Chamadas() != 3 {
		t.Errorf("chamadas = %d; esperado 3", fora.Chamadas())
	}
	if !strings.Contains(a.caixa.Todas()[0].Texto, "indisponível") {
		t.Error("e-mail deveria explicar que o portal estava indisponível")
	}
}

// Risco: o SQS entrega a mesma mensagem duas vezes.
func TestProcessar_Idempotente(t *testing.T) {
	trt := &testes.ConectorFalso{Cod: "trt"}
	a := novoAmbiente(t, trt)
	id := a.solicitarEProcessar(t, nil)

	if err := a.servico.Processar(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	if len(a.caixa.Todas()) != 1 || trt.Chamadas() != 1 {
		t.Errorf("reprocessar gerou %d e-mails e %d emissões; esperado 1 e 1", len(a.caixa.Todas()), trt.Chamadas())
	}
}

// Risco: falha no envio perder as certidões já emitidas.
func TestFalhaNoEnvio_MantemArquivosParaNovaTentativa(t *testing.T) {
	trt := &testes.ConectorFalso{Cod: "trt"}
	a := novoAmbiente(t, trt)
	a.caixa.Falha = errors.New("SES fora do ar")
	ctx := context.Background()

	p, err := a.servico.Solicitar(ctx, a.adv, emissao.Entrada{Documento: cpf})
	if err != nil {
		t.Fatal(err)
	}
	if err := a.servico.Processar(ctx, p.ID); err == nil {
		t.Fatal("Processar deveria devolver erro para a fila tentar de novo")
	}
	if a.banco.QuantidadeArquivos() != 1 {
		t.Fatal("certidão deve continuar guardada até o envio dar certo")
	}

	a.caixa.Falha = nil
	if err := a.servico.Processar(ctx, p.ID); err != nil {
		t.Fatal(err)
	}
	if len(a.caixa.Todas()) != 1 || trt.Chamadas() != 1 {
		t.Errorf("nova tentativa: %d e-mails, %d emissões; esperado 1 e 1 (sem reemitir)", len(a.caixa.Todas()), trt.Chamadas())
	}
}

// Risco: anexos acima do limite do SES fazerem o e-mail inteiro ser recusado.
func TestAnexosGrandes_DivididosEmVariosEmails(t *testing.T) {
	grande := make([]byte, emissao.LimiteAnexosPorEmail/2+1)
	a := novoAmbiente(t,
		&testes.ConectorFalso{Cod: "a", Conteudo: grande},
		&testes.ConectorFalso{Cod: "b", Conteudo: grande},
		&testes.ConectorFalso{Cod: "c", Conteudo: []byte("%PDF pequeno")},
	)
	a.solicitarEProcessar(t, nil)

	msgs := a.caixa.Todas()
	total := 0
	for _, m := range msgs {
		tamanho := 0
		for _, anexo := range m.Anexos {
			tamanho += len(anexo.Conteudo)
		}
		if tamanho > emissao.LimiteAnexosPorEmail {
			t.Errorf("e-mail com %d bytes de anexos passa do limite", tamanho)
		}
		total += len(m.Anexos)
	}
	if len(msgs) != 2 || total != 3 {
		t.Errorf("e-mails = %d, anexos = %d; esperado 2 e 3", len(msgs), total)
	}
	if !strings.Contains(msgs[0].Assunto, "parte 1 de 2") {
		t.Errorf("assunto deveria indicar a parte: %q", msgs[0].Assunto)
	}
}

// Risco: IDOR. Pedido (e CPF) de um advogado visível para outro.
func TestBuscar_SoODono(t *testing.T) {
	a := novoAmbiente(t, &testes.ConectorFalso{Cod: "trt"})
	id := a.solicitarEProcessar(t, nil)

	outro := advogado.Advogado{ID: "adv2"}
	if _, err := a.servico.Buscar(context.Background(), outro, id); !errors.Is(err, aplicacao.ErrNaoEncontrado) {
		t.Errorf("outro advogado: erro = %v; esperado ErrNaoEncontrado", err)
	}
	if _, err := a.servico.Buscar(context.Background(), a.adv, id); err != nil {
		t.Errorf("dono: erro = %v", err)
	}
}

func TestSemConectoresAtivos(t *testing.T) {
	a := novoAmbiente(t, &testes.ConectorFalso{Cod: "trt"})
	a.adv.ConectoresAtivos = nil
	_, err := a.servico.Solicitar(context.Background(), a.adv, emissao.Entrada{Documento: cpf})
	if !errors.Is(err, emissao.ErrSemConectoresAtivos) {
		t.Errorf("erro = %v; esperado ErrSemConectoresAtivos", err)
	}
}

// Risco: portal com captcha fora do ar bloquear a emissão dos demais.
func TestCaptchaQueNaoCarregou_ViraFalhaENaoBloqueia(t *testing.T) {
	tst := &testes.ConectorFalso{Cod: "tst", ComDesafio: true}
	a := novoAmbiente(t, tst, &testes.ConectorFalso{Cod: "trt"})
	a.solicitarEProcessar(t, nil) // sem resposta para o tst

	m := a.caixa.Todas()[0]
	if tst.Chamadas() != 0 || len(m.Anexos) != 1 || !strings.Contains(m.Texto, "captcha não carregou") {
		t.Errorf("chamadas tst = %d, anexos = %d, texto = %q", tst.Chamadas(), len(m.Anexos), m.Texto)
	}
}

// Risco: uma conta em loop fazer o portal bloquear o IP do Atesta (que é de
// todos os clientes).
func TestLimiteDeConsultasAosPortais(t *testing.T) {
	tst := &testes.ConectorFalso{Cod: "tst", ComDesafio: true}
	a := novoAmbiente(t, tst)
	var logs bytes.Buffer
	a.servico.Log = slog.New(slog.NewJSONHandler(&logs, nil))
	ctx := context.Background()
	for range emissao.LimiteChamadasPortais {
		if _, err := a.servico.NovoDesafio(ctx, a.adv, "tst"); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := a.servico.NovoDesafio(ctx, a.adv, "tst"); !errors.Is(err, emissao.ErrMuitasChamadas) {
		t.Errorf("NovoDesafio além do limite: erro = %v", err)
	}
	if p := a.servico.Preparar(ctx, a.adv); !p.Limitado || len(p.Desafios) != 0 {
		t.Errorf("Preparar além do limite deveria vir limitado e sem captcha: %+v", p)
	}
	respostas := map[string]aplicacao.RespostaDesafio{"tst": {Token: "t", Resposta: "r"}}
	if _, err := a.servico.Solicitar(ctx, a.adv, emissao.Entrada{Documento: cpf, Respostas: respostas}); !errors.Is(err, emissao.ErrMuitasChamadas) {
		t.Errorf("Solicitar além do limite: erro = %v", err)
	}
	if tst.Chamadas() != 0 {
		t.Error("portal não pode ser chamado depois do limite")
	}
	// O alarme de produção filtra por este campo (infra/prod/observabilidade.tf).
	if !strings.Contains(logs.String(), `"evento":"limite_portais"`) {
		t.Error("bloqueio pelo limite precisa gerar o log que alimenta a métrica LimitePortaisAtingido")
	}
}
