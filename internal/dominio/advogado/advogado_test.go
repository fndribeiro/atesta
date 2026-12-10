package advogado_test

import (
	"errors"
	"testing"
	"time"

	"github.com/fndribeiro/atesta/internal/dominio/advogado"
)

// Risco: o e-mail é a identidade e o destino das certidões. Um endereço
// malformado ou com cabeçalho injetado não pode virar conta.
func TestNormalizarEmail(t *testing.T) {
	validos := map[string]string{
		"Ana@Escritorio.com.br":   "ana@escritorio.com.br",
		"  ana.silva@adv.br ":     "ana.silva@adv.br",
		"ana+certidoes@gmail.com": "ana+certidoes@gmail.com",
	}
	for entrada, esperado := range validos {
		got, err := advogado.NormalizarEmail(entrada)
		if err != nil || got != esperado {
			t.Errorf("NormalizarEmail(%q) = %q, %v; esperado %q", entrada, got, err, esperado)
		}
	}

	invalidos := []string{
		"",
		"ana",
		"ana@localhost",
		"Ana <ana@adv.br>",
		"ana@adv.br\r\nBcc: vitima@x.com",
		"ana@adv.br, outro@adv.br",
	}
	for _, entrada := range invalidos {
		if _, err := advogado.NormalizarEmail(entrada); !errors.Is(err, advogado.ErrEmailInvalido) {
			t.Errorf("NormalizarEmail(%q) erro = %v; esperado ErrEmailInvalido", entrada, err)
		}
	}
}

func TestDefinirConectores_RemoveDuplicados(t *testing.T) {
	a, err := advogado.Novo("id", "ana@adv.br", []string{"tst-cndt", "trt2", "tst-cndt"}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if len(a.ConectoresAtivos) != 2 {
		t.Errorf("ConectoresAtivos = %v; esperado 2 sem duplicados", a.ConectoresAtivos)
	}
}
