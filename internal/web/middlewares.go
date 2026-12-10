package web

import (
	"crypto/subtle"
	"log/slog"
	"net"
	"net/http"
	"runtime/debug"
	"time"
)

// cabecalhosSeguranca aplica os cabeçalhos recomendados pela OWASP. O
// Referrer-Policy no-referrer impede que o token do link mágico vaze.
func cabecalhosSeguranca(https bool, proximo http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self' data:; "+
			"media-src data:; connect-src 'self'; manifest-src 'self'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=(), payment=()")
		h.Set("Cross-Origin-Opener-Policy", "same-origin")
		if https {
			h.Set("Strict-Transport-Security", "max-age=63072000; includeSubDomains")
		}
		proximo.ServeHTTP(w, r)
	})
}

// origemVerificada só aceita requisições vindas do CloudFront, que injeta um
// cabeçalho secreto. Sem segredo configurado (dev), não filtra.
func origemVerificada(segredo string, proximo http.Handler) http.Handler {
	if segredo == "" {
		return proximo
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if subtle.ConstantTimeCompare([]byte(r.Header.Get(CabecalhoOrigem)), []byte(segredo)) != 1 {
			http.Error(w, "acesso direto não permitido", http.StatusForbidden)
			return
		}
		proximo.ServeHTTP(w, r)
	})
}

// CabecalhoOrigem é o cabeçalho que o CloudFront envia com o segredo.
const CabecalhoOrigem = "X-Atesta-Origem"

type gravadorStatus struct {
	http.ResponseWriter
	status int
}

func (g *gravadorStatus) WriteHeader(status int) {
	g.status = status
	g.ResponseWriter.WriteHeader(status)
}

// registrar loga método, caminho (sem query: tokens e documentos ficam fora
// dos logs), status e duração; e transforma panics em 500.
func registrar(log *slog.Logger, proximo http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		inicio := time.Now()
		g := &gravadorStatus{ResponseWriter: w, status: http.StatusOK}
		defer func() {
			if p := recover(); p != nil {
				log.ErrorContext(r.Context(), "panic", "erro", p, "pilha", string(debug.Stack()))
				http.Error(g, "erro interno", http.StatusInternalServerError)
			}
			log.InfoContext(r.Context(), "http", "metodo", r.Method, "caminho", r.URL.Path,
				"status", g.status, "duracao_ms", time.Since(inicio).Milliseconds())
		}()
		proximo.ServeHTTP(g, r)
	})
}

// ipCliente usa o cabeçalho do CloudFront (só confiável porque origemVerificada
// garante que a requisição passou por ele); senão, o endereço da conexão.
func (s *Servidor) ipCliente(r *http.Request) string {
	if s.SegredoOrigem != "" {
		if v := r.Header.Get("CloudFront-Viewer-Address"); v != "" {
			if host, _, err := net.SplitHostPort(v); err == nil {
				return host
			}
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}
