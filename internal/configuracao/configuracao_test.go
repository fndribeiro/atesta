package configuracao_test

import (
	"strings"
	"testing"

	"github.com/fndribeiro/atesta/internal/configuracao"
)

func ambiente(vars map[string]string) func(string) string {
	return func(k string) string { return vars[k] }
}

// Risco: subir em produção com configuração de dev (http, sem segredo de
// origem, adaptadores em memória que perdem dados).
func TestCarregar(t *testing.T) {
	c, err := configuracao.Carregar(ambiente(nil))
	if err != nil {
		t.Errorf("padrões de dev deveriam bastar: %v", err)
	}
	if c.Endereco != "127.0.0.1" {
		t.Errorf("Endereco padrão = %q; o dev não pode ficar exposto na rede", c.Endereco)
	}

	_, err = configuracao.Carregar(ambiente(map[string]string{"ATESTA_ADAPTADORES": "aws", "ATESTA_URL_BASE": "https://atesta.app"}))
	if err == nil || !strings.Contains(err.Error(), "ATESTA_SEGREDO_ORIGEM") {
		t.Errorf("aws sem variáveis obrigatórias: erro = %v", err)
	}

	_, err = configuracao.Carregar(ambiente(map[string]string{
		"ATESTA_ADAPTADORES": "aws", "ATESTA_URL_BASE": "http://atesta.app",
		"ATESTA_TABELA": "t", "ATESTA_BUCKET": "b", "ATESTA_FILA_URL": "f", "ATESTA_SEGREDO_ORIGEM": "s",
	}))
	if err == nil {
		t.Error("produção com http deveria falhar")
	}

	if _, err := configuracao.Carregar(ambiente(map[string]string{"ATESTA_URL_BASE": "javascript:alert(1)"})); err == nil {
		t.Error("URL base inválida deveria falhar")
	}
}
