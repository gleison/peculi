![go report](https://goreportcard.com/badge/github.com/gleison/peculi)
[![Go](https://github.com/gleison/peculi/actions/workflows/go.yml/badge.svg)](https://github.com/gleison/peculi/actions/workflows/go.yml)

# Peculi
Peculi is an App to Control my investiments.

## Execução local

Requer Go **1.26.0** ou superior. Build inicial em **1.26.11**, compatibilidade testada também em **1.27.4**:

```sh
GOTOOLCHAIN=go1.26.11 CGO_ENABLED=0 go build -o peculi ./cmd/peculi
./peculi
```

Abra **http://127.0.0.1:3333/** (não `localhost`: o Host deve ser exato). Encerre com Ctrl+C ou SIGTERM; o servidor deixa de aceitar conexões e aguarda até 5 segundos para drenar requisições. Falhas de configuração, bind, inicialização ou encerramento retornam código não zero e mensagens sem valores de configuração.

| Variável | Padrão | Regra |
|---|---|---|
| `PECULI_HOST` | `127.0.0.1` | Somente IP literal loopback (127/8 ou `::1`); sem hostname, IP mapeado, zona ou bind público |
| `PECULI_PORT` | `3333` | Dígitos decimais, 1–65535; prevalece sobre `PORT` |
| `PORT` | — | Fallback legado quando `PECULI_PORT` não está definido |
| `PECULI_TIMEZONE` | `Local` | Fuso reconhecido por `time.LoadLocation`, sem alterar o fuso global |
| `PECULI_DB_PATH` | `data/peculi.db` | Arquivo SQLite local, relativo ao diretório de execução ou absoluto; não URI/memória |

Valores explicitamente vazios são inválidos. Exemplo IPv6: `PECULI_HOST=::1 ./peculi`, navegue em `http://[::1]:3333/`. Não use proxy, túnel ou exposição pública. Este servidor sem login é para uso somente no próprio computador; loopback não protege contra processos locais comprometidos.

A página é incorporada ao binário com `embed` e renderizada com `html/template`, sem CDN/assets externos. GET/HEAD não gravam movimentos. Esta entrega inclui a fundação SQLite e um repositório reutilizável de categorias/metas, ainda sem cadastro/CRUD HTTP, HTMX, tema ou integrações de provedores. A página continua demonstrativa e não usa esse repositório; o código financeiro legado não é motor fiscal. Nenhuma chave é necessária para iniciar; futuras chaves de provedor serão somente variáveis de ambiente, nunca banco, HTML ou logs.

A pilha valida Host exato e Origin presente nas mutações (origem ausente exige CSRF válido), ignorando cabeçalhos forwarded. Token CSRF vinculado a cookie HttpOnly/SameSite=Strict e ao processo é entregue em `<meta name="csrf-token">`; futuros formulários podem enviar `X-CSRF-Token` ou campo único `csrf_token` urlencoded. Reiniciar invalida tokens. O cookie não usa Secure porque o transporte local é HTTP. Não há endpoint de mutação nesta entrega. Corpos de mutações são limitados a 5 MiB; cabeçalhos a 1 MiB; timeouts de cabeçalho/leitura/escrita/ociosidade são 5/15/30/60 segundos. CSP restritiva e `no-store` aplicam-se inclusive a erros.

```sh
GOTOOLCHAIN=go1.26.11 CGO_ENABLED=0 go test ./...
GOTOOLCHAIN=go1.27.4 CGO_ENABLED=0 go test ./...
go vet ./...
go test -race ./...
(cd docs/validacao && go test ./...) # módulo de provas separado
```

## SQLite local e contrato de persistência

Driver fixado em `modernc.org/sqlite v1.64.0` (Go puro; build sem CGO). A inicialização valida configuração, abre/migra o banco antes de servir HTTP e fecha o pool em encerramento normal e falhas posteriores. Não cria categorias/metas de exemplo. GET/HEAD não escrevem fatos; abrir a aplicação pode criar o arquivo, configurar WAL e aplicar migrações.

`PECULI_DB_PATH` vazio, URI (`file:...`), `:memory:`, caminhos com `:`, `?`, NUL, quebras de linha, espaços nas extremidades, diretório como destino ou componente existente não-diretório são rejeitados. Destino e ancestrais simbólicos são rejeitados: use o caminho físico (por exemplo, `/private/tmp/...` em vez de `/tmp/...` no macOS). Validação não cria arquivos; o armazenamento revalida ao abrir. Erros públicos não incluem caminhos, SQL ou conteúdo.

Em POSIX, novas pastas pertencentes à aplicação usam **0700** e o banco **0600**, respeitando umask mais restritivo. Arquivos regulares existentes são restringidos a 0600 ou a abertura falha. Ancestrais existentes não são chmodados. Destinos não regulares e sidecars simbólicos/não regulares são rejeitados; sidecars existentes (`-wal`, `-shm`, `-journal`) são restringidos a 0600. SQLite cria seus sidecars com permissões derivadas do banco. Não alteramos umask global. Fora de POSIX, bits de modo não substituem ACLs: restrinja o diretório/conta pelo sistema operacional.

Use **filesystem local**, não NFS/SMB, pasta sincronizada ou compartilhada entre computadores. Escolha diretório confiável, sem outros usuários/processos capazes de trocar componentes durante execução. As verificações não são sandbox nem proteção contra corrida maliciosa, hardlinks/aliases manipulados, ACLs permissivas ou processo local comprometido. Não abra/feche o arquivo SQLite por outros meios dentro do processo: isso pode liberar locks POSIX mantidos pelo SQLite. Não copie apenas o `.db` enquanto ele estiver aberto em WAL. **Não existe backup automático**, exportação ou recuperação gerenciada nesta entrega; perda/corrupção do arquivo pode perder os dados.

### Concorrência e migrações

- Pool por `storage.Store`: máximo **4 conexões físicas**, até **4 ociosas**, sem expiração configurada. SQLite permite um escritor por vez; cada conexão, inclusive substitutas, recebe `foreign_keys=ON` e `busy_timeout=5000` ms via opções constantes do driver. Todos os dados de consultas usam parâmetros; o nome do arquivo é URL-encoded, nunca SQL.
- WAL é habilitado e verificado antes de disponibilizar o repositório. A mudança inicial para WAL pode retornar BUSY sem chamar o busy handler; somente essa etapa é repetida a cada 10 ms, com orçamento de contexto de **5 segundos**. Transações de negócio não são repetidas automaticamente. Contenção longa pode falhar; chamadas aceitam contexto e não garantem espera infinita.
- `internal/storage/migrations/001_categories.sql` cria categorias; `002_goals.sql` adiciona a meta opcional. Scripts numerados são incorporados ao binário; `schema_migrations` registra versões consecutivas. Lacunas, duplicatas de arquivo, versões desconhecidas/futuras ou sequência gravada inválida fazem a abertura falhar, sem downgrade. Scripts publicados não devem ser editados: evolua com nova versão. Não há checksum de scripts nem migração reversa automática.
- **Toda a cadeia pendente** roda em uma transação `BEGIN IMMEDIATE`, incluindo DDL, dados e registros de versão. O lock de escrita do SQLite é adquirido antes de ler versões: serializa goroutines, handles independentes e processos no mesmo banco, limitado por busy timeout/contexto (não é apenas mutex Go). A segunda abertura reconsulta versões após obter o lock.
- Falha em qualquer versão desfaz **todas** as versões pendentes dessa abertura, não apenas a versão que falhou. Versões já confirmadas antes da abertura permanecem. O modo WAL/arquivo vazio e pastas podem existir mesmo se migração falhar; isso não implica gravação parcial de fatos. Não são executados seeds ou alterações de negócios por GET/HEAD.

### Repositório e valores

`config.Load` produz `Config.DatabasePath()` (`config.DatabasePath`, também obtido por `ParseDatabasePath`). `storage.Open(ctx, path)` retorna `*storage.Store` já migrado, com `Close()` e `Categories() app.CategoryRepository`. Domínio/contratos não importam SQL/driver. Operações do repositório:

- `Create(ctx, domain.Category)` exige ID zero e retorna ID positivo; grava categoria e meta juntas ou nada.
- `Get(ctx, id)` retorna uma categoria com meta opcional; `List(ctx)` inclui arquivadas, em **ID crescente**, sem ordenação implícita por nome.
- `Update(ctx, category)` exige ID existente e **código idêntico**; substitui nome livre, arquivamento e meta atomicamente. Código é único, estável e case-sensitive; trocar código retorna `app.ErrConflict`. Nomes não são únicos. Código/nome devem ser UTF-8 não vazios/não apenas espaços e sem NUL; não são normalizados silenciosamente.
- Meta `nil` remove a meta vigente (linha removida); `TargetDate == nil` vira SQL NULL. Não há operação de remoção de categoria; arquive-a. FK/unique/CHECK/STRICT também protegem o banco. `app.ErrNotFound`, `app.ErrConflict`, `app.ErrStorage`, erros de validação do domínio e erros de contexto não incluem dados recebidos. Atualizações de metas são configuração atual, **não histórico de eventos financeiros** ou auditoria fiscal.

`domain.Money` armazena texto decimal validado por `ParseMoney`: até **15 dígitos inteiros e 2 casas**, ponto, sem sinal, espaço, expoente ou zeros inteiros redundantes. Exemplos aceitos: `1`, `1.0`, `1.00`, `10.20`, `0.01`, `999999999999999.99`; a escala textual informada é preservada (trailing zeros fracionários são permitidos). Rejeitados: `+1`, `-1`, ` 1`, `1 `, `1e2`, `01`, `00.10`, `.1`, `1.`, `1.001`, `1000000000000000`. `0`, `0.0` e `0.00` são totais lexicamente válidos, mas **não metas positivas**. Meta exige BRL/USD e total estritamente positivo; ausência nunca vira zero. Não há floats, REAL, coerção numérica SQL, soma ou arredondamento nesta base; APD será necessário quando houver aritmética, não apenas armazenamento.

`domain.CivilDate`/`ParseCivilDate` aceitam apenas datas ISO reais `AAAA-MM-DD` de 0001 a 9999 (por exemplo `2024-02-29`); rejeitam `2025-02-29`, `2024-2-01` e timestamps. Data opcional é ponteiro/nulo, não string vazia nem instante UTC.

Escopo restrito a categorias/metas. Investimentos, movimentos, proveniência/importações idempotentes, correções auditáveis, cálculos, CSV, provedores e UI persistente são etapas futuras. Não há suporte fiscal. Distribuir um binário exige incluir os avisos de licença do driver e dependências transitivas.

## Planejamento

Planejamento para aplicação local em **Go + HTMX + SQLite**. As fundações HTTP local e SQLite/categorias/metas foram implementadas; não devem ser usadas para apuração de IRPF.

- [Plano e escopo aprovado](docs/plano.md)
- [Prontidão, provas executadas e limites das integrações](docs/prontidao.md)
- [Especificação de arquitetura, CSV e telas](docs/especificacao-v1.md)
- [Provas técnicas reproduzíveis e exemplos CSV](docs/validacao/README.md)

Cobertura gratuita de todos os ativos com chave própria ainda precisa ser demonstrada antes de ativar as integrações. Não há cálculo ou geração de IRPF nesta versão.
