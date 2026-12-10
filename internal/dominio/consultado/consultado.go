// Package consultado modela a pessoa física ou jurídica sobre a qual as
// certidões são emitidas.
package consultado

import "github.com/fndribeiro/atesta/internal/dominio/documento"

// Consultado é um value object. Por ora só o documento é obrigatório: é o
// único dado que o conector da CNDT/TST usa. Nome, RG, nascimento e nome da
// mãe entram quando um conector precisar deles (YAGNI).
type Consultado struct {
	Documento documento.Documento
}

// Novo valida o documento informado (CPF ou CNPJ).
func Novo(doc string) (Consultado, error) {
	d, err := documento.Novo(doc)
	if err != nil {
		return Consultado{}, err
	}
	return Consultado{Documento: d}, nil
}
