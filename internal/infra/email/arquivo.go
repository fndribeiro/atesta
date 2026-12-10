package email

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/fndribeiro/atesta/internal/aplicacao"
)

// Arquivo grava cada e-mail como .eml num diretório (desenvolvimento local).
type Arquivo struct {
	Diretorio string
	Remetente string
	Log       *slog.Logger
}

func (a *Arquivo) Enviar(ctx context.Context, m aplicacao.Mensagem) error {
	id := aplicacao.NovoID()
	bruto, err := Montar(a.Remetente, m, time.Now(), id)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(a.Diretorio, 0o700); err != nil {
		return err
	}
	caminho := filepath.Join(a.Diretorio, time.Now().Format("20060102-150405")+"-"+id+".eml")
	if err := os.WriteFile(caminho, bruto, 0o600); err != nil {
		return err
	}
	a.Log.InfoContext(ctx, "e-mail gravado (dev)", "arquivo", caminho, "assunto", m.Assunto, "texto", m.Texto)
	return nil
}
