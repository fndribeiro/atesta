// Package documento modela os identificadores fiscais do consultado:
// CPF (pessoa física) e CNPJ (pessoa jurídica, numérico ou alfanumérico).
package documento

import (
	"errors"
	"strings"
)

// ErrInvalido indica um CPF/CNPJ com formato ou dígito verificador incorreto.
var ErrInvalido = errors.New("CPF/CNPJ inválido")

// Tipo diferencia pessoa física de pessoa jurídica.
type Tipo int

const (
	CPF Tipo = iota + 1
	CNPJ
)

func (t Tipo) String() string {
	switch t {
	case CPF:
		return "CPF"
	case CNPJ:
		return "CNPJ"
	default:
		return "desconhecido"
	}
}

// Documento é um value object imutável e sempre válido.
type Documento struct {
	tipo   Tipo
	numero string
}

// Novo normaliza (remove pontuação, converte para maiúsculas) e valida.
func Novo(entrada string) (Documento, error) {
	numero, ok := normalizar(entrada)
	if !ok {
		return Documento{}, ErrInvalido
	}
	switch {
	case len(numero) == 11 && cpfValido(numero):
		return Documento{tipo: CPF, numero: numero}, nil
	case len(numero) == 14 && cnpjValido(numero):
		return Documento{tipo: CNPJ, numero: numero}, nil
	default:
		return Documento{}, ErrInvalido
	}
}

func (d Documento) Tipo() Tipo           { return d.tipo }
func (d Documento) Numero() string       { return d.numero }
func (d Documento) EhPessoaFisica() bool { return d.tipo == CPF }

// Formatado devolve a máscara oficial: 000.000.000-00 ou 00.000.000/0000-00.
func (d Documento) Formatado() string {
	n := d.numero
	switch d.tipo {
	case CPF:
		return n[0:3] + "." + n[3:6] + "." + n[6:9] + "-" + n[9:11]
	case CNPJ:
		return n[0:2] + "." + n[2:5] + "." + n[5:8] + "/" + n[8:12] + "-" + n[12:14]
	default:
		return ""
	}
}

// Mascarado esconde o miolo do número, para logs e e-mails (LGPD).
func (d Documento) Mascarado() string {
	f := d.Formatado()
	if len(f) < 6 {
		return ""
	}
	return f[:3] + strings.Repeat("*", len(f)-6) + f[len(f)-3:]
}

func normalizar(entrada string) (string, bool) {
	if len(entrada) > 32 {
		return "", false
	}
	var b strings.Builder
	for _, r := range strings.ToUpper(entrada) {
		switch {
		case r >= '0' && r <= '9', r >= 'A' && r <= 'Z':
			b.WriteRune(r)
		case r == '.', r == '/', r == '-', r == ' ':
			// pontuação da máscara: ignorada
		default:
			return "", false
		}
	}
	return b.String(), true
}

func cpfValido(n string) bool {
	if !somenteDigitos(n) || todosIguais(n) {
		return false
	}
	return digitoMod11(n[:9], 10) == n[9] && digitoMod11(n[:10], 11) == n[10]
}

// digitoMod11 calcula o DV do CPF: pesos decrescentes a partir de pesoInicial.
func digitoMod11(base string, pesoInicial int) byte {
	soma := 0
	for i := range len(base) {
		soma += int(base[i]-'0') * (pesoInicial - i)
	}
	resto := (soma * 10) % 11
	if resto == 10 {
		resto = 0
	}
	return byte('0' + resto)
}

var (
	pesosCNPJ1 = []int{5, 4, 3, 2, 9, 8, 7, 6, 5, 4, 3, 2}
	pesosCNPJ2 = []int{6, 5, 4, 3, 2, 9, 8, 7, 6, 5, 4, 3, 2}
)

// cnpjValido segue o algoritmo do CNPJ alfanumérico (valor do caractere =
// código ASCII - 48), que para CNPJs só numéricos é idêntico ao antigo.
func cnpjValido(n string) bool {
	if !somenteDigitos(n[12:]) || todosIguais(n) {
		return false
	}
	return digitoCNPJ(n[:12], pesosCNPJ1) == n[12] && digitoCNPJ(n[:13], pesosCNPJ2) == n[13]
}

func digitoCNPJ(base string, pesos []int) byte {
	soma := 0
	for i := range len(base) {
		soma += int(base[i]-'0') * pesos[i]
	}
	resto := soma % 11
	if resto < 2 {
		return '0'
	}
	return byte('0' + 11 - resto)
}

func somenteDigitos(s string) bool {
	for i := range len(s) {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func todosIguais(s string) bool {
	return strings.Count(s, s[:1]) == len(s)
}
