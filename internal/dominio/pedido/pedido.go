// Package pedido modela a solicitação de emissão de certidões de um
// consultado em vários portais (conectores) e o envio consolidado por e-mail.
package pedido

import (
	"errors"
	"slices"
	"time"

	"github.com/fndribeiro/atesta/internal/dominio/consultado"
)

var (
	ErrSemConectores        = errors.New("nenhum conector selecionado")
	ErrConectorDesconhecido = errors.New("conector não faz parte do pedido")
	ErrEmissaoEncerrada     = errors.New("emissão já encerrada")
	ErrNaoConcluido         = errors.New("pedido ainda tem emissões pendentes")
	ErrJaEnviado            = errors.New("pedido já enviado")
)

// Situacao de uma emissão em um conector.
type Situacao string

const (
	Pendente Situacao = "pendente"
	Emitida  Situacao = "emitida"
	Falhou   Situacao = "falhou"
)

// Emissao é o resultado de um conector dentro do pedido.
type Emissao struct {
	Conector string   `json:"conector"`
	Situacao Situacao `json:"situacao"`
	Arquivo  string   `json:"arquivo,omitempty"` // chave no armazenamento
	Motivo   string   `json:"motivo,omitempty"`  // explicação da falha
}

// Pedido é a raiz do agregado. Versao serve para trava otimista no
// repositório, já que a fila entrega mensagens "ao menos uma vez".
type Pedido struct {
	ID         string
	AdvogadoID string
	Consultado consultado.Consultado
	Emissoes   []Emissao
	CriadoEm   time.Time
	EnviadoEm  *time.Time
	Versao     int
}

// Novo cria o pedido com uma emissão pendente por conector distinto.
func Novo(id, advogadoID string, c consultado.Consultado, conectores []string, agora time.Time) (*Pedido, error) {
	codigos := slices.Clone(conectores)
	slices.Sort(codigos)
	codigos = slices.Compact(codigos)
	if len(codigos) == 0 {
		return nil, ErrSemConectores
	}
	emissoes := make([]Emissao, len(codigos))
	for i, codigo := range codigos {
		emissoes[i] = Emissao{Conector: codigo, Situacao: Pendente}
	}
	return &Pedido{ID: id, AdvogadoID: advogadoID, Consultado: c, Emissoes: emissoes, CriadoEm: agora}, nil
}

// RegistrarEmissao marca o conector como emitido, guardando a chave do arquivo.
func (p *Pedido) RegistrarEmissao(conector, arquivo string) error {
	e, err := p.pendente(conector)
	if err != nil {
		return err
	}
	e.Situacao, e.Arquivo = Emitida, arquivo
	return nil
}

// RegistrarFalha marca o conector como falho, com o motivo para o advogado.
func (p *Pedido) RegistrarFalha(conector, motivo string) error {
	e, err := p.pendente(conector)
	if err != nil {
		return err
	}
	e.Situacao, e.Motivo = Falhou, motivo
	return nil
}

// Pendentes lista os conectores que ainda não responderam.
func (p *Pedido) Pendentes() []string {
	var codigos []string
	for _, e := range p.Emissoes {
		if e.Situacao == Pendente {
			codigos = append(codigos, e.Conector)
		}
	}
	return codigos
}

// Concluido indica que todos os conectores responderam (com sucesso ou falha).
func (p *Pedido) Concluido() bool { return len(p.Pendentes()) == 0 }

// MarcarEnviado registra o envio do e-mail consolidado (uma única vez).
func (p *Pedido) MarcarEnviado(agora time.Time) error {
	if p.EnviadoEm != nil {
		return ErrJaEnviado
	}
	if !p.Concluido() {
		return ErrNaoConcluido
	}
	p.EnviadoEm = &agora
	return nil
}

// PertenceA protege o acesso ao pedido (e ao documento do consultado).
func (p *Pedido) PertenceA(advogadoID string) bool {
	return advogadoID != "" && p.AdvogadoID == advogadoID
}

func (p *Pedido) pendente(conector string) (*Emissao, error) {
	for i := range p.Emissoes {
		if p.Emissoes[i].Conector != conector {
			continue
		}
		if p.Emissoes[i].Situacao != Pendente {
			return nil, ErrEmissaoEncerrada
		}
		return &p.Emissoes[i], nil
	}
	return nil, ErrConectorDesconhecido
}
