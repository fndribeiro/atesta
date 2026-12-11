package web_test

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/gatolegal/atesta/internal/aplicacao"
	"github.com/gatolegal/atesta/internal/aplicacao/autenticacao"
	"github.com/gatolegal/atesta/internal/aplicacao/emissao"
	"github.com/gatolegal/atesta/internal/aplicacao/perfil"
	"github.com/gatolegal/atesta/internal/aplicacao/testes"
	"github.com/gatolegal/atesta/internal/dominio/advogado"
	"github.com/gatolegal/atesta/internal/infra/memoria"
	"github.com/gatolegal/atesta/internal/web"
)

type ambiente struct {
	srv   *httptest.Server
	caixa *memoria.Caixa
	tst   *testes.ConectorFalso
}

func novoAmbiente(t *testing.T, segredoOrigem string) *ambiente {
	t.Helper()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	banco := memoria.NovoBanco(time.Now)
	caixa := &memoria.Caixa{}
	tst := &testes.ConectorFalso{Cod: "tst", ComDesafio: true}
	cat := aplicacao.NovoCatalogo(tst)
	emi := &emissao.Servico{
		Catalogo: cat, Pedidos: banco.Pedidos(), Advogados: banco, Armazenamento: banco.Arquivos(),
		Fila: &memoria.Fila{}, Mensageiro: caixa, Limitador: banco, Agora: time.Now, NovoID: aplicacao.NovoID, Log: log, Tentativas: 1,
	}
	a := &ambiente{caixa: caixa, tst: tst}
	for _, email := range []string{"ana@adv.br", "bia@adv.br"} { // cadastro fechado
		adv, _ := advogado.Novo(aplicacao.NovoID(), email, cat.Codigos(), time.Now())
		_ = banco.Criar(context.Background(), adv)
	}
	nova, _ := advogado.Novo(aplicacao.NovoID(), "nova@adv.br", nil, time.Now()) // como sai de cmd/cadastrar
	_ = banco.Criar(context.Background(), nova)
	a.srv = httptest.NewUnstartedServer(nil)
	urlBase := "http://" + a.srv.Listener.Addr().String()
	s := &web.Servidor{
		Autenticacao: &autenticacao.Servico{
			Advogados: banco, Tokens: banco.Tokens(), Sessoes: banco.Sessoes(), Limitador: banco,
			Mensageiro: caixa, Agora: time.Now, URLBase: urlBase,
		},
		Emissao: emi, Perfil: &perfil.Servico{Advogados: banco, Catalogo: cat}, Catalogo: cat,
		Log: log, URLBase: urlBase, SegredoOrigem: segredoOrigem,
	}
	h, err := s.Rotas()
	if err != nil {
		t.Fatal(err)
	}
	a.srv.Config.Handler = h
	a.srv.Start()
	t.Cleanup(a.srv.Close)
	return a
}

// cliente simula um navegador: guarda cookies, não segue redirecionamentos
// e manda os cabeçalhos Sec-Fetch-Site que os navegadores atuais enviam.
type cliente struct {
	http   *http.Client
	base   string
	origem string
}

func (a *ambiente) cliente(t *testing.T) *cliente {
	jar, _ := cookiejar.New(nil)
	return &cliente{
		http: &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
		base: a.srv.URL, origem: "same-origin",
	}
}

func (c *cliente) get(t *testing.T, caminho string) (*http.Response, string) {
	t.Helper()
	req, _ := http.NewRequest(http.MethodGet, c.base+caminho, nil)
	return c.fazer(t, req)
}

func (c *cliente) post(t *testing.T, caminho string, form url.Values) (*http.Response, string) {
	t.Helper()
	req, _ := http.NewRequest(http.MethodPost, c.base+caminho, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Sec-Fetch-Site", c.origem)
	return c.fazer(t, req)
}

func (c *cliente) fazer(t *testing.T, req *http.Request) (*http.Response, string) {
	t.Helper()
	resp, err := c.http.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	corpo, _ := io.ReadAll(resp.Body)
	return resp, string(corpo)
}

var regexLink = regexp.MustCompile(`(/entrar/confirmar\?token=[^\s]+)`)

func (a *ambiente) entrar(t *testing.T, c *cliente) {
	t.Helper()
	a.entrarComo(t, c, "ana@adv.br")
}

func (a *ambiente) entrarComo(t *testing.T, c *cliente, email string) {
	t.Helper()
	c.post(t, "/entrar", url.Values{"email": {email}})
	msgs := a.caixa.Todas()
	link := regexLink.FindString(msgs[len(msgs)-1].Texto)
	u, _ := url.Parse(link)
	resp, _ := c.post(t, "/entrar/confirmar", url.Values{"token": {u.Query().Get("token")}})
	if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != "/emitir" {
		t.Fatalf("login falhou: %d %s", resp.StatusCode, resp.Header.Get("Location"))
	}
}

func TestFluxoCompleto_LoginEmissaoComCaptcha(t *testing.T) {
	a := novoAmbiente(t, "")
	c := a.cliente(t)
	a.entrar(t, c)

	resp, html := c.get(t, "/emitir")
	if resp.StatusCode != 200 || !strings.Contains(html, `name="token-tst" value="tok-tst"`) {
		t.Fatalf("tela de emissão sem captcha: %d", resp.StatusCode)
	}
	resp, _ = c.post(t, "/emitir", url.Values{"documento": {"529.982.247-25"}, "token-tst": {"tok-tst"}, "resposta-tst": {"abc123"}})
	if resp.StatusCode != http.StatusSeeOther || !strings.HasPrefix(resp.Header.Get("Location"), "/pedidos/") {
		t.Fatalf("emissão: %d %s", resp.StatusCode, resp.Header.Get("Location"))
	}
	if r := a.tst.Respostas(); len(r) != 1 || r[0].Resposta != "abc123" || r[0].Token != "tok-tst" {
		t.Errorf("captcha não chegou ao conector: %+v", r)
	}
	_, html = c.get(t, resp.Header.Get("Location"))
	if !strings.Contains(html, "529********-25") || strings.Contains(html, "529.982.247-25") {
		t.Error("tela do pedido deve mostrar o documento mascarado")
	}
}

func TestPaginasProtegidas_RedirecionamParaLogin(t *testing.T) {
	a := novoAmbiente(t, "")
	c := a.cliente(t)
	for _, caminho := range []string{"/emitir", "/pedidos", "/conectores", "/pedidos/x", "/desafios/tst"} {
		resp, _ := c.get(t, caminho)
		if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != "/entrar" {
			t.Errorf("GET %s sem sessão = %d %s", caminho, resp.StatusCode, resp.Header.Get("Location"))
		}
	}
	resp, _ := c.post(t, "/emitir", url.Values{"documento": {"529.982.247-25"}})
	if resp.StatusCode != http.StatusSeeOther {
		t.Errorf("POST /emitir sem sessão = %d", resp.StatusCode)
	}
}

// Risco: um site malicioso dispara emissões ou troca conectores em nome do
// advogado logado (CSRF).
func TestCSRF_RecusaPostDeOutroSite(t *testing.T) {
	a := novoAmbiente(t, "")
	c := a.cliente(t)
	a.entrar(t, c)
	c.origem = "cross-site"
	resp, _ := c.post(t, "/conectores", url.Values{})
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("POST cross-site = %d; esperado 403", resp.StatusCode)
	}
}

// Risco: antivírus/scanner de e-mail abre o link e gasta o token antes do advogado.
func TestLinkMagico_GETNaoConsome(t *testing.T) {
	a := novoAmbiente(t, "")
	c := a.cliente(t)
	c.post(t, "/entrar", url.Values{"email": {"ana@adv.br"}})
	link := regexLink.FindString(a.caixa.Todas()[0].Texto)

	scanner := a.cliente(t)
	scanner.get(t, link)
	scanner.get(t, link)

	u, _ := url.Parse(link)
	resp, _ := c.post(t, "/entrar/confirmar", url.Values{"token": {u.Query().Get("token")}})
	if resp.StatusCode != http.StatusSeeOther {
		t.Errorf("link deveria continuar válido depois de GETs: %d", resp.StatusCode)
	}
}

// Risco: XSS refletido pelo campo de documento ou pelo e-mail.
func TestXSS_EntradaEscapada(t *testing.T) {
	a := novoAmbiente(t, "")
	c := a.cliente(t)
	_, html := c.post(t, "/entrar", url.Values{"email": {`"><script>alert(1)</script>`}})
	if strings.Contains(html, "<script>alert(1)</script>") {
		t.Error("e-mail refletido sem escape")
	}
	a.entrar(t, c)
	_, html = c.post(t, "/emitir", url.Values{"documento": {`<img src=x onerror=alert(1)>`}, "token-tst": {"t"}, "resposta-tst": {"r"}})
	if strings.Contains(html, "<img src=x") {
		t.Error("documento refletido sem escape")
	}
}

// Risco: IDOR pela URL do pedido.
func TestPedidoDeOutroAdvogado_404(t *testing.T) {
	a := novoAmbiente(t, "")
	dono := a.cliente(t)
	a.entrar(t, dono)
	resp, _ := dono.post(t, "/emitir", url.Values{"documento": {"529.982.247-25"}, "token-tst": {"t"}, "resposta-tst": {"r"}})
	caminho := resp.Header.Get("Location")

	intruso := a.cliente(t)
	intruso.post(t, "/entrar", url.Values{"email": {"bia@adv.br"}})
	msgs := a.caixa.Todas()
	u, _ := url.Parse(regexLink.FindString(msgs[len(msgs)-1].Texto))
	intruso.post(t, "/entrar/confirmar", url.Values{"token": {u.Query().Get("token")}})

	resp, html := intruso.get(t, caminho)
	if resp.StatusCode != http.StatusNotFound || strings.Contains(html, "529") {
		t.Errorf("intruso viu o pedido: %d", resp.StatusCode)
	}
}

func TestCabecalhosDeSeguranca(t *testing.T) {
	a := novoAmbiente(t, "")
	resp, _ := a.cliente(t).get(t, "/entrar")
	for cabecalho, contem := range map[string]string{
		"Content-Security-Policy": "frame-ancestors 'none'",
		"X-Content-Type-Options":  "nosniff",
		"Referrer-Policy":         "no-referrer",
	} {
		if !strings.Contains(resp.Header.Get(cabecalho), contem) {
			t.Errorf("%s = %q", cabecalho, resp.Header.Get(cabecalho))
		}
	}
}

// Risco: a assinatura "powered by Gato Legal" sumir ou quebrar nas telas da
// plataforma (texto fora do rodapé, imagem fora do embed ou barrada pela CSP).
func TestAssinaturaGatoLegal_VisivelEServida(t *testing.T) {
	a := novoAmbiente(t, "")
	c := a.cliente(t)
	resp, corpo := c.get(t, "/entrar")
	for _, trecho := range []string{"powered by", `src="/estaticos/gatolegal.png"`, `alt="Gato Legal"`} {
		if !strings.Contains(corpo, trecho) {
			t.Errorf("rodapé sem %s", trecho)
		}
	}
	if csp := resp.Header.Get("Content-Security-Policy"); !strings.Contains(csp, "img-src 'self'") {
		t.Errorf("CSP não libera imagens próprias: %q", csp)
	}
	resp, _ = c.get(t, "/estaticos/gatolegal.png")
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "image/png" {
		t.Fatalf("logo: status %d, tipo %q", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
}

// Risco: acesso direto à Function URL, pulando o CloudFront (e o WAF futuro).
func TestOrigemVerificada(t *testing.T) {
	a := novoAmbiente(t, "segredo-do-cloudfront")
	req, _ := http.NewRequestWithContext(context.Background(), http.MethodGet, a.srv.URL+"/entrar", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("sem cabeçalho de origem = %d; esperado 403", resp.StatusCode)
	}
	req.Header.Set(web.CabecalhoOrigem, "segredo-do-cloudfront")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Errorf("com cabeçalho de origem = %d; esperado 200", resp.StatusCode)
	}
}

// Risco: advogado novo (conta sem conectores) cai numa tela vazia e não sabe
// o que fazer; ou o guia ativa portais que ele não escolheu.
func TestPrimeiroAcesso_GuiaLevaAPrimeiraEmissao(t *testing.T) {
	a := novoAmbiente(t, "")
	c := a.cliente(t)
	a.entrarComo(t, c, "nova@adv.br")

	resp, html := c.get(t, "/emitir")
	if resp.StatusCode != 200 || !strings.Contains(html, "Bem-vindo ao Atesta") || strings.Contains(html, "checked") {
		t.Fatalf("primeiro acesso deveria mostrar o guia sem portais pré-marcados: %d", resp.StatusCode)
	}

	resp, html = c.post(t, "/conectores", url.Values{"origem": {"guia"}})
	if resp.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(html, "Escolha ao menos um portal") {
		t.Errorf("guia sem escolha: %d", resp.StatusCode)
	}

	resp, _ = c.post(t, "/conectores", url.Values{"origem": {"guia"}, "conector": {"tst"}})
	if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != "/emitir" {
		t.Fatalf("ativar pelo guia deveria seguir para a emissão: %d %s", resp.StatusCode, resp.Header.Get("Location"))
	}
	_, html = c.get(t, "/emitir")
	if !strings.Contains(html, `name="token-tst"`) {
		t.Error("depois do guia, a tela de emissão deveria trazer o captcha do conector ativado")
	}
	_, html = c.get(t, "/guia")
	if !strings.Contains(html, "Guia do Atesta") {
		t.Error("guia deve continuar acessível pelo menu depois do primeiro acesso")
	}
}
