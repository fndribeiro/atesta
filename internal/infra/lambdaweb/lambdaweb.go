// Package lambdaweb roda um http.Handler comum dentro da Lambda, a partir
// dos eventos da Function URL. Assim o mesmo código roda local (make dev) e
// na nuvem, sem camada extra (paridade dev/prod do 12-factor).
package lambdaweb

import (
	"bytes"
	"context"
	"encoding/base64"
	"net/http"
	"strings"

	"github.com/aws/aws-lambda-go/events"
)

// Adaptar converte o handler em função da Lambda.
func Adaptar(h http.Handler) func(context.Context, events.LambdaFunctionURLRequest) (events.LambdaFunctionURLResponse, error) {
	return func(ctx context.Context, e events.LambdaFunctionURLRequest) (events.LambdaFunctionURLResponse, error) {
		req, err := requisicao(ctx, e)
		if err != nil {
			return events.LambdaFunctionURLResponse{StatusCode: http.StatusBadRequest}, nil
		}
		g := &gravador{cabecalhos: http.Header{}, status: http.StatusOK}
		h.ServeHTTP(g, req)
		return g.resposta(), nil
	}
}

func requisicao(ctx context.Context, e events.LambdaFunctionURLRequest) (*http.Request, error) {
	corpo := []byte(e.Body)
	if e.IsBase64Encoded {
		var err error
		if corpo, err = base64.StdEncoding.DecodeString(e.Body); err != nil {
			return nil, err
		}
	}
	caminho := e.RawPath
	if e.RawQueryString != "" {
		caminho += "?" + e.RawQueryString
	}
	req, err := http.NewRequestWithContext(ctx, e.RequestContext.HTTP.Method, caminho, bytes.NewReader(corpo))
	if err != nil {
		return nil, err
	}
	for nome, valor := range e.Headers {
		req.Header.Set(nome, valor)
	}
	if len(e.Cookies) > 0 {
		req.Header.Set("Cookie", strings.Join(e.Cookies, "; "))
	}
	req.Host = req.Header.Get("Host") // Header.Set já normalizou "host"/"Host"
	req.RemoteAddr = e.RequestContext.HTTP.SourceIP + ":0"
	req.RequestURI = caminho
	return req, nil
}

type gravador struct {
	cabecalhos http.Header
	status     int
	corpo      bytes.Buffer
	escrito    bool
}

func (g *gravador) Header() http.Header { return g.cabecalhos }

func (g *gravador) WriteHeader(status int) {
	if !g.escrito {
		g.status, g.escrito = status, true
	}
}

func (g *gravador) Write(b []byte) (int, error) {
	g.WriteHeader(http.StatusOK)
	return g.corpo.Write(b)
}

func (g *gravador) resposta() events.LambdaFunctionURLResponse {
	r := events.LambdaFunctionURLResponse{
		StatusCode:      g.status,
		Headers:         map[string]string{},
		Body:            base64.StdEncoding.EncodeToString(g.corpo.Bytes()),
		IsBase64Encoded: true,
		Cookies:         g.cabecalhos.Values("Set-Cookie"),
	}
	for nome, valores := range g.cabecalhos {
		if nome != "Set-Cookie" {
			r.Headers[nome] = strings.Join(valores, ", ")
		}
	}
	return r
}
