// Package tst é o conector da Certidão Negativa de Débitos Trabalhistas
// (CNDT), emitida pelo Tribunal Superior do Trabalho.
//
// Análise do portal (12/2026): https://cndt-certidao.tst.jus.br expõe uma
// API JSON sem sessão, usada pela própria página de emissão:
//
//	GET  /api/captcha  → {"token": "...", "imagem": "<jpeg base64>", "audio": "<wav base64>"}
//	POST /api/certidao   {"cpfCnpj", "tokenDesafio", "resposta", "email": null}
//	     200 application/pdf → certidão
//	     400 {"erro": "A resposta informada é incorreta" | "Token com formato inválido" | ...}
//	     422 {"erro": "O CNPJ / CPF informado é inválido."}
//
// Não há login nem certificado digital. O token do captcha vale 60 s e
// carrega o instante de expiração (ms, base64url) no primeiro segmento.
package tst

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/fndribeiro/atesta/internal/aplicacao"
	"github.com/fndribeiro/atesta/internal/dominio/certidao"
	"github.com/fndribeiro/atesta/internal/dominio/consultado"
)

const (
	CodigoConector = "tst-cndt"
	URLPadrao      = "https://cndt-certidao.tst.jus.br"

	limiteCaptcha  = 4 << 20  // o áudio em base64 tem ~470 KB
	limitePDF      = 10 << 20 // a CNDT tem poucas dezenas de KB
	limiteErro     = 16 << 10
	limiteResposta = 16
	limiteToken    = 512
	validadePadrao = 60 * time.Second
)

// Conector implementa aplicacao.ConectorComDesafio.
type Conector struct {
	cliente *http.Client
	urlBase string
	agora   func() time.Time
}

// Novo cria o conector. O cliente HTTP deve ter timeout configurado.
func Novo(cliente *http.Client, urlBase string, agora func() time.Time) *Conector {
	return &Conector{cliente: cliente, urlBase: strings.TrimRight(urlBase, "/"), agora: agora}
}

func (c *Conector) Codigo() string { return CodigoConector }
func (c *Conector) Nome() string   { return "Certidão Negativa de Débitos Trabalhistas (TST)" }
func (c *Conector) Desafio() aplicacao.TipoDesafio {
	return aplicacao.DesafioCaptcha
}

type respostaCaptcha struct {
	Token  string `json:"token"`
	Imagem string `json:"imagem"`
	Audio  string `json:"audio"`
}

// NovoDesafio busca um captcha no portal.
func (c *Conector) NovoDesafio(ctx context.Context) (aplicacao.Desafio, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.urlBase+"/api/captcha", nil)
	if err != nil {
		return aplicacao.Desafio{}, err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := c.cliente.Do(req)
	if err != nil {
		return aplicacao.Desafio{}, fmt.Errorf("%w: %v", aplicacao.ErrPortalIndisponivel, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return aplicacao.Desafio{}, fmt.Errorf("%w: captcha respondeu HTTP %d", aplicacao.ErrPortalIndisponivel, resp.StatusCode)
	}

	var r respostaCaptcha
	if err := json.NewDecoder(io.LimitReader(resp.Body, limiteCaptcha)).Decode(&r); err != nil {
		return aplicacao.Desafio{}, fmt.Errorf("%w: captcha ilegível: %v", aplicacao.ErrPortalIndisponivel, err)
	}
	imagem, errImg := base64.StdEncoding.DecodeString(r.Imagem)
	audio, errAudio := base64.StdEncoding.DecodeString(r.Audio)
	if r.Token == "" || len(r.Token) > limiteToken || errImg != nil || len(imagem) == 0 || errAudio != nil {
		return aplicacao.Desafio{}, fmt.Errorf("%w: captcha em formato inesperado", aplicacao.ErrPortalIndisponivel)
	}
	d := aplicacao.Desafio{
		Token:       r.Token,
		Imagem:      imagem,
		TipoImagem:  "image/jpeg",
		ExpiraEm:    c.expiracao(r.Token),
		CodigoPorta: CodigoConector,
	}
	if len(audio) > 0 {
		d.Audio, d.TipoAudio = audio, "audio/wav"
	}
	return d, nil
}

// expiracao lê o instante gravado no token; se o formato mudar, assume 60 s.
func (c *Conector) expiracao(token string) time.Time {
	primeiro, _, _ := strings.Cut(token, ".")
	bruto, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(primeiro, "="))
	if err == nil {
		if ms, err := strconv.ParseInt(string(bruto), 10, 64); err == nil {
			expira := time.UnixMilli(ms)
			if d := expira.Sub(c.agora()); d > 0 && d <= 10*time.Minute {
				return expira
			}
		}
	}
	return c.agora().Add(validadePadrao)
}

type pedidoCertidao struct {
	CpfCnpj      string  `json:"cpfCnpj"`
	TokenDesafio string  `json:"tokenDesafio"`
	Resposta     string  `json:"resposta"`
	Email        *string `json:"email"`
}

// Emitir pede a certidão. O e-mail do portal fica nulo: quem envia é o Atesta.
func (c *Conector) Emitir(ctx context.Context, cons consultado.Consultado, r aplicacao.RespostaDesafio) (certidao.Certidao, error) {
	resposta := strings.TrimSpace(r.Resposta)
	if r.Token == "" || len(r.Token) > limiteToken || resposta == "" || len(resposta) > limiteResposta {
		return certidao.Certidao{}, fmt.Errorf("%w: captcha não informado", aplicacao.ErrDesafioInvalido)
	}
	corpo, err := json.Marshal(pedidoCertidao{
		CpfCnpj:      cons.Documento.Formatado(),
		TokenDesafio: r.Token,
		Resposta:     resposta,
	})
	if err != nil {
		return certidao.Certidao{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.urlBase+"/api/certidao", bytes.NewReader(corpo))
	if err != nil {
		return certidao.Certidao{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/pdf, application/json")

	resp, err := c.cliente.Do(req)
	if err != nil {
		return certidao.Certidao{}, fmt.Errorf("%w: %v", aplicacao.ErrPortalIndisponivel, err)
	}
	defer resp.Body.Close()

	switch {
	case resp.StatusCode == http.StatusOK:
		return c.lerCertidao(resp, cons)
	case resp.StatusCode == http.StatusBadRequest:
		return certidao.Certidao{}, fmt.Errorf("%w: %s", aplicacao.ErrDesafioInvalido, mensagemDeErro(resp.Body))
	case resp.StatusCode == http.StatusUnprocessableEntity:
		return certidao.Certidao{}, fmt.Errorf("%w: %s", aplicacao.ErrDadosRecusados, mensagemDeErro(resp.Body))
	default:
		return certidao.Certidao{}, fmt.Errorf("%w: HTTP %d", aplicacao.ErrPortalIndisponivel, resp.StatusCode)
	}
}

func (c *Conector) lerCertidao(resp *http.Response, cons consultado.Consultado) (certidao.Certidao, error) {
	tipo, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if tipo != "application/pdf" {
		return certidao.Certidao{}, fmt.Errorf("%w: resposta %q em vez de PDF", aplicacao.ErrPortalIndisponivel, tipo)
	}
	conteudo, err := io.ReadAll(io.LimitReader(resp.Body, limitePDF+1))
	if err != nil {
		return certidao.Certidao{}, fmt.Errorf("%w: leitura do PDF: %v", aplicacao.ErrPortalIndisponivel, err)
	}
	if len(conteudo) > limitePDF || !bytes.HasPrefix(conteudo, []byte("%PDF-")) {
		return certidao.Certidao{}, fmt.Errorf("%w: PDF inválido", aplicacao.ErrPortalIndisponivel)
	}
	return certidao.Certidao{
		Conector:    CodigoConector,
		NomeArquivo: "cndt-" + cons.Documento.Numero() + ".pdf",
		Conteudo:    conteudo,
		EmitidaEm:   c.agora(),
	}, nil
}

// mensagemDeErro devolve o texto do portal, limpo e curto (vai para o e-mail).
func mensagemDeErro(corpo io.Reader) string {
	var e struct {
		Erro string `json:"erro"`
	}
	if err := json.NewDecoder(io.LimitReader(corpo, limiteErro)).Decode(&e); err != nil || e.Erro == "" {
		return "o portal não informou o motivo"
	}
	msg := strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, e.Erro)
	if len([]rune(msg)) > 200 {
		msg = string([]rune(msg)[:200]) + "…"
	}
	return msg
}

var _ aplicacao.ConectorComDesafio = (*Conector)(nil)
