// Package memoria implementa as portas em memória, para desenvolvimento
// local (make dev) e testes. Não use em produção: perde tudo ao reiniciar.
package memoria

import (
	"cmp"
	"context"
	"slices"
	"sync"
	"time"

	"github.com/fndribeiro/atesta/internal/aplicacao"
	"github.com/fndribeiro/atesta/internal/dominio/advogado"
	"github.com/fndribeiro/atesta/internal/dominio/pedido"
)

// Banco reúne todos os repositórios em memória, protegidos por um mutex.
type Banco struct {
	mu        sync.Mutex
	advogados map[string]advogado.Advogado
	pedidos   map[string]pedido.Pedido
	tokens    map[string]registro
	sessoes   map[string]registro
	taxas     map[string][]time.Time
	arquivos  map[string][]byte
	Agora     aplicacao.Relogio
}

type registro struct {
	valor    string
	expiraEm time.Time
}

// NovoBanco cria um banco vazio.
func NovoBanco(agora aplicacao.Relogio) *Banco {
	return &Banco{
		advogados: map[string]advogado.Advogado{},
		pedidos:   map[string]pedido.Pedido{},
		tokens:    map[string]registro{},
		sessoes:   map[string]registro{},
		taxas:     map[string][]time.Time{},
		arquivos:  map[string][]byte{},
		Agora:     agora,
	}
}

// --- RepositorioAdvogados

func (b *Banco) BuscarPorID(_ context.Context, id string) (advogado.Advogado, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	a, ok := b.advogados[id]
	if !ok {
		return advogado.Advogado{}, aplicacao.ErrNaoEncontrado
	}
	return copiarAdvogado(a), nil
}

func (b *Banco) BuscarPorEmail(_ context.Context, email string) (advogado.Advogado, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, a := range b.advogados {
		if a.Email == email {
			return copiarAdvogado(a), nil
		}
	}
	return advogado.Advogado{}, aplicacao.ErrNaoEncontrado
}

func (b *Banco) Criar(_ context.Context, a advogado.Advogado) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, existente := range b.advogados {
		if existente.Email == a.Email {
			return aplicacao.ErrConflitoDeVersao
		}
	}
	b.advogados[a.ID] = copiarAdvogado(a)
	return nil
}

func (b *Banco) Atualizar(_ context.Context, a advogado.Advogado) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if _, ok := b.advogados[a.ID]; !ok {
		return aplicacao.ErrNaoEncontrado
	}
	b.advogados[a.ID] = copiarAdvogado(a)
	return nil
}

func copiarAdvogado(a advogado.Advogado) advogado.Advogado {
	a.ConectoresAtivos = slices.Clone(a.ConectoresAtivos)
	return a
}

// --- RepositorioPedidos

// Pedidos expõe o repositório de pedidos (o nome Buscar colide com outras portas).
func (b *Banco) Pedidos() aplicacao.RepositorioPedidos { return repositorioPedidos{b} }

type repositorioPedidos struct{ b *Banco }

func (r repositorioPedidos) Buscar(_ context.Context, id string) (*pedido.Pedido, error) {
	r.b.mu.Lock()
	defer r.b.mu.Unlock()
	p, ok := r.b.pedidos[id]
	if !ok {
		return nil, aplicacao.ErrNaoEncontrado
	}
	return copiarPedido(p), nil
}

func (r repositorioPedidos) ListarPorAdvogado(_ context.Context, advogadoID string, limite int) ([]*pedido.Pedido, error) {
	r.b.mu.Lock()
	defer r.b.mu.Unlock()
	var lista []*pedido.Pedido
	for _, p := range r.b.pedidos {
		if p.AdvogadoID == advogadoID {
			lista = append(lista, copiarPedido(p))
		}
	}
	slices.SortFunc(lista, func(x, y *pedido.Pedido) int { return cmp.Compare(y.CriadoEm.UnixNano(), x.CriadoEm.UnixNano()) })
	if len(lista) > limite {
		lista = lista[:limite]
	}
	return lista, nil
}

func (r repositorioPedidos) Salvar(_ context.Context, p *pedido.Pedido) error {
	r.b.mu.Lock()
	defer r.b.mu.Unlock()
	atual, existe := r.b.pedidos[p.ID]
	if (existe && atual.Versao != p.Versao) || (!existe && p.Versao != 0) {
		return aplicacao.ErrConflitoDeVersao
	}
	p.Versao++
	r.b.pedidos[p.ID] = *copiarPedido(*p)
	return nil
}

func copiarPedido(p pedido.Pedido) *pedido.Pedido {
	p.Emissoes = slices.Clone(p.Emissoes)
	if p.EnviadoEm != nil {
		t := *p.EnviadoEm
		p.EnviadoEm = &t
	}
	return &p
}

// --- TokensLogin

func (b *Banco) Tokens() aplicacao.TokensLogin { return tokens{b} }

type tokens struct{ b *Banco }

func (t tokens) Guardar(_ context.Context, hash, email string, expiraEm time.Time) error {
	t.b.mu.Lock()
	defer t.b.mu.Unlock()
	t.b.tokens[hash] = registro{email, expiraEm}
	return nil
}

func (t tokens) Consumir(_ context.Context, hash string) (string, time.Time, error) {
	t.b.mu.Lock()
	defer t.b.mu.Unlock()
	r, ok := t.b.tokens[hash]
	if !ok {
		return "", time.Time{}, aplicacao.ErrNaoEncontrado
	}
	delete(t.b.tokens, hash)
	return r.valor, r.expiraEm, nil
}

// --- Sessoes

func (b *Banco) Sessoes() aplicacao.Sessoes { return sessoes{b} }

type sessoes struct{ b *Banco }

func (s sessoes) Criar(_ context.Context, hash, advogadoID string, expiraEm time.Time) error {
	s.b.mu.Lock()
	defer s.b.mu.Unlock()
	s.b.sessoes[hash] = registro{advogadoID, expiraEm}
	return nil
}

func (s sessoes) Buscar(_ context.Context, hash string) (string, time.Time, error) {
	s.b.mu.Lock()
	defer s.b.mu.Unlock()
	r, ok := s.b.sessoes[hash]
	if !ok {
		return "", time.Time{}, aplicacao.ErrNaoEncontrado
	}
	return r.valor, r.expiraEm, nil
}

func (s sessoes) Apagar(_ context.Context, hash string) error {
	s.b.mu.Lock()
	defer s.b.mu.Unlock()
	delete(s.b.sessoes, hash)
	return nil
}

// --- LimitadorTaxa (janela deslizante)

func (b *Banco) Permitir(_ context.Context, chave string, limite int, janela time.Duration) (bool, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	agora := b.Agora()
	recentes := slices.DeleteFunc(b.taxas[chave], func(t time.Time) bool { return agora.Sub(t) >= janela })
	if len(recentes) >= limite {
		b.taxas[chave] = recentes
		return false, nil
	}
	b.taxas[chave] = append(recentes, agora)
	return true, nil
}

// --- Armazenamento

func (b *Banco) Arquivos() aplicacao.Armazenamento { return arquivos{b} }

type arquivos struct{ b *Banco }

func (a arquivos) Guardar(_ context.Context, chave string, conteudo []byte, _ string) error {
	a.b.mu.Lock()
	defer a.b.mu.Unlock()
	a.b.arquivos[chave] = slices.Clone(conteudo)
	return nil
}

func (a arquivos) Ler(_ context.Context, chave string) ([]byte, error) {
	a.b.mu.Lock()
	defer a.b.mu.Unlock()
	c, ok := a.b.arquivos[chave]
	if !ok {
		return nil, aplicacao.ErrNaoEncontrado
	}
	return slices.Clone(c), nil
}

func (a arquivos) Apagar(_ context.Context, chaves ...string) error {
	a.b.mu.Lock()
	defer a.b.mu.Unlock()
	for _, c := range chaves {
		delete(a.b.arquivos, c)
	}
	return nil
}

// QuantidadeArquivos ajuda os testes a conferir a limpeza (LGPD).
func (b *Banco) QuantidadeArquivos() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.arquivos)
}

// --- Mensageiro que só guarda as mensagens (testes)

// Caixa guarda os e-mails enviados.
type Caixa struct {
	mu        sync.Mutex
	Mensagens []aplicacao.Mensagem
	Falha     error // se definido, Enviar devolve este erro
}

func (c *Caixa) Enviar(_ context.Context, m aplicacao.Mensagem) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.Falha != nil {
		return c.Falha
	}
	c.Mensagens = append(c.Mensagens, m)
	return nil
}

// Todas devolve uma cópia das mensagens enviadas.
func (c *Caixa) Todas() []aplicacao.Mensagem {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.Mensagens)
}

// --- FilaPedidos que chama o processador em segundo plano (make dev)

// Fila entrega o pedido ao processador numa goroutine, como o SQS faria.
type Fila struct {
	Processar  func(ctx context.Context, pedidoID string) error
	Erro       func(pedidoID string, err error)
	Publicados []string
	mu         sync.Mutex
}

func (f *Fila) Publicar(_ context.Context, pedidoID string) error {
	f.mu.Lock()
	f.Publicados = append(f.Publicados, pedidoID)
	f.mu.Unlock()
	if f.Processar != nil {
		// #nosec G118 -- simula o SQS: o processamento sobrevive à requisição que publicou.
		go func() {
			if err := f.Processar(context.Background(), pedidoID); err != nil && f.Erro != nil {
				f.Erro(pedidoID, err)
			}
		}()
	}
	return nil
}
