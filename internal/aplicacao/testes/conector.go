// Package testes tem dublês das portas, usados só pelos testes.
package testes

import (
	"context"
	"sync"
	"time"

	"github.com/fndribeiro/atesta/internal/aplicacao"
	"github.com/fndribeiro/atesta/internal/dominio/certidao"
	"github.com/fndribeiro/atesta/internal/dominio/consultado"
)

// ConectorFalso devolve, em ordem, os erros de Erros e depois sucesso.
type ConectorFalso struct {
	Cod        string
	ComDesafio bool
	Erros      []error
	Conteudo   []byte

	mu        sync.Mutex
	chamadas  int
	respostas []aplicacao.RespostaDesafio
}

func (c *ConectorFalso) Codigo() string { return c.Cod }
func (c *ConectorFalso) Nome() string   { return "Portal " + c.Cod }

func (c *ConectorFalso) Desafio() aplicacao.TipoDesafio {
	if c.ComDesafio {
		return aplicacao.DesafioCaptcha
	}
	return aplicacao.SemDesafio
}

func (c *ConectorFalso) NovoDesafio(context.Context) (aplicacao.Desafio, error) {
	return aplicacao.Desafio{Token: "tok-" + c.Cod, Imagem: []byte("img"), TipoImagem: "image/jpeg", CodigoPorta: c.Cod}, nil
}

func (c *ConectorFalso) Emitir(_ context.Context, _ consultado.Consultado, r aplicacao.RespostaDesafio) (certidao.Certidao, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.chamadas++
	c.respostas = append(c.respostas, r)
	if c.chamadas <= len(c.Erros) && c.Erros[c.chamadas-1] != nil {
		return certidao.Certidao{}, c.Erros[c.chamadas-1]
	}
	conteudo := c.Conteudo
	if conteudo == nil {
		conteudo = []byte("%PDF-1.4 certidao " + c.Cod)
	}
	return certidao.Certidao{Conector: c.Cod, NomeArquivo: c.Cod + ".pdf", Conteudo: conteudo, EmitidaEm: time.Now()}, nil
}

// Chamadas informa quantas vezes Emitir foi chamado.
func (c *ConectorFalso) Chamadas() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.chamadas
}

// Respostas devolve as respostas de desafio recebidas.
func (c *ConectorFalso) Respostas() []aplicacao.RespostaDesafio {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]aplicacao.RespostaDesafio(nil), c.respostas...)
}
