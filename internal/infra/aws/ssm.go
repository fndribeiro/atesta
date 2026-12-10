package aws

import (
	"context"
	"fmt"
	"path"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/ssm"
)

// AmbienteComSSM devolve um getenv que consulta primeiro as variáveis de
// ambiente e depois os parâmetros do SSM sob o prefixo (ex.: /atesta/prod).
// O parâmetro /atesta/prod/url_base vira ATESTA_URL_BASE.
//
// Por que SSM: a URL pública (CloudFront) depende da Lambda, então não pode
// ser variável de ambiente da própria Lambda sem criar ciclo no Terraform; e
// o segredo de origem fica criptografado (SecureString), fora do console.
func AmbienteComSSM(ctx context.Context, prefixo string, getenv func(string) string) (func(string) string, error) {
	cfg, err := config.LoadDefaultConfig(ctx)
	if err != nil {
		return nil, err
	}
	cliente := ssm.NewFromConfig(cfg)
	parametros := map[string]string{}
	paginas := ssm.NewGetParametersByPathPaginator(cliente, &ssm.GetParametersByPathInput{
		Path: aws.String(prefixo), WithDecryption: aws.Bool(true),
	})
	for paginas.HasMorePages() {
		pagina, err := paginas.NextPage(ctx)
		if err != nil {
			return nil, fmt.Errorf("ler parâmetros %s: %w", prefixo, err)
		}
		for _, p := range pagina.Parameters {
			parametros["ATESTA_"+strings.ToUpper(path.Base(aws.ToString(p.Name)))] = aws.ToString(p.Value)
		}
	}
	return func(nome string) string {
		if v := getenv(nome); v != "" {
			return v
		}
		return parametros[nome]
	}, nil
}
