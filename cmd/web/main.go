// Comando web: servidor HTTP. Local, escuta na porta configurada; na Lambda
// (AWS_LAMBDA_RUNTIME_API definido), atende os eventos da Function URL.
package main

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/aws/aws-lambda-go/lambda"

	"github.com/fndribeiro/atesta/internal/infra/lambdaweb"
	"github.com/fndribeiro/atesta/internal/montagem"
)

func main() {
	cfg, err := montagem.Configuracao(context.Background())
	log := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: cfg.NivelLog}))
	if err != nil {
		log.Error("configuração inválida", "erro", err)
		os.Exit(1)
	}
	ctx, parar := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer parar()

	app, err := montagem.Montar(ctx, cfg, log)
	if err != nil {
		log.Error("falha ao iniciar", "erro", err)
		os.Exit(1)
	}

	if os.Getenv("AWS_LAMBDA_RUNTIME_API") != "" {
		lambda.Start(lambdaweb.Adaptar(app.Web))
		return
	}

	srv := &http.Server{
		Addr: net.JoinHostPort(cfg.Endereco, cfg.Porta), Handler: app.Web,
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second,
		WriteTimeout: 60 * time.Second, IdleTimeout: 60 * time.Second,
	}
	go func() {
		<-ctx.Done()
		desligar, cancelar := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancelar()
		_ = srv.Shutdown(desligar)
	}()
	log.Info("Atesta no ar", "url", cfg.URLBase, "adaptadores", cfg.Adaptadores)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Error("servidor parou", "erro", err)
		os.Exit(1)
	}
}
