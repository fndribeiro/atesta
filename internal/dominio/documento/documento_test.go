package documento_test

import (
	"errors"
	"testing"

	"github.com/fndribeiro/atesta/internal/dominio/documento"
)

// Risco de negócio: um documento aceito errado vira certidão do consultado
// errado; um documento válido recusado bloqueia o advogado. Os casos abaixo
// cobrem as duas direções, incluindo o CNPJ alfanumérico (IN RFB 2.229/2024),
// que já é aceito pelo portal do TST.
func TestNovo_AceitaDocumentosValidos(t *testing.T) {
	casos := []struct {
		nome, entrada, numero, formatado string
		tipo                             documento.Tipo
	}{
		{"CPF formatado", "529.982.247-25", "52998224725", "529.982.247-25", documento.CPF},
		{"CPF só dígitos", "11144477735", "11144477735", "111.444.777-35", documento.CPF},
		{"CPF com espaços", " 529 982 247 25 ", "52998224725", "529.982.247-25", documento.CPF},
		{"CNPJ numérico", "11.222.333/0001-81", "11222333000181", "11.222.333/0001-81", documento.CNPJ},
		{"CNPJ alfanumérico oficial da Receita", "12.ABC.345/01DE-35", "12ABC34501DE35", "12.ABC.345/01DE-35", documento.CNPJ},
		{"CNPJ alfanumérico minúsculo", "12abc34501de35", "12ABC34501DE35", "12.ABC.345/01DE-35", documento.CNPJ},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			d, err := documento.Novo(c.entrada)
			if err != nil {
				t.Fatalf("Novo(%q) erro inesperado: %v", c.entrada, err)
			}
			if d.Numero() != c.numero || d.Formatado() != c.formatado || d.Tipo() != c.tipo {
				t.Errorf("Novo(%q) = %s/%s/%v; esperado %s/%s/%v",
					c.entrada, d.Numero(), d.Formatado(), d.Tipo(), c.numero, c.formatado, c.tipo)
			}
		})
	}
}

func TestNovo_RecusaDocumentosInvalidos(t *testing.T) {
	casos := map[string]string{
		"vazio":                         "",
		"CPF com DV errado":             "529.982.247-24",
		"CPF repetido":                  "111.111.111-11",
		"CPF curto":                     "5299822472",
		"CNPJ com DV errado":            "11.222.333/0001-82",
		"CNPJ zerado":                   "00.000.000/0000-00",
		"CNPJ alfanumérico DV errado":   "12.ABC.345/01DE-36",
		"CNPJ com letra no DV":          "12.ABC.345/01DE-3A",
		"caractere fora do alfabeto":    "12.ABC.345/01DE-3#",
		"CPF com letra":                 "529.982.24A-25",
		"tamanho entre CPF e CNPJ":      "1234567890123",
		"tentativa de injeção":          "529.982.247-25<script>",
		"acentuado":                     "12.ÁBC.345/01DE-35",
		"muito longo":                   "529.982.247-25529.982.247-25",
		"separadores fora do esperado ": "529_982_247_25",
	}
	for nome, entrada := range casos {
		t.Run(nome, func(t *testing.T) {
			_, err := documento.Novo(entrada)
			if !errors.Is(err, documento.ErrInvalido) {
				t.Errorf("Novo(%q) erro = %v; esperado ErrInvalido", entrada, err)
			}
		})
	}
}
