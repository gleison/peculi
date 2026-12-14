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

A página é incorporada ao binário com `embed` e renderizada com `html/template`, sem CDN/assets externos. GET/HEAD não gravam movimentos. Esta entrega inclui cadastros HTTP/HTMX de ativos, categorias e contratos, além de registro idempotente de compras e vendas para ativos com quantidade. A posição é reconstruída por custo médio ponderado e baixa proporcional, com decimais exatos; o código financeiro legado não é motor fiscal. Nenhuma chave é necessária para iniciar; futuras chaves de provedor serão somente variáveis de ambiente, nunca banco, HTML ou logs.

### Limites atuais dos cadastros

O cadastro seleciona a classe antes de apresentar os campos pertinentes e gera código interno estável por formulário; a classe não é inferida pelo símbolo. A interface cria investimentos com método manual; contratos e métodos legados continuam aceitos pelo serviço. No CDB manual, as condições são individualmente opcionais: ausência permanece distinta de zero informado. Termos originais são imutáveis; para CDB manual sem contrato completo, o detalhe permite revisões versionadas separadas, sem alterar o original ou produzir cálculo financeiro. Não há cadastro de posição inicial, aplicação ou resgate de renda fixa, nem estimativa operacional ou integrações de preços. Compras e vendas suportadas são registradas separadamente no detalhe; sem movimentações efetivas, não se apresenta posição zero como fato informado.

Cadastro e movimentação permitem salvar explicitamente rascunhos e também salvam a proposta antes da confirmação. A lista de investimentos e o detalhe permitem recuperá-los com sua identidade e versões, inclusive sem JavaScript. A confirmação é idempotente para os mesmos fatos, sujeita às regras de conflito existentes, inclusive após revisão ou cancelamento de movimentação. Após resposta perdida, consulte o resultado ou histórico e recupere a proposta antes de reenviar; ausência não prova falha de envio ainda em andamento. Abrir outro formulário gera outra identidade e pode duplicar um cadastro sem identidade de mercado. Reenvios com o mesmo código e identificadores externos diferentes são rejeitados.

**Riscos ainda abertos:** não há salvamento automático: texto não enviado pode se perder em recargas, navegação ou substituições HTMX. O botão de trocar modalidade salva os valores enviados antes da troca, mas o seletor anterior inicia outro formulário. Antes de criar uma categoria, salve o rascunho do investimento e depois recupere-o; apenas abrir outra aba não protege texto não enviado. Conflitos entre versões de rascunho mostram a proposta, mas não a salvam; copie-a ou compare-a antes de recuperar a versão persistida. Rascunhos permanecem listados mesmo após confirmação, sem descarte ou política de retenção; não inclua credenciais nos campos. Declarações de categoria original e revisões de movimentação ou de termos CDB não têm rascunho durável; após resposta perdida, consulte o histórico antes de tentar novamente.

Categorias organizam a carteira, não definem tratamento fiscal; seu código é gerado para cada formulário, remover uma meta exige ação explícita e arquivamento pede confirmação, mas ainda não oferece reativação. Formulários de categorias usam navegação normal em vez de substituição HTMX de toda a lista; ao submeter, edições não salvas em outros formulários ainda são perdidas. Para detalhes e outras limitações, consulte [o estado do cadastro](docs/estado-cadastro-investimentos.md).

A pilha valida Host exato e Origin presente nas mutações (origem ausente exige CSRF válido), ignorando cabeçalhos forwarded. Token CSRF vinculado a cookie HttpOnly/SameSite=Strict e ao processo é entregue em `<meta name="csrf-token">`; futuros formulários podem enviar `X-CSRF-Token` ou campo único `csrf_token` urlencoded. Reiniciar invalida tokens. O cookie não usa Secure porque o transporte local é HTTP. Os cadastros e movimentações expõem endpoints de mutação protegidos por essa pilha. Corpos de mutações são limitados a 5 MiB; cabeçalhos a 1 MiB; timeouts de cabeçalho/leitura/escrita/ociosidade são 5/15/30/60 segundos. CSP restritiva e `no-store` aplicam-se inclusive a erros.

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

`domain.Money` armazena texto decimal validado por `ParseMoney`: até **15 dígitos inteiros e 2 casas**, ponto, sem sinal, espaço, expoente ou zeros inteiros redundantes. Exemplos aceitos: `1`, `1.0`, `1.00`, `10.20`, `0.01`, `999999999999999.99`; a escala textual informada é preservada (trailing zeros fracionários são permitidos). Rejeitados: `+1`, `-1`, ` 1`, `1 `, `1e2`, `01`, `00.10`, `.1`, `1.`, `1.001`, `1000000000000000`. `0`, `0.0` e `0.00` são totais lexicamente válidos, mas **não metas positivas**. Meta exige BRL/USD e total estritamente positivo; ausência nunca vira zero. A aritmética nova usa `github.com/cockroachdb/apd/v3 v3.2.3`, sem floats, REAL ou coerção numérica SQL.

`domain.CivilDate`/`ParseCivilDate` aceitam apenas datas ISO reais `AAAA-MM-DD` de 0001 a 9999 (por exemplo `2024-02-29`); rejeitam `2025-02-29`, `2024-2-01` e timestamps. Data opcional é ponteiro/nulo, não string vazia nem instante UTC.

### Fundação decimal

Tipos de entrada preservam exatamente o texto aceito, inclusive zeros fracionários finais; limites contam esses zeros e excesso é rejeitado, nunca truncado:

| Tipo | Dígitos inteiros / casas fracionárias | Regra |
|---|---|---|
| `Money` | 15 / 2 | Não negativo; erro direto `ErrInvalidGoal` por compatibilidade |
| `Quantity`, `Price` | 12 / 8 | Não negativos; eventos podem exigir quantidade positiva |
| `Rate` | 6 / 6 | Percentual: `110` significa 110% |
| `FX` | 6 / 8 | Estritamente positivo, BRL por unidade |

`ParseQuantity`, `ParsePrice`, `ParseRate`, `ParseFX` usam `ErrInvalidDecimal`; conversões `Decimal()` revalidam valores construídos manualmente. Todos exigem ASCII decimal simples, sem sinal, espaços, expoente, milhar ou zeros inteiros redundantes. Ausência é ponteiro/NULL, não valor vazio ou zero.

`domain.Decimal` é imutável, com valor padrão inválido. `ParseDecimal` aceita sinal negativo apenas para valores não zero; texto até256 bytes, até34 algarismos de coeficiente e expoente ajustado de -100 a100. Zeros finais de inteiros expandidos não contam no coeficiente; zeros fracionários de fatos contam e são preservados. `Add/Sub/Mul/Quo` usam contexto privado de precisão34, half-even; divisão inexata é permitida, operações inválidas, não finitos, divisão por zero e overflow/underflow retornam erro sanitizado. Resultados calculados são normalizados em texto simples, não notação exponencial. `Cmp` não confunde inválido com zero; `IsZero` retorna falso para inválido. `FormatMoney` quantiza somente uma cópia a duas casas; um valor válido muito grande pode não caber nessa quantização de precisão34 e retorna erro sem mutação.

`ReduceCost(cost, held, sold)` é uma projeção interna **não fiscal**: aceita custo não negativo com até15 dígitos inteiros e18 casas e quantidades positivas dentro de12/8, sem venda maior que a posição. Este limite18 é específico do algoritmo, não amplia `Money`, fatos brutos ou a precisão geral. Entradas fora dessa representação, inclusive zeros além da escala, são rejeitadas sem arredondamento. Venda parcial calcula custo×vendido/posição em precisão34 e quantiza a baixa half-even em18 casas, nunca em centavos. Restante é subtração exata nessa grade (até33 posições decimais); cada baixa+restante e a soma exata das baixas conservam o custo original. Uma parcela minúscula pode baixar zero nessa grade. Encerramento baixa exatamente o residual informado e deixa custo/quantidade zero. Fatos originais não são alterados.

Codec interno de armazenamento preserva `nil`↔NULL, zero↔TEXT e escala fornecida; texto inválido retorna `app.ErrStorage`, sem revelar conteúdo. Categorias/metas usam esse codec e validam novamente os limites de `Money`. `app.GoalTotals(ctx, repository)` lê fatos por `List`, inclui arquivadas e soma em Go/APD separadamente BRL/USD, sem conversão implícita nem `SUM` numérico SQLite; moeda ausente é omitida e erros não devolvem totais parciais. Meta continua estritamente positiva: zero válido no codec não se torna meta válida.

Categorias, investimentos e compras/vendas com correções auditáveis estão disponíveis no escopo descrito acima. CSV, provedores e demais modalidades de movimentação permanecem etapas futuras. Não há suporte fiscal. Distribuir um binário exige incluir os avisos de licença do driver e dependências transitivas.

## Planejamento

Planejamento para aplicação local em **Go + HTMX + SQLite**. As fundações HTTP local e SQLite/categorias/metas foram implementadas; não devem ser usadas para apuração de IRPF.

- [Plano e escopo aprovado](docs/plano.md)
- [Prontidão, provas executadas e limites das integrações](docs/prontidao.md)
- [Especificação de arquitetura, CSV e telas](docs/especificacao-v1.md)
- [Provas técnicas reproduzíveis e exemplos CSV](docs/validacao/README.md)

Cobertura gratuita de todos os ativos com chave própria ainda precisa ser demonstrada antes de ativar as integrações. Não há cálculo ou geração de IRPF nesta versão.
