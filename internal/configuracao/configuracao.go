// Package configuracao lê a configuração do ambiente (12-factor, fator III).
package configuracao

import (
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"strings"
)

// Config reúne tudo que muda entre ambientes. Nada disso fica no código.
type Config struct {
	URLBase         string // URL pública (links do e-mail, origem confiável do CSRF)
	Porta           string
	Endereco        string // interface local; 127.0.0.1 evita expor o dev na rede
	Adaptadores     string // "memoria" (dev) ou "aws"
	EmailRemetente  string
	DiretorioEmails string // só memoria: onde gravar os .eml
	Tabela          string // só aws
	Bucket          string // só aws
	FilaURL         string // só aws
	SegredoOrigem   string // cabeçalho secreto do CloudFront (só aws)
	TSTURL          string
	NivelLog        slog.Level
	AdvogadosDev    []string // só memoria: e-mails cadastrados ao subir (cadastro é fechado)
}

// Carregar lê as variáveis ATESTA_*. getenv é os.Getenv (injetável nos testes).
func Carregar(getenv func(string) string) (Config, error) {
	ler := func(nome, padrao string) string {
		if v := strings.TrimSpace(getenv("ATESTA_" + nome)); v != "" {
			return v
		}
		return padrao
	}
	c := Config{
		URLBase:         strings.TrimRight(ler("URL_BASE", "http://localhost:8080"), "/"),
		Porta:           ler("PORTA", "8080"),
		Endereco:        ler("ENDERECO", "127.0.0.1"),
		Adaptadores:     ler("ADAPTADORES", "memoria"),
		EmailRemetente:  ler("EMAIL_REMETENTE", "Atesta <nao-responda@atesta.local>"),
		DiretorioEmails: ler("DIRETORIO_EMAILS", "tmp/emails"),
		Tabela:          ler("TABELA", ""),
		Bucket:          ler("BUCKET", ""),
		FilaURL:         ler("FILA_URL", ""),
		SegredoOrigem:   ler("SEGREDO_ORIGEM", ""),
		TSTURL:          ler("TST_URL", "https://cndt-certidao.tst.jus.br"),
	}
	for _, e := range strings.Split(ler("ADVOGADOS_DEV", ""), ",") {
		if e = strings.TrimSpace(e); e != "" {
			c.AdvogadosDev = append(c.AdvogadosDev, e)
		}
	}
	if err := c.NivelLog.UnmarshalText([]byte(ler("NIVEL_LOG", "INFO"))); err != nil {
		return c, fmt.Errorf("ATESTA_NIVEL_LOG: %w", err)
	}

	u, err := url.Parse(c.URLBase)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return c, errors.New("ATESTA_URL_BASE deve ser uma URL http(s) absoluta")
	}
	switch c.Adaptadores {
	case "memoria":
	case "aws":
		var faltando []string
		for nome, valor := range map[string]string{"TABELA": c.Tabela, "BUCKET": c.Bucket, "FILA_URL": c.FilaURL, "SEGREDO_ORIGEM": c.SegredoOrigem} {
			if valor == "" {
				faltando = append(faltando, "ATESTA_"+nome)
			}
		}
		if len(faltando) > 0 {
			return c, fmt.Errorf("variáveis obrigatórias com adaptadores aws: %s", strings.Join(faltando, ", "))
		}
		if u.Scheme != "https" {
			return c, errors.New("ATESTA_URL_BASE deve usar https em produção")
		}
	default:
		return c, fmt.Errorf("ATESTA_ADAPTADORES inválido: %q (use memoria ou aws)", c.Adaptadores)
	}
	return c, nil
}
