// Package web é o adaptador HTTP: páginas renderizadas no servidor
// (html/template escapa tudo por padrão) e um pouco de JS sem framework.
package web

import (
	"embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"html/template"
	"io/fs"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/fndribeiro/atesta/internal/aplicacao"
	"github.com/fndribeiro/atesta/internal/aplicacao/autenticacao"
	"github.com/fndribeiro/atesta/internal/aplicacao/emissao"
	"github.com/fndribeiro/atesta/internal/aplicacao/perfil"
	"github.com/fndribeiro/atesta/internal/dominio/advogado"
	"github.com/fndribeiro/atesta/internal/dominio/documento"
	"github.com/fndribeiro/atesta/internal/dominio/pedido"
)

//go:embed modelos/*.html
var modelosFS embed.FS

//go:embed estaticos
var estaticosFS embed.FS

const limiteFormulario = 64 << 10

// Servidor reúne os casos de uso expostos na web.
type Servidor struct {
	Autenticacao  *autenticacao.Servico
	Emissao       *emissao.Servico
	Perfil        *perfil.Servico
	Catalogo      *aplicacao.Catalogo
	Log           *slog.Logger
	URLBase       string
	SegredoOrigem string

	paginas map[string]*template.Template
}

// Rotas monta o roteador com os middlewares.
func (s *Servidor) Rotas() (http.Handler, error) {
	if err := s.carregarModelos(); err != nil {
		return nil, err
	}
	estaticos, err := fs.Sub(estaticosFS, "estaticos")
	if err != nil {
		return nil, err
	}

	mux := http.NewServeMux()
	mux.Handle("GET /estaticos/", cacheLongo(http.StripPrefix("/estaticos/", http.FileServerFS(estaticos))))
	mux.HandleFunc("GET /saude", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("ok")) })
	mux.HandleFunc("GET /{$}", s.inicio)

	mux.HandleFunc("GET /entrar", s.formularioEntrar)
	mux.HandleFunc("POST /entrar", s.solicitarLink)
	mux.HandleFunc("GET /entrar/confirmar", s.formularioConfirmar)
	mux.HandleFunc("POST /entrar/confirmar", s.confirmarLink)
	mux.HandleFunc("POST /sair", s.sair)

	mux.Handle("GET /emitir", s.autenticado(s.formularioEmitir))
	mux.Handle("POST /emitir", s.autenticado(s.emitir))
	mux.Handle("GET /desafios/{codigo}", s.autenticado(s.novoDesafio))
	mux.Handle("GET /pedidos", s.autenticado(s.listarPedidos))
	mux.Handle("GET /pedidos/{id}", s.autenticado(s.verPedido))
	mux.Handle("GET /guia", s.autenticado(s.guia))
	mux.Handle("GET /conectores", s.autenticado(s.formularioConectores))
	mux.Handle("POST /conectores", s.autenticado(s.salvarConectores))

	protecaoCSRF := http.NewCrossOriginProtection()
	if err := protecaoCSRF.AddTrustedOrigin(s.URLBase); err != nil {
		return nil, err
	}
	var h http.Handler = mux
	h = protecaoCSRF.Handler(h)
	h = cabecalhosSeguranca(s.https(), h)
	h = origemVerificada(s.SegredoOrigem, h)
	h = registrar(s.Log, h)
	return h, nil
}

func (s *Servidor) https() bool { return strings.HasPrefix(s.URLBase, "https://") }

func cacheLongo(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "public, max-age=3600")
		h.ServeHTTP(w, r)
	})
}

// --- sessão

func (s *Servidor) nomeCookie() string {
	if s.https() {
		return "__Host-sessao" // exige Secure, Path=/ e nenhum Domain
	}
	return "sessao"
}

func (s *Servidor) gravarSessao(w http.ResponseWriter, valor string, validade time.Duration) {
	// #nosec G124 -- Secure é true sempre que a URL base é https; só fica false em dev (http://localhost).
	http.SetCookie(w, &http.Cookie{
		Name: s.nomeCookie(), Value: valor, Path: "/", MaxAge: int(validade.Seconds()),
		HttpOnly: true, Secure: s.https(), SameSite: http.SameSiteLaxMode,
	})
}

func (s *Servidor) autenticado(h func(http.ResponseWriter, *http.Request, advogado.Advogado)) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie(s.nomeCookie())
		if err != nil {
			http.Redirect(w, r, "/entrar", http.StatusSeeOther)
			return
		}
		adv, err := s.Autenticacao.Autenticar(r.Context(), c.Value)
		if errors.Is(err, autenticacao.ErrSessaoInvalida) {
			s.gravarSessao(w, "", -time.Second)
			http.Redirect(w, r, "/entrar", http.StatusSeeOther)
			return
		}
		if err != nil {
			s.erroInterno(w, r, err)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		h(w, r, adv)
	})
}

// --- páginas públicas

func (s *Servidor) inicio(w http.ResponseWriter, r *http.Request) {
	if _, err := r.Cookie(s.nomeCookie()); err == nil {
		http.Redirect(w, r, "/emitir", http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, "/entrar", http.StatusSeeOther)
}

func (s *Servidor) formularioEntrar(w http.ResponseWriter, r *http.Request) {
	s.renderizar(w, r, http.StatusOK, "entrar", dados{"Titulo": "Entrar"})
}

func (s *Servidor) solicitarLink(w http.ResponseWriter, r *http.Request) {
	if !s.lerFormulario(w, r) {
		return
	}
	email := r.PostFormValue("email")
	err := s.Autenticacao.SolicitarLink(r.Context(), email, s.ipCliente(r))
	switch {
	case errors.Is(err, advogado.ErrEmailInvalido):
		s.renderizar(w, r, http.StatusUnprocessableEntity, "entrar", dados{"Titulo": "Entrar", "Email": email, "Erro": "Confira o e-mail digitado."})
	case errors.Is(err, autenticacao.ErrMuitasTentativas):
		s.renderizar(w, r, http.StatusTooManyRequests, "entrar", dados{"Titulo": "Entrar", "Email": email, "Erro": "Muitos pedidos de link. Aguarde alguns minutos e confira sua caixa de entrada."})
	case err != nil:
		s.erroInterno(w, r, err)
	default:
		s.renderizar(w, r, http.StatusOK, "link-enviado", dados{"Titulo": "Confira seu e-mail", "Email": email})
	}
}

// formularioConfirmar não consome o token: scanners de e-mail abrem links
// sozinhos. Só o POST (clique humano) entra.
func (s *Servidor) formularioConfirmar(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	s.renderizar(w, r, http.StatusOK, "confirmar", dados{"Titulo": "Entrar", "Token": r.URL.Query().Get("token")})
}

func (s *Servidor) confirmarLink(w http.ResponseWriter, r *http.Request) {
	if !s.lerFormulario(w, r) {
		return
	}
	sessao, _, err := s.Autenticacao.ConfirmarLink(r.Context(), r.PostFormValue("token"))
	if errors.Is(err, autenticacao.ErrLinkInvalido) {
		s.renderizar(w, r, http.StatusUnauthorized, "entrar", dados{"Titulo": "Entrar", "Erro": "Este link expirou ou já foi usado. Peça um novo abaixo."})
		return
	}
	if err != nil {
		s.erroInterno(w, r, err)
		return
	}
	s.gravarSessao(w, sessao, autenticacao.ValidadeSessao)
	http.Redirect(w, r, "/emitir", http.StatusSeeOther)
}

func (s *Servidor) sair(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(s.nomeCookie()); err == nil {
		_ = s.Autenticacao.Encerrar(r.Context(), c.Value)
	}
	s.gravarSessao(w, "", -time.Second)
	http.Redirect(w, r, "/entrar", http.StatusSeeOther)
}

// --- emissão

type desafioTela struct {
	Codigo, Nome, Token string
	Imagem, Audio       template.URL
	TemAudio            bool
	ExpiraEm            int64
}

// telaDesafio monta o captcha para a página. O áudio (~470 KB) só vai junto
// quando pedido (botão "Ouvir"), para a tela principal carregar rápido no 4G.
func (s *Servidor) telaDesafio(d aplicacao.Desafio, comAudio bool) desafioTela {
	nome := d.CodigoPorta
	if c, ok := s.Catalogo.Buscar(d.CodigoPorta); ok {
		nome = c.Nome()
	}
	t := desafioTela{
		Codigo: d.CodigoPorta, Nome: nome, Token: d.Token, ExpiraEm: d.ExpiraEm.UnixMilli(), TemAudio: len(d.Audio) > 0,
		// Seguro: o conteúdo é base64 gerado aqui, não texto do usuário.
		Imagem: template.URL("data:" + d.TipoImagem + ";base64," + base64.StdEncoding.EncodeToString(d.Imagem)), // #nosec G203
	}
	if comAudio && len(d.Audio) > 0 {
		t.Audio = template.URL("data:" + d.TipoAudio + ";base64," + base64.StdEncoding.EncodeToString(d.Audio)) // #nosec G203
	}
	return t
}

func (s *Servidor) dadosEmitir(r *http.Request, adv advogado.Advogado, documentoDigitado, erro string) dados {
	prep := s.Emissao.Preparar(r.Context(), adv)
	desafios := make([]desafioTela, len(prep.Desafios))
	for i, d := range prep.Desafios {
		desafios[i] = s.telaDesafio(d, false)
	}
	return dados{
		"Titulo": "Emitir certidões", "Advogado": adv, "Conectores": prep.Conectores,
		"Desafios": desafios, "Indisponiveis": s.nomes(prep.Indisponiveis), "Limitado": prep.Limitado,
		"Documento": documentoDigitado, "Erro": erro,
	}
}

// formularioEmitir mostra o guia enquanto não houver conector ativo (é o caso
// do primeiro acesso: a conta nasce sem conectores).
func (s *Servidor) formularioEmitir(w http.ResponseWriter, r *http.Request, adv advogado.Advogado) {
	if len(s.Catalogo.Ativos(adv.ConectoresAtivos)) == 0 {
		s.guia(w, r, adv)
		return
	}
	s.renderizar(w, r, http.StatusOK, "emitir", s.dadosEmitir(r, adv, "", ""))
}

func (s *Servidor) emitir(w http.ResponseWriter, r *http.Request, adv advogado.Advogado) {
	if !s.lerFormulario(w, r) {
		return
	}
	doc := r.PostFormValue("documento")
	respostas := map[string]aplicacao.RespostaDesafio{}
	for _, c := range s.Catalogo.Ativos(adv.ConectoresAtivos) {
		if token := r.PostFormValue("token-" + c.Codigo()); token != "" {
			respostas[c.Codigo()] = aplicacao.RespostaDesafio{Token: token, Resposta: r.PostFormValue("resposta-" + c.Codigo())}
		}
	}

	p, err := s.Emissao.Solicitar(r.Context(), adv, emissao.Entrada{Documento: doc, Respostas: respostas})
	var erroDesafio *emissao.ErroDesafio
	switch {
	case errors.Is(err, documento.ErrInvalido):
		s.renderizar(w, r, http.StatusUnprocessableEntity, "emitir", s.dadosEmitir(r, adv, doc, "CPF ou CNPJ inválido. Confira os números."))
	case errors.As(err, &erroDesafio):
		msg := "Os caracteres não conferem ou o tempo expirou. Digite os da nova imagem."
		s.renderizar(w, r, http.StatusUnprocessableEntity, "emitir", s.dadosEmitir(r, adv, doc, msg))
	case errors.Is(err, emissao.ErrSemConectoresAtivos):
		http.Redirect(w, r, "/guia", http.StatusSeeOther)
	case errors.Is(err, emissao.ErrMuitasChamadas):
		s.renderizar(w, r, http.StatusTooManyRequests, "emitir", s.dadosEmitir(r, adv, doc, "Muitas consultas na última hora. Aguarde alguns minutos."))
	case err != nil:
		s.erroInterno(w, r, err)
	default:
		// #nosec G710 -- caminho relativo fixo; o ID é gerado pelo servidor (crypto/rand), não vem do usuário.
		http.Redirect(w, r, "/pedidos/"+p.ID, http.StatusSeeOther)
	}
}

func (s *Servidor) novoDesafio(w http.ResponseWriter, r *http.Request, adv advogado.Advogado) {
	d, err := s.Emissao.NovoDesafio(r.Context(), adv, r.PathValue("codigo"))
	if errors.Is(err, aplicacao.ErrNaoEncontrado) {
		http.NotFound(w, r)
		return
	}
	if errors.Is(err, emissao.ErrMuitasChamadas) {
		http.Error(w, err.Error(), http.StatusTooManyRequests)
		return
	}
	if err != nil {
		s.Log.WarnContext(r.Context(), "novo captcha falhou", "erro", err)
		http.Error(w, "portal indisponível", http.StatusBadGateway)
		return
	}
	t := s.telaDesafio(d, r.URL.Query().Has("audio"))
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"token": t.Token, "imagem": t.Imagem, "audio": t.Audio, "expiraEm": t.ExpiraEm})
}

// --- pedidos

func (s *Servidor) listarPedidos(w http.ResponseWriter, r *http.Request, adv advogado.Advogado) {
	pedidos, err := s.Emissao.Listar(r.Context(), adv, 20)
	if err != nil {
		s.erroInterno(w, r, err)
		return
	}
	s.renderizar(w, r, http.StatusOK, "pedidos", dados{"Titulo": "Pedidos", "Advogado": adv, "Pedidos": pedidos})
}

func (s *Servidor) verPedido(w http.ResponseWriter, r *http.Request, adv advogado.Advogado) {
	p, err := s.Emissao.Buscar(r.Context(), adv, r.PathValue("id"))
	if errors.Is(err, aplicacao.ErrNaoEncontrado) {
		s.renderizar(w, r, http.StatusNotFound, "erro", dados{"Titulo": "Não encontrado", "Advogado": adv, "Mensagem": "Pedido não encontrado."})
		return
	}
	if err != nil {
		s.erroInterno(w, r, err)
		return
	}
	s.renderizar(w, r, http.StatusOK, "pedido", dados{"Titulo": "Pedido", "Advogado": adv, "Pedido": p, "Atualizar": p.EnviadoEm == nil})
}

// --- conectores

func (s *Servidor) formularioConectores(w http.ResponseWriter, r *http.Request, adv advogado.Advogado) {
	s.renderizar(w, r, http.StatusOK, "conectores", s.dadosConectores(adv, false))
}

func (s *Servidor) salvarConectores(w http.ResponseWriter, r *http.Request, adv advogado.Advogado) {
	if !s.lerFormulario(w, r) {
		return
	}
	if r.PostFormValue("origem") == "guia" && len(r.PostForm["conector"]) == 0 {
		d := s.dadosGuia(adv)
		d["Erro"] = "Escolha ao menos um portal para continuar."
		s.renderizar(w, r, http.StatusUnprocessableEntity, "guia", d)
		return
	}
	adv, err := s.Perfil.ConfigurarConectores(r.Context(), adv, r.PostForm["conector"])
	if errors.Is(err, perfil.ErrConectorInexistente) {
		http.Error(w, "conector inexistente", http.StatusBadRequest)
		return
	}
	if err != nil {
		s.erroInterno(w, r, err)
		return
	}
	// Vindo do guia, segue direto para a primeira emissão (menos cliques).
	if r.PostFormValue("origem") == "guia" && len(adv.ConectoresAtivos) > 0 {
		http.Redirect(w, r, "/emitir", http.StatusSeeOther)
		return
	}
	s.renderizar(w, r, http.StatusOK, "conectores", s.dadosConectores(adv, true))
}

// guia explica como configurar e usar o primeiro conector.
func (s *Servidor) guia(w http.ResponseWriter, r *http.Request, adv advogado.Advogado) {
	s.renderizar(w, r, http.StatusOK, "guia", s.dadosGuia(adv))
}

func (s *Servidor) dadosGuia(adv advogado.Advogado) dados {
	d := s.dadosConectores(adv, false)
	d["Titulo"] = "Guia"
	d["PrimeiroAcesso"] = len(s.Catalogo.Ativos(adv.ConectoresAtivos)) == 0
	return d
}

type conectorTela struct {
	Codigo, Nome   string
	Ativo, Captcha bool
}

func (s *Servidor) dadosConectores(adv advogado.Advogado, salvo bool) dados {
	var lista []conectorTela
	for _, c := range s.Catalogo.Listar() {
		lista = append(lista, conectorTela{
			Codigo: c.Codigo(), Nome: c.Nome(),
			Ativo:   contem(adv.ConectoresAtivos, c.Codigo()),
			Captcha: c.Desafio() == aplicacao.DesafioCaptcha,
		})
	}
	return dados{"Titulo": "Conectores", "Advogado": adv, "Conectores": lista, "Salvo": salvo}
}

// --- utilidades

type dados map[string]any

func (s *Servidor) lerFormulario(w http.ResponseWriter, r *http.Request) bool {
	r.Body = http.MaxBytesReader(w, r.Body, limiteFormulario)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "formulário inválido", http.StatusBadRequest)
		return false
	}
	return true
}

func (s *Servidor) erroInterno(w http.ResponseWriter, r *http.Request, err error) {
	s.Log.ErrorContext(r.Context(), "erro interno", "caminho", r.URL.Path, "erro", err)
	s.renderizar(w, r, http.StatusInternalServerError, "erro", dados{"Titulo": "Erro", "Mensagem": "Algo deu errado do nosso lado. Tente de novo em instantes."})
}

func (s *Servidor) nomes(codigos []string) []string {
	var nomes []string
	for _, codigo := range codigos {
		if c, ok := s.Catalogo.Buscar(codigo); ok {
			nomes = append(nomes, c.Nome())
		}
	}
	return nomes
}

func contem(lista []string, valor string) bool {
	for _, v := range lista {
		if v == valor {
			return true
		}
	}
	return false
}

var fusoBrasilia = time.FixedZone("BRT", -3*60*60)

var funcoes = template.FuncMap{
	"dataHora": func(t time.Time) string { return t.In(fusoBrasilia).Format("02/01/2006 15:04") },
	"situacao": func(s pedido.Situacao) string {
		return map[pedido.Situacao]string{pedido.Pendente: "Emitindo…", pedido.Emitida: "Emitida", pedido.Falhou: "Falhou"}[s]
	},
	"nomeConector": func(c *aplicacao.Catalogo, codigo string) string {
		if conector, ok := c.Buscar(codigo); ok {
			return conector.Nome()
		}
		return codigo
	},
}

func (s *Servidor) carregarModelos() error {
	paginas := []string{"entrar", "link-enviado", "confirmar", "emitir", "pedido", "pedidos", "conectores", "guia", "erro"}
	s.paginas = make(map[string]*template.Template, len(paginas))
	for _, p := range paginas {
		t, err := template.New("base.html").Funcs(funcoes).ParseFS(modelosFS, "modelos/base.html", "modelos/"+p+".html")
		if err != nil {
			return err
		}
		s.paginas[p] = t
	}
	return nil
}

func (s *Servidor) renderizar(w http.ResponseWriter, r *http.Request, status int, pagina string, d dados) {
	d["Catalogo"] = s.Catalogo
	t, ok := s.paginas[pagina]
	if !ok {
		s.Log.ErrorContext(r.Context(), "página inexistente", "pagina", pagina)
		http.Error(w, "erro interno", http.StatusInternalServerError)
		return
	}
	var b strings.Builder
	if err := t.Execute(&b, d); err != nil {
		s.Log.ErrorContext(r.Context(), "falha ao renderizar", "pagina", pagina, "erro", err)
		http.Error(w, "erro interno", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write([]byte(b.String()))
}
