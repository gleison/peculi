# Provas isoladas de planejamento

Este é um módulo Go independente. **Não implementa o aplicativo nem homologa regras fiscais.** O `go.mod` da aplicação não foi modificado. Na raiz, `go test ./...` não executa os testes deste submódulo.

## Reproduzir

```sh
cd docs/validacao
GOTOOLCHAIN=go1.26.11 CGO_ENABLED=0 go test -v ./...
go test -race ./...
go vet ./...
go run golang.org/x/vuln/cmd/govulncheck@v1.10.0 ./...
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go test -c -o /tmp/peculi-validation-linux-amd64.test
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go test -c -o /tmp/peculi-validation-linux-arm64.test
```

As dependências são baixadas no primeiro uso; testes normais não consultam provedores financeiros nem precisam de chave. `-race` requer ambiente com suporte, incluindo toolchain C quando aplicável. A disponibilidade da base de vulnerabilidades é externa; resultado é uma fotografia da data da consulta, não garantia futura.

## Cobertura desta prova

- Decimal APD: soma exata, divisão inexata sinalizada, half-even, conservação de custo com vendas fracionadas e baixa total; exemplo **sintético** de capitalização diária de CDI, sem reconciliar contrato bancário.
- SQLite: migração mínima, transação/rollback, unicidade, round-trip TEXT, WAL, FK em múltiplas conexões e 20 escritas concorrentes.
- CSV: famílias de exemplo com cabeçalhos definidos, número de colunas, referências de investimento/categoria, coerência de moeda, formatos de data/decimal, BOM e campos entre aspas. Rejeições estruturais e de formato.
- Contraste: pares de cores para texto comum dos dois temas e botão amarelo; identificação de combinação inadequada para texto no tema light.

**Não cobre ainda:** importador da aplicação, todas as regras de domínio, migrações finais, segurança do servidor, acessibilidade no navegador, estimativas bancárias reais, providers autenticados ou runtime Linux. Esses são testes de implementação/integração, com critérios descritos em `../prontidao.md`.

## Fixtures

Arquivos em `fixtures/` são exemplos fictícios de formato v1, sem dados pessoais e sem preços reais. Ordem sugerida de importação: categorias, investimentos, posições iniciais, movimentações, eventos e avaliações; para remover alerta de eventos posteriores, a avaliação deve abranger esses eventos. O conjunto contém deliberadamente uma amortização posterior à avaliação de Outros, que deve gerar nova pendência na futura aplicação.

Modelos documentados em `../especificacao-v1.md`. Formatos divergentes dos esboços anteriores foram resolvidos no relatório de prontidão. Validação de estrutura não deve ser confundida com validação fiscal ou funcional completa.
