package aplicacao

import (
	"cmp"
	"slices"
)

// Catalogo é o registro dos conectores disponíveis na plataforma.
type Catalogo struct {
	conectores map[string]Conector
}

// NovoCatalogo registra os conectores pelo código.
func NovoCatalogo(conectores ...Conector) *Catalogo {
	m := make(map[string]Conector, len(conectores))
	for _, c := range conectores {
		m[c.Codigo()] = c
	}
	return &Catalogo{conectores: m}
}

// Buscar devolve o conector pelo código.
func (c *Catalogo) Buscar(codigo string) (Conector, bool) {
	conector, ok := c.conectores[codigo]
	return conector, ok
}

// Listar devolve os conectores em ordem alfabética de nome.
func (c *Catalogo) Listar() []Conector {
	lista := make([]Conector, 0, len(c.conectores))
	for _, conector := range c.conectores {
		lista = append(lista, conector)
	}
	slices.SortFunc(lista, func(a, b Conector) int { return cmp.Compare(a.Nome(), b.Nome()) })
	return lista
}

// Codigos devolve os códigos de todos os conectores, em ordem.
func (c *Catalogo) Codigos() []string {
	codigos := make([]string, 0, len(c.conectores))
	for codigo := range c.conectores {
		codigos = append(codigos, codigo)
	}
	slices.Sort(codigos)
	return codigos
}

// Ativos filtra os códigos que existem no catálogo, na ordem dada.
func (c *Catalogo) Ativos(codigos []string) []Conector {
	var lista []Conector
	for _, codigo := range codigos {
		if conector, ok := c.conectores[codigo]; ok {
			lista = append(lista, conector)
		}
	}
	return lista
}
