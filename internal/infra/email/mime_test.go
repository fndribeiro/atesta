package email_test

import (
	"bytes"
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"net/mail"
	"strings"
	"testing"
	"time"

	"github.com/fndribeiro/atesta/internal/aplicacao"
	"github.com/fndribeiro/atesta/internal/infra/email"
)

const remetente = "Atesta <nao-responda@atesta.app>"

// Risco: e-mail malformado = certidões que não abrem ou não chegam.
// Este teste relê a mensagem com o parser da stdlib, como um cliente faria.
func TestMontar_MensagemLegivelComAnexos(t *testing.T) {
	pdf := bytes.Repeat([]byte("%PDF-1.4 conteúdo binário \x00\xff"), 100)
	m := aplicacao.Mensagem{
		Para:    "ana@adv.br",
		Assunto: "Certidões de 529.***.***-25: 1 emitida(s)",
		Texto:   "Olá, ação concluída.\nLinha longa " + strings.Repeat("x", 200),
		Anexos:  []aplicacao.Anexo{{Nome: "tst-cndt-52998224725.pdf", Tipo: "application/pdf", Conteudo: pdf}},
	}
	bruto, err := email.Montar(remetente, m, time.Now(), "id1")
	if err != nil {
		t.Fatal(err)
	}

	msg, err := mail.ReadMessage(bytes.NewReader(bruto))
	if err != nil {
		t.Fatal(err)
	}
	assunto, _ := new(mime.WordDecoder).DecodeHeader(msg.Header.Get("Subject"))
	if assunto != m.Assunto {
		t.Errorf("assunto = %q", assunto)
	}
	_, params, _ := mime.ParseMediaType(msg.Header.Get("Content-Type"))
	r := multipart.NewReader(msg.Body, params["boundary"])

	texto, _ := r.NextPart()
	corpo, _ := io.ReadAll(texto)                                   // NextPart decodifica quoted-printable
	if strings.ReplaceAll(string(corpo), "\r\n", "\n") != m.Texto { // CRLF é o fim de linha da RFC
		t.Errorf("texto alterado: %q", corpo)
	}
	anexo, err := r.NextPart()
	if err != nil {
		t.Fatal(err)
	}
	if anexo.FileName() != "tst-cndt-52998224725.pdf" {
		t.Errorf("nome do anexo = %q", anexo.FileName())
	}
	b64, _ := io.ReadAll(anexo)
	dec, err := io.ReadAll(base64Decoder(b64))
	if err != nil || !bytes.Equal(dec, pdf) {
		t.Errorf("anexo corrompido (err=%v)", err)
	}
	for _, linha := range strings.Split(string(bruto), "\r\n") {
		if len(linha) > 998 {
			t.Fatal("linha acima de 998 caracteres (RFC 5322)")
		}
	}
}

func TestMontar_RecusaInjecaoDeCabecalho(t *testing.T) {
	casos := map[string]aplicacao.Mensagem{
		"destinatário com Bcc": {Para: "ana@adv.br\r\nBcc: x@y.com", Assunto: "a"},
		"assunto com quebra":   {Para: "ana@adv.br", Assunto: "a\r\nBcc: x@y.com"},
		"nome de anexo":        {Para: "ana@adv.br", Assunto: "a", Anexos: []aplicacao.Anexo{{Nome: "a\r\nX: y", Tipo: "application/pdf"}}},
		"dois destinatários":   {Para: "ana@adv.br, x@y.com", Assunto: "a"},
	}
	for nome, m := range casos {
		t.Run(nome, func(t *testing.T) {
			if _, err := email.Montar(remetente, m, time.Now(), "id"); !errors.Is(err, email.ErrCabecalhoInvalido) {
				t.Errorf("erro = %v; esperado ErrCabecalhoInvalido", err)
			}
		})
	}
}
