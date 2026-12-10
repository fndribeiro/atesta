// Comando trabalhador: consome a fila SQS de pedidos na Lambda. Cada
// mensagem com erro volta para a fila (relatório parcial de lote) e, depois
// de algumas tentativas, vai para a DLQ, que dispara alarme.
package main

import (
	"context"
	"encoding/json"
	"log/slog"
	"os"

	"github.com/aws/aws-lambda-go/events"
	"github.com/aws/aws-lambda-go/lambda"

	awsinfra "github.com/fndribeiro/atesta/internal/infra/aws"
	"github.com/fndribeiro/atesta/internal/montagem"
)

func main() {
	cfg, err := montagem.Configuracao(context.Background())
	log := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: cfg.NivelLog}))
	if err != nil {
		log.Error("configuração inválida", "erro", err)
		os.Exit(1)
	}
	app, err := montagem.Montar(context.Background(), cfg, log)
	if err != nil {
		log.Error("falha ao iniciar", "erro", err)
		os.Exit(1)
	}

	lambda.Start(func(ctx context.Context, evento events.SQSEvent) (events.SQSEventResponse, error) {
		var resposta events.SQSEventResponse
		for _, m := range evento.Records {
			var msg awsinfra.MensagemPedido
			if err := json.Unmarshal([]byte(m.Body), &msg); err != nil || msg.PedidoID == "" {
				// Devolve como falha: vai para a DLQ e dispara o alarme, em vez de sumir.
				log.ErrorContext(ctx, "mensagem inválida", "mensagem", m.MessageId)
				resposta.BatchItemFailures = append(resposta.BatchItemFailures, events.SQSBatchItemFailure{ItemIdentifier: m.MessageId})
				continue
			}
			if err := app.Emissao.Processar(ctx, msg.PedidoID); err != nil {
				log.ErrorContext(ctx, "processar pedido", "pedido", msg.PedidoID, "erro", err)
				resposta.BatchItemFailures = append(resposta.BatchItemFailures, events.SQSBatchItemFailure{ItemIdentifier: m.MessageId})
			}
		}
		return resposta, nil
	})
}
