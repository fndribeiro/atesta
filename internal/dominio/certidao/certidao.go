// Package certidao modela o documento emitido por um portal.
package certidao

import "time"

// Certidao é o resultado de uma emissão bem-sucedida.
type Certidao struct {
	Conector    string
	NomeArquivo string
	Conteudo    []byte
	EmitidaEm   time.Time
}
