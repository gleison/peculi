![go report](https://goreportcard.com/badge/github.com/gleison/peculi)
[![Go](https://github.com/gleison/peculi/actions/workflows/go.yml/badge.svg)](https://github.com/gleison/peculi/actions/workflows/go.yml)

# Peculi
Peculi is an App to Control my investiments.

## Execução local

Requer Go **1.26.0** ou superior. Build inicial em **1.26.11**, compatibilidade testada também em **1.27.4**:

```sh
GOTOOLCHAIN=go1.26.11 go build -o peculi ./cmd/peculi
./peculi
```

Abra **http://127.0.0.1:3333/** (não `localhost`: o Host deve ser exato). Encerre com Ctrl+C ou SIGTERM; o servidor deixa de aceitar conexões e aguarda até 5 segundos para drenar requisições. Falhas de configuração, bind, inicialização ou encerramento retornam código não zero e mensagens sem valores de configuração.

| Variável | Padrão | Regra |
|---|---|---|
| `PECULI_HOST` | `127.0.0.1` | Somente IP literal loopback (127/8 ou `::1`); sem hostname, IP mapeado, zona ou bind público |
| `PECULI_PORT` | `3333` | Dígitos decimais, 1–65535; prevalece sobre `PORT` |
| `PORT` | — | Fallback legado quando `PECULI_PORT` não está definido |
| `PECULI_TIMEZONE` | `Local` | Fuso reconhecido por `time.LoadLocation`, sem alterar o fuso global |

Valores explicitamente vazios são inválidos. Exemplo IPv6: `PECULI_HOST=::1 ./peculi`, navegue em `http://[::1]:3333/`. Não use proxy, túnel ou exposição pública. Este servidor sem login é para uso somente no próprio computador; loopback não protege contra processos locais comprometidos.

A página é incorporada ao binário com `embed` e renderizada com `html/template`, sem CDN/assets externos. GET/HEAD não gravam movimentos. Esta entrega não possui banco, cadastro, CRUD, HTMX, tema ou integrações de provedores; o código financeiro legado não é motor fiscal. Nenhuma chave é necessária para iniciar; futuras chaves de provedor serão somente variáveis de ambiente, nunca banco, HTML ou logs.

A pilha valida Host exato e Origin presente nas mutações (origem ausente exige CSRF válido), ignorando cabeçalhos forwarded. Token CSRF vinculado a cookie HttpOnly/SameSite=Strict e ao processo é entregue em `<meta name="csrf-token">`; futuros formulários podem enviar `X-CSRF-Token` ou campo único `csrf_token` urlencoded. Reiniciar invalida tokens. O cookie não usa Secure porque o transporte local é HTTP. Não há endpoint de mutação nesta entrega. Corpos de mutações são limitados a 5 MiB; cabeçalhos a 1 MiB; timeouts de cabeçalho/leitura/escrita/ociosidade são 5/15/30/60 segundos. CSP restritiva e `no-store` aplicam-se inclusive a erros.

```sh
GOTOOLCHAIN=go1.26.11 go test ./...
GOTOOLCHAIN=go1.27.4 go test ./...
go vet ./...
go test -race ./...
```

## Planejamento

Planejamento para aplicação local em **Go + HTMX + SQLite**. Apenas a fundação HTTP local foi implementada; não deve ser usada para apuração de IRPF.

- [Plano e escopo aprovado](docs/plano.md)
- [Prontidão, provas executadas e limites das integrações](docs/prontidao.md)
- [Especificação de arquitetura, CSV e telas](docs/especificacao-v1.md)
- [Provas técnicas reproduzíveis e exemplos CSV](docs/validacao/README.md)

Cobertura gratuita de todos os ativos com chave própria ainda precisa ser demonstrada antes de ativar as integrações. Não há cálculo ou geração de IRPF nesta versão.
