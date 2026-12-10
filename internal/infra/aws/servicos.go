package aws

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/mail"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	s3types "github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/aws/aws-sdk-go-v2/service/sesv2"
	sestypes "github.com/aws/aws-sdk-go-v2/service/sesv2/types"
	"github.com/aws/aws-sdk-go-v2/service/sqs"

	"github.com/fndribeiro/atesta/internal/aplicacao"
	"github.com/fndribeiro/atesta/internal/infra/email"
)

// S3 guarda as certidões até o envio. O bucket tem criptografia, bloqueio de
// acesso público e lifecycle que apaga tudo em poucos dias (ver infra/).
type S3 struct {
	Cliente *s3.Client
	Bucket  string
}

const limiteLeitura = 20 << 20

func (a *S3) Guardar(ctx context.Context, chave string, conteudo []byte, tipo string) error {
	_, err := a.Cliente.PutObject(ctx, &s3.PutObjectInput{
		Bucket: &a.Bucket, Key: &chave, Body: bytes.NewReader(conteudo), ContentType: &tipo,
		ServerSideEncryption: s3types.ServerSideEncryptionAes256,
	})
	return err
}

func (a *S3) Ler(ctx context.Context, chave string) ([]byte, error) {
	out, err := a.Cliente.GetObject(ctx, &s3.GetObjectInput{Bucket: &a.Bucket, Key: &chave})
	var semChave *s3types.NoSuchKey
	if errors.As(err, &semChave) {
		return nil, aplicacao.ErrNaoEncontrado
	}
	if err != nil {
		return nil, err
	}
	defer out.Body.Close()
	return io.ReadAll(io.LimitReader(out.Body, limiteLeitura))
}

func (a *S3) Apagar(ctx context.Context, chaves ...string) error {
	if len(chaves) == 0 {
		return nil
	}
	objetos := make([]s3types.ObjectIdentifier, len(chaves))
	for i := range chaves {
		objetos[i] = s3types.ObjectIdentifier{Key: &chaves[i]}
	}
	out, err := a.Cliente.DeleteObjects(ctx, &s3.DeleteObjectsInput{
		Bucket: &a.Bucket, Delete: &s3types.Delete{Objects: objetos, Quiet: aws.Bool(true)},
	})
	if err != nil {
		return err
	}
	if len(out.Errors) > 0 {
		return fmt.Errorf("%d arquivo(s) não apagado(s)", len(out.Errors))
	}
	return nil
}

// SQS publica o id do pedido para o trabalhador.
type SQS struct {
	Cliente *sqs.Client
	FilaURL string
}

// MensagemPedido é o corpo da mensagem na fila (só o id: nada de dado pessoal).
type MensagemPedido struct {
	PedidoID string `json:"pedidoId"`
}

func (f *SQS) Publicar(ctx context.Context, pedidoID string) error {
	corpo, err := json.Marshal(MensagemPedido{PedidoID: pedidoID})
	if err != nil {
		return err
	}
	_, err = f.Cliente.SendMessage(ctx, &sqs.SendMessageInput{QueueUrl: &f.FilaURL, MessageBody: aws.String(string(corpo))})
	return err
}

// SES envia a mensagem MIME montada pelo pacote email.
type SES struct {
	Cliente   *sesv2.Client
	Remetente string
}

func (m *SES) Enviar(ctx context.Context, msg aplicacao.Mensagem) error {
	bruto, err := email.Montar(m.Remetente, msg, time.Now(), aplicacao.NovoID())
	if err != nil {
		return err
	}
	de, err := mail.ParseAddress(m.Remetente)
	if err != nil {
		return err
	}
	// FromEmailAddress explícito: é o que a política IAM (ses:FromAddress) confere.
	_, err = m.Cliente.SendEmail(ctx, &sesv2.SendEmailInput{
		FromEmailAddress: &de.Address,
		Content:          &sestypes.EmailContent{Raw: &sestypes.RawMessage{Data: bruto}},
	})
	return err
}
