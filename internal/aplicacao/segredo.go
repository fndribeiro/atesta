package aplicacao

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
)

// NovoSegredo gera 256 bits aleatórios em base64url (links e sessões).
func NovoSegredo() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b) // crypto/rand.Read nunca falha (Go >= 1.24)
	return base64.RawURLEncoding.EncodeToString(b)
}

// HashSegredo é o que vai para o banco: um vazamento da tabela não
// permite entrar com os links ou sessões armazenados.
func HashSegredo(segredo string) string {
	h := sha256.Sum256([]byte(segredo))
	return hex.EncodeToString(h[:])
}

// SegredoBemFormado evita consultas ao banco com entradas absurdas.
func SegredoBemFormado(segredo string) bool {
	if len(segredo) != 43 {
		return false
	}
	_, err := base64.RawURLEncoding.DecodeString(segredo)
	return err == nil
}

// NovoID gera identificadores opacos de 128 bits.
func NovoID() string {
	return rand.Text()
}
