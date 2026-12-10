package tst_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/fndribeiro/atesta/internal/aplicacao"
	"github.com/fndribeiro/atesta/internal/conectores/tst"
	"github.com/fndribeiro/atesta/internal/dominio/consultado"
)

// Os fixtures em testdata/ são respostas reais do portal gravadas em
// 12/2026 (o áudio foi truncado para manter o arquivo pequeno).

// Instante 60 s antes da expiração gravada no token do fixture.
var agoraFixture = time.UnixMilli(1796911560211 - 60_000)

func fixture(t *testing.T, nome string) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/" + nome)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func novoPortal(t *testing.T, captcha, certidao http.HandlerFunc) *tst.Conector {
	t.Helper()
	mux := http.NewServeMux()
	if captcha != nil {
		mux.HandleFunc("GET /api/captcha", captcha)
	}
	if certidao != nil {
		mux.HandleFunc("POST /api/certidao", certidao)
	}
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return tst.Novo(srv.Client(), srv.URL, func() time.Time { return agoraFixture })
}

func responder(status int, tipo string, corpo []byte) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", tipo)
		w.WriteHeader(status)
		_, _ = w.Write(corpo)
	}
}

func cnpj(t *testing.T) consultado.Consultado {
	t.Helper()
	c, err := consultado.Novo("12abc34501de35")
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestNovoDesafio_LeCaptchaRealEExpiracaoDoToken(t *testing.T) {
	c := novoPortal(t, responder(200, "application/json;charset=UTF-8", fixture(t, "captcha.json")), nil)

	d, err := c.NovoDesafio(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(d.Token, "MTc5NjkxMTU2MDIxMQ.") || d.TipoImagem != "image/jpeg" || len(d.Audio) == 0 {
		t.Errorf("desafio incompleto: token=%q tipo=%q audio=%d", d.Token, d.TipoImagem, len(d.Audio))
	}
	if string(d.Imagem[:2]) != "\xff\xd8" {
		t.Error("imagem não é JPEG")
	}
	if got := d.ExpiraEm.Sub(agoraFixture); got != 60*time.Second {
		t.Errorf("validade = %v; esperado 60s lidos do token", got)
	}
}

func TestNovoDesafio_PortalForaDoAr(t *testing.T) {
	casos := map[string]http.HandlerFunc{
		"503":                 responder(503, "text/html", []byte("<html>manutenção</html>")),
		"HTML em vez de JSON": responder(200, "text/html", []byte("<html>")),
		"JSON sem imagem":     responder(200, "application/json", []byte(`{"token":"x"}`)),
	}
	for nome, h := range casos {
		t.Run(nome, func(t *testing.T) {
			_, err := novoPortal(t, h, nil).NovoDesafio(context.Background())
			if !errors.Is(err, aplicacao.ErrPortalIndisponivel) {
				t.Errorf("erro = %v; esperado ErrPortalIndisponivel", err)
			}
		})
	}
}

func TestEmitir_EnviaOQueOPortalEsperaERecebePDF(t *testing.T) {
	var recebido map[string]any
	c := novoPortal(t, nil, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Content-Type") != "application/json" {
			t.Errorf("Content-Type = %q", r.Header.Get("Content-Type"))
		}
		_ = json.NewDecoder(r.Body).Decode(&recebido)
		w.Header().Set("Content-Type", "application/pdf")
		w.Header().Set("Content-Disposition", "attachment; filename=certidao.pdf")
		_, _ = io.WriteString(w, "%PDF-1.4\n...certidão...")
	})

	cert, err := c.Emitir(context.Background(), cnpj(t), aplicacao.RespostaDesafio{Token: "tok", Resposta: " rb8b7v "})
	if err != nil {
		t.Fatal(err)
	}
	esperado := map[string]any{"cpfCnpj": "12.ABC.345/01DE-35", "tokenDesafio": "tok", "resposta": "rb8b7v", "email": nil}
	for k, v := range esperado {
		if recebido[k] != v {
			t.Errorf("campo %s = %v; esperado %v", k, recebido[k], v)
		}
	}
	if cert.Conector != tst.CodigoConector || !strings.HasPrefix(string(cert.Conteudo), "%PDF-") {
		t.Errorf("certidão inesperada: %+v", cert)
	}
}

// Risco: classificar errado faz o sistema repetir uma emissão que nunca vai
// funcionar, ou desistir de uma que funcionaria.
func TestEmitir_ClassificaErrosDoPortal(t *testing.T) {
	casos := []struct {
		nome     string
		h        http.HandlerFunc
		esperado error
		mensagem string
	}{
		{"captcha errado", responder(400, "application/json", fixture(t, "erro-captcha.json")), aplicacao.ErrDesafioInvalido, "A resposta informada é incorreta"},
		{"token inválido/expirado", responder(400, "application/json", fixture(t, "erro-token.json")), aplicacao.ErrDesafioInvalido, "Token com formato inválido"},
		{"documento recusado", responder(422, "application/json", fixture(t, "erro-documento.json")), aplicacao.ErrDadosRecusados, "O CNPJ / CPF informado é inválido."},
		{"erro interno", responder(500, "text/html", []byte("<html>")), aplicacao.ErrPortalIndisponivel, "HTTP 500"},
		{"limite de requisições", responder(429, "text/plain", nil), aplicacao.ErrPortalIndisponivel, "HTTP 429"},
		{"200 que não é PDF", responder(200, "text/html", []byte("<html>")), aplicacao.ErrPortalIndisponivel, "em vez de PDF"},
		{"PDF corrompido", responder(200, "application/pdf", []byte("<html>")), aplicacao.ErrPortalIndisponivel, "PDF inválido"},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			_, err := novoPortal(t, nil, c.h).Emitir(context.Background(), cnpj(t), aplicacao.RespostaDesafio{Token: "tok", Resposta: "abc123"})
			if !errors.Is(err, c.esperado) || !strings.Contains(err.Error(), c.mensagem) {
				t.Errorf("erro = %v; esperado %v com %q", err, c.esperado, c.mensagem)
			}
		})
	}
}

func TestEmitir_SemCaptchaNemChamaOPortal(t *testing.T) {
	chamou := false
	c := novoPortal(t, nil, func(http.ResponseWriter, *http.Request) { chamou = true })
	_, err := c.Emitir(context.Background(), cnpj(t), aplicacao.RespostaDesafio{})
	if !errors.Is(err, aplicacao.ErrDesafioInvalido) || chamou {
		t.Errorf("erro = %v, chamou portal = %v", err, chamou)
	}
}

func TestEmitir_MensagemDoPortalESaneada(t *testing.T) {
	malicioso := `{"erro":"linha1\r\nBcc: x@y.com` + strings.Repeat("a", 500) + `"}`
	c := novoPortal(t, nil, responder(422, "application/json", []byte(malicioso)))
	_, err := c.Emitir(context.Background(), cnpj(t), aplicacao.RespostaDesafio{Token: "t", Resposta: "r"})
	if strings.ContainsAny(err.Error(), "\r\n") || len(err.Error()) > 300 {
		t.Errorf("mensagem não saneada (%d bytes): %q", len(err.Error()), err.Error())
	}
}

func TestEmitir_PortalLentoRespeitaContexto(t *testing.T) {
	c := novoPortal(t, nil, func(w http.ResponseWriter, r *http.Request) {
		// O servidor só percebe o cliente desistindo depois de ler o corpo.
		_, _ = io.Copy(io.Discard, r.Body)
		select {
		case <-r.Context().Done():
		case <-time.After(5 * time.Second):
		}
	})
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	_, err := c.Emitir(ctx, cnpj(t), aplicacao.RespostaDesafio{Token: "t", Resposta: "r"})
	if !errors.Is(err, aplicacao.ErrPortalIndisponivel) {
		t.Errorf("erro = %v; esperado ErrPortalIndisponivel", err)
	}
}
