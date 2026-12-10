// Package email monta mensagens MIME (RFC 5322/2045) só com a biblioteca
// padrão e oferece mensageiros para SES (produção) e arquivo .eml (dev).
package email

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net/mail"
	"net/textproto"
	"strings"
	"time"

	"github.com/fndribeiro/atesta/internal/aplicacao"
)

var ErrCabecalhoInvalido = errors.New("cabeçalho de e-mail inválido")

// Montar gera a mensagem bruta. Recusa quebras de linha em campos de
// cabeçalho (injeção de cabeçalho, OWASP A03).
func Montar(remetente string, m aplicacao.Mensagem, agora time.Time, id string) ([]byte, error) {
	de, err := mail.ParseAddress(remetente)
	if err != nil {
		return nil, fmt.Errorf("%w: remetente: %v", ErrCabecalhoInvalido, err)
	}
	para, err := mail.ParseAddress(m.Para)
	if err != nil || para.Address != m.Para {
		return nil, fmt.Errorf("%w: destinatário", ErrCabecalhoInvalido)
	}
	if strings.ContainsAny(m.Assunto, "\r\n") || strings.ContainsAny(id, "\r\n<>") {
		return nil, fmt.Errorf("%w: assunto ou id", ErrCabecalhoInvalido)
	}

	var buf bytes.Buffer
	corpo := multipart.NewWriter(&buf)
	dominio := de.Address[strings.LastIndex(de.Address, "@")+1:]
	cabecalhos := []string{
		"From: " + de.String(),
		"To: " + para.Address,
		"Subject: " + mime.QEncoding.Encode("utf-8", m.Assunto),
		"Date: " + agora.Format(time.RFC1123Z),
		"Message-ID: <" + id + "@" + dominio + ">",
		"MIME-Version: 1.0",
		"Content-Type: multipart/mixed; boundary=" + corpo.Boundary(),
	}
	var saida bytes.Buffer
	saida.WriteString(strings.Join(cabecalhos, "\r\n") + "\r\n\r\n")

	texto, err := corpo.CreatePart(textproto.MIMEHeader{
		"Content-Type":              {"text/plain; charset=utf-8"},
		"Content-Transfer-Encoding": {"quoted-printable"},
	})
	if err != nil {
		return nil, err
	}
	qp := quotedprintable.NewWriter(texto)
	if _, err := qp.Write([]byte(m.Texto)); err != nil {
		return nil, err
	}
	if err := qp.Close(); err != nil {
		return nil, err
	}

	for _, a := range m.Anexos {
		if strings.ContainsAny(a.Nome, "\r\n") || strings.ContainsAny(a.Tipo, "\r\n;") {
			return nil, fmt.Errorf("%w: anexo", ErrCabecalhoInvalido)
		}
		parte, err := corpo.CreatePart(textproto.MIMEHeader{
			"Content-Type":              {mime.FormatMediaType(a.Tipo, map[string]string{"name": a.Nome})},
			"Content-Disposition":       {mime.FormatMediaType("attachment", map[string]string{"filename": a.Nome})},
			"Content-Transfer-Encoding": {"base64"},
		})
		if err != nil {
			return nil, err
		}
		if err := escreverBase64(parte, a.Conteudo); err != nil {
			return nil, err
		}
	}
	if err := corpo.Close(); err != nil {
		return nil, err
	}
	saida.Write(buf.Bytes())
	return saida.Bytes(), nil
}

// escreverBase64 quebra em linhas de 76 caracteres (RFC 2045).
func escreverBase64(w interface{ Write([]byte) (int, error) }, dados []byte) error {
	codificado := base64.StdEncoding.EncodeToString(dados)
	for len(codificado) > 76 {
		if _, err := w.Write([]byte(codificado[:76] + "\r\n")); err != nil {
			return err
		}
		codificado = codificado[76:]
	}
	_, err := w.Write([]byte(codificado + "\r\n"))
	return err
}
