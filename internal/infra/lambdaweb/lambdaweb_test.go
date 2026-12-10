package lambdaweb_test

import (
	"context"
	"encoding/base64"
	"io"
	"net/http"
	"testing"

	"github.com/aws/aws-lambda-go/events"

	"github.com/fndribeiro/atesta/internal/infra/lambdaweb"
)

// Risco: perder cookie de sessão, corpo de formulário ou query na tradução
// entre a Function URL e o net/http (login quebra só em produção).
func TestAdaptar_IdaEVolta(t *testing.T) {
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		corpo, _ := io.ReadAll(r.Body)
		c, _ := r.Cookie("sessao")
		if r.Method != "POST" || r.URL.Path != "/emitir" || r.URL.Query().Get("x") != "1" ||
			string(corpo) != "documento=1" || r.Host != "atesta.app" || c == nil || c.Value != "abc" || r.Header.Get("Content-Type") != "application/x-www-form-urlencoded" {
			t.Errorf("requisição traduzida errado: %s %s %q cookie=%v", r.Method, r.URL, corpo, c)
		}
		http.SetCookie(w, &http.Cookie{Name: "a", Value: "1"})
		http.SetCookie(w, &http.Cookie{Name: "b", Value: "2"})
		w.Header().Set("Location", "/pedidos/1")
		w.WriteHeader(http.StatusSeeOther)
		_, _ = w.Write([]byte("\x00binário"))
	})

	resp, err := lambdaweb.Adaptar(h)(context.Background(), events.LambdaFunctionURLRequest{
		RawPath: "/emitir", RawQueryString: "x=1",
		Headers:         map[string]string{"content-type": "application/x-www-form-urlencoded", "Host": "atesta.app"},
		Cookies:         []string{"sessao=abc", "outro=z"},
		Body:            base64.StdEncoding.EncodeToString([]byte("documento=1")),
		IsBase64Encoded: true,
		RequestContext:  events.LambdaFunctionURLRequestContext{HTTP: events.LambdaFunctionURLRequestContextHTTPDescription{Method: "POST", SourceIP: "1.2.3.4"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	corpo, _ := base64.StdEncoding.DecodeString(resp.Body)
	if resp.StatusCode != 303 || resp.Headers["Location"] != "/pedidos/1" || len(resp.Cookies) != 2 || string(corpo) != "\x00binário" {
		t.Errorf("resposta traduzida errado: %+v", resp)
	}
}
