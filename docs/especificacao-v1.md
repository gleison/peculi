# Especificação das pendências — proposta para implementação

Especificação para implementação, sem homologação fiscal. Complementa [plano](plano.md), [modelo e CSV](modelo-e-csv.md) e [validações](validacoes.md). Consulte o [relatório de prontidão](prontidao.md) para os resultados executados, decisões técnicas fechadas e condições de ativação de integrações. Em conflito técnico, o relatório de prontidão prevalece; decisões de produto aprovadas não são alteradas.

## 1. Arquitetura e distribuição

### Estrutura proposta

```text
cmd/peculi/             inicialização, configuração, servidor e encerramento
internal/domain/        entidades, validações, projeção de posição e decimais
internal/app/           casos de uso, transações e interfaces de repositório/provedor
internal/storage/       SQLite, consultas e migrações versionadas
internal/market/        adaptadores brapi, BCB, Tesouro e provedor americano
internal/http/          handlers, segurança HTTP, templates e fragmentos HTMX
web/                    HTML, CSS, HTMX, fontes e ícones locais incorporados
```

As pastas são uma proposta, não exigência de mover código previamente. Templates renderizados com `html/template`, HTMX distribuído localmente e Go `net/http`. Para atualização, separar acesso ao provedor de conversão e armazenamento; regras de domínio não importam pacotes HTTP ou SQLite.

- Go: na implementação, atualizar o mínimo de 1.20 para **1.26.0**, exigido pelo driver escolhido, usando patch **1.26.11** no build inicial e testando também **1.27.4**. A aplicação existente ainda não foi alterada; a prova isolada passou nos dois patches.
- SQLite: **modernc.org/sqlite v1.64.0**, Go puro, sem CGO, BSD-3-Clause; testes locais e compilação Linux passaram. Runtime Linux/Docker continua como teste de distribuição antes da entrega, não como condição para iniciar o desenvolvimento local.
- Decimal: **github.com/cockroachdb/apd/v3 v3.2.3**, Apache-2.0, com contexto explícito de 34 algarismos e `half-even`. Round-trip textual SQLite, divisão inexata e encerramento sem resíduo passaram na prova isolada. Não converter para `float` em nenhum trecho financeiro.
- Assets: incorporar HTML/CSS/JS/fontes com `embed`; verificar licenças e fixar versão do HTMX. Não carregar recursos externos em tempo de execução.
- Execução local: bind padrão `127.0.0.1:3333`, host/porta configuráveis apenas com proteção explícita contra bind público. No Docker, bind dentro do contêiner e mapeamento para `127.0.0.1` do host exigem projeto separado; não presumir que loopback do contêiner é acessível no host. Portas/configuração de ambiente documentadas.
- Segredos: variáveis de ambiente no processo servidor, nunca SQLite/log/HTML/CSV. Um provedor sem chave aparece indisponível, sem impedir cadastros.
- Proteção local: validar `Host` e `Origin` para mutações, token CSRF, limites de corpo e tempo HTTP, `html/template`, cookies `SameSite` se usados, prevenir DNS rebinding. Desligamento gracioso e errors sem segredos.

### Persistência e evolução

Banco SQLite em caminho configurável, permissão restrita quando suportado pelo sistema. `foreign_keys=ON` por conexão, transações para lotes e atualizações de projeção; configurar `busy_timeout` e política de concorrência/testar WAL. Migrações numeradas e atômicas, com registro de versão; teste de banco novo e atualização de versão anterior. Não modificar dados pelo script de migração sem validação.

Chaves de observação incluem provedor, série/ativo, data e tipo. Mesma observação recebida novamente não duplica; revisão posterior não apaga a versão anterior. Cotações manuais e automáticas não sobrescrevem uma à outra. Posição derivada é reconstruível a partir dos fatos; cache de projeção pode ser descartado. Revisões/cancelamentos são auditáveis e operações retroativas revalidam sequência inteira.

### Prova técnica de bibliotecas

Concluída para início local: testes macOS, duas versões de Go, round-trip, transações, concorrência e compilação Linux sem CGO; resultados em [prontidão](prontidao.md). Execução Linux/Docker permanece gate de distribuição, pois o daemon não estava disponível. O módulo de prova está isolado em `docs/validacao`; não adiciona dependências ao aplicativo.

## 2. Política decimal proposta

Aplicar os mesmos limites no formulário, domínio e CSV. Documentar erros e nunca truncar valores de entrada silenciosamente. Limites iniciais definidos para implementação, com magnitudes e resultados em [prontidão](prontidao.md):

| Grandeza | Escala máxima de entrada | Validação adicional |
|---|---:|---|
| Valor monetário total BRL/USD | 2 casas | Valor não negativo; ausência difere de zero. |
| Quantidade de cotas/unidades | 8 casas | Positiva quando exigida. |
| Preço unitário | 8 casas | Não negativo; quantidade × preço deve ser coerente com bruto informado. |
| Câmbio BRL por unidade | 8 casas | Estritamente positivo; identificar origem e finalidade. |
| Percentual CDI/taxa contratada | 6 casas | Unidade em porcentagem, não fração; `110` representa 110% do CDI. |
| Índice recebido do provedor | preservar texto de origem | Se ultrapassar capacidade, rejeitar com diagnóstico e rever limites; não truncar. |

Proposta de cálculo: decimal com **34 algarismos significativos**, arredondamento `half-even` nas operações intermediárias e ao apresentar totais com duas casas; armazenar fatos conforme informados e projeções com contexto fixo e versão de cálculo. A regra é de acompanhamento, não regra fiscal. Limites de magnitude e overflow deverão ser testados e documentados antes de produção.

Para compra/venda em que usuário informa preço e bruto, exigir que `arredondar(quantidade × preço, 2)` coincida com o bruto, salvo ajuste explícito identificado na operação; não mudar o bruto em silêncio. Taxas separadas não são parte dessa comparação. Se o registro fornecido não tiver preço unitário, admitir apenas quando o tipo/formato permitir e preservar bruto informado.

Baixa proporcional: `custo_baixado = custo_total × quantidade_vendida / quantidade_anterior` no contexto decimal configurado; `custo_restante = custo_total - custo_baixado`, sem arredondar para centavos a cada operação. Na venda total, baixar todo custo residual remanescente. Projeções não substituem os fatos de origem. Testar repetidas vendas parciais, divisão por três, cancelamento e recomputação. Em contexto fiscal, nenhuma fórmula aqui é homologação.

## 3. CSV v1 — especificação candidata

### Contrato geral

Importar **um tipo de arquivo por vez**, com modelo/família e versão selecionados na tela. Versão do contrato é propriedade do lote, não coluna obrigatória repetida em cada linha; não exigir `modelo_version` em cada registro. Cabeçalho exato sem colunas inesperadas, sem duplicatas, com todos os nomes da família (campos opcionais podem estar vazios). Campo delimitado por aspas CSV padrão, `;`, UTF-8 com ou sem BOM; datas `AAAA-MM-DD`, decimais com ponto, sem milhares ou expoente. Booleans `true`/`false`. Texto em português, enums abaixo sem acentos. Limites candidatos: 5 MiB e 10.000 linhas por arquivo, com erro explícito se excedidos. Upload jamais executa fórmulas; prevenir execução de fórmula de planilha em eventual exportação futura.

Dados obrigatórios por tipo são verificados na prévia. Não inferir zero, moeda, país, câmbio ou taxa. Valores financeiros em linha são na moeda do investimento, salvo campo explicitamente definido; impostos ou taxas em outra moeda não são suportados pelo CSV v1 e devem usar cadastro manual. `id_externo` opcional, escopo `(origem_informada_no_lote, investimento_codigo, id_externo)`; mesma chave e conteúdo diferente bloqueia lote até revisão. Mesma chave/conteúdo exige ignorar explicitamente a linha, sem criar segundo fato com essa chave; confirmação não prossegue até resolver. Para dois fatos legítimos com mesmo identificador de origem, o usuário atribui nova identificação e registra justificativa, sem apagar o vínculo anterior. Banco impõe unicidade da chave não vazia; retry de confirmação retorna o recibo existente e nunca replica fatos. Cancelamento preserva a chave e revisões, sem liberá-la para novo lançamento silencioso. Sem ID: combinação de atributos gera **alerta**, não unicidade; usuário pode confirmar dois fatos legítimos idênticos.

### Famílias e campos

Cabeçalhos abaixo definem uma proposta coerente; exemplos devem ser testados automaticamente com parser real antes de publicar modelos para usuários. Condições são mínimas, sem automatizar criação silenciosa de referências.

**`categorias`** — `codigo;nome;objetivo_valor;objetivo_moeda;objetivo_data`

`codigo` e `nome` obrigatórios; se houver objetivo, valor positivo e moeda obrigatórios, data opcional. Não permitir duas categorias com o mesmo código. Categoria sem objetivo usa os três campos vazios.

**`investimentos`** — `codigo;nome;tipo;moeda;pais;bolsa;simbolo;categoria_codigo;metodo_avaliacao;emissor;data_contratacao;vencimento;indexador;percentual_indexador;taxa_anual`

Código, nome, tipo, moeda, categoria previamente existente e método obrigatórios. Tipos iniciais candidatos: `ACAO`, `FII`, `ETF`, `STOCK`, `REIT`, `TESOURO`, `CDB`, `OUTROS`; `ETF` precisa de país/bolsa para diferenciar mercado. Para cotados: país, bolsa e símbolo obrigatórios quando houver fonte de cotação; método `COTACAO` ou `MANUAL`. Tesouro: tipo/nome oficial e vencimento, além de método de mercado. CDB: emissor, data de contratação, vencimento e indexador; para CDI, percentual positivo obrigatório e taxa anual vazia. Método `ESTIMATIVA` para projeção contratual; `MANUAL` quando não puder ser estimado com segurança. Para outros contratos, campos e fórmulas ainda precisam ser validados; rejeitar tipo de taxa não suportado. `OUTROS` usa `MANUAL`, sem ticker obrigatório. Dois CDBs exigem códigos distintos mesmo com igual emissor.

**`posicoes_iniciais`** — `investimento_codigo;data_base;quantidade;custo_remanescente;moeda;origem_custo;historico_completo;observacoes`

Investimento prévio, data, custo, moeda coerente e boolean obrigatório. Quantidade obrigatória para ativos cotados/Tesouro; para CDB/Outros deve ficar vazia. Sem custo BRL nem preenchimento automático de câmbio. Moeda estrangeira cria pendência de câmbio médio até preenchimento manual posterior. Identificar corte e alertar sobre conflitos com histórico já existente.

**`movimentacoes`** — `id_externo;investimento_codigo;tipo;data;ordem;quantidade;preco_unitario;valor_bruto;moeda;taxas;imposto_retido;data_imposto;pais_imposto;cambio_efetivo_brl;custo_baixado;observacoes`

Investimento, tipo, data, ordem positiva por data/investimento, bruto e moeda obrigatórios. `COMPRA`/`VENDA` exigem quantidade positiva; preço pode ficar vazio se bruto for conhecido. `PROVENTO`/`CUPOM_TESOURO` não alteram quantidade. `APLICACAO_CDB`/`RESGATE_CDB` e `APLICACAO_OUTROS`/`RETIRADA_OUTROS` não exigem quantidade; resgates/retiradas exigem `custo_baixado`. Imposto não vazio e positivo exige data e país; zero explícito significa nenhum imposto conhecido. Uma retenção desconhecida deve ficar vazia e gerar pendência. Datas de negociação/liquidação distintas não são suportadas por este arquivo: usar cadastro manual quando necessárias. O significado de `data` e as regras por tipo estão na tabela a seguir; data fiscal específica continua separada, sem inferir liquidação.

**`avaliacoes`** — `investimento_codigo;data_base;valor;moeda;reflete_movimentos_ate_data;reflete_movimentos_ate_ordem;observacoes`

O par data/ordem substitui o campo por data apenas do esboço anterior; modelos executáveis estão em `docs/validacao/fixtures/`.

Investimento, data, valor e moeda obrigatórios. Para Outros, registrar fronteira explícita `(data, ordem)` dos eventos incluídos na avaliação; se desconhecida, deixar vazios e não remover alerta de movimentos no mesmo dia. Eventos posteriores à fronteira permanecem pendentes. Avaliação futura não remove pendência de hoje nem entra nos totais atuais. Valor zero explícito é válido quando confirmado.

**`eventos`** — `id_externo;investimento_codigo;tipo;data;ordem;razao_antes;razao_depois;valor_recebido;custo_baixado;moeda;observacoes`

`DESDOBRAMENTO`/`GRUPAMENTO`: razão antes/depois positivas, sem alterar custo total; quantidade fracionária resultante é preservada. Liquidação de fração exige movimento próprio; não inventar venda. `AMORTIZACAO`: bruto recebido, custo baixado e moeda obrigatórios; razão vazia. Não tratar cupom como amortização. Moeda deve ser a do investimento. Se operação corporativa exigir outros ativos, não fingir suporte: cadastrar manualmente se representável ou rejeitar com instrução.

### Regras por tipo e campos incompatíveis

| Tipo | Data do CSV | Quantidade/preço | Baixa de custo |
|---|---|---|---|
| `COMPRA`/`VENDA` | Negociação | Quantidade positiva obrigatória; preço opcional | Derivada por custo médio, campo de baixa deve ficar vazio |
| `PROVENTO` | Recebimento | Ambos vazios | Vazio; natureza importada inicialmente `DISTRIBUICAO_NAO_CLASSIFICADA`, com pendência de classificação no formulário |
| `CUPOM_TESOURO` | Recebimento | Ambos vazios | Vazio; somente Tesouro com cupom |
| `APLICACAO_CDB` | Aplicação | Ambos vazios | Vazio; bruto aumenta principal |
| `RESGATE_CDB` | Recebimento do resgate | Ambos vazios | Principal obrigatório, limitado ao remanescente |
| `APLICACAO_OUTROS` | Aplicação | Ambos vazios | Vazio; bruto aumenta custo |
| `RETIRADA_OUTROS` | Recebimento | Ambos vazios | Obrigatório informado pelo usuário, limitado ao remanescente |

Compra/venda só para ativos com quantidade (não CDB/Outros). Tipos CDB/Outros só para a classe correspondente; provento não pode substituir aplicação/resgate. Bruto e dinheiro não negativos; quantidade estritamente positiva; bruto zero em compra/venda requer observação e alerta para revisar natureza, sem fabricar renda. Taxas/retencões vazias são desconhecidas, não zero. Taxas conhecidas podem compor custo de acompanhamento de compra quando diretamente atribuíveis, preservadas separadamente, sem homologação fiscal. Taxas de venda não alteram custo histórico dos ativos remanescentes. Líquido negativo ou bruto menor que principal gera alerta para revisão, sem descartar perda real. Campos incompatíveis não são ignorados: erro por linha.

`origem_custo`: `DOCUMENTADO` ou `INFORMADO`; obrigatório. `historico_completo` não certifica homologação fiscal e posição inicial sempre identifica ausência de movimentos anteriores no aplicativo. Moeda deve existir na lista de moedas suportadas; país em ISO-3166 alfa-2 quando exigido; `ordem` inteiro positivo até 2.147.483.647.

Fronteira de avaliação: preencher os dois campos data/ordem ou nenhum. Apenas um preenchido é erro. Fronteira não pode ser posterior à data-base; deve resolver uma movimentação/evento efetivo do investimento. Sem eventos, ambos vazios. Sem fronteira conhecida, movimentos no mesmo dia permanecem pendentes. Avaliação CSV é sempre `AVALIACAO_MANUAL`; **não é abertura contratual CDB nem base automática para capitalização**. A abertura contratual é cadastrada ou explicitamente promovida pelo formulário completo, com revisão e confirmação, jamais inferida do valor importado.

Razões de split/grupamento: inteiros positivos até 12 dígitos; desdobramento exige depois > antes, grupamento exige depois < antes; igualdade é erro sem efeito. Valor recebido/custo baixado vazios nesses eventos; em amortização são obrigatórios e não negativos, baixa limitada ao custo remanescente, razões vazias. Evento de amortização não refletido na avaliação de Outros gera reavaliação. Operação corporativa envolvendo ativo novo continua fora do CSV v1; explicar limitação sem descartar fatos.

O CSV de investimentos guarda país de localização; país de emissor/domicílio é campo independente no cadastro completo. Eventos ou dados que não couberem no modelo exigem cadastro manual, nunca conversão silenciosa.

### Fluxo e critérios

1. Escolher família, versão e origem; receber arquivo local, verificar limite/cabeçalho e analisar sem persistir fatos.
2. Resolver referências de códigos já existentes, simular ordenação e projetar posição; mostrar erros por linha, alertas de ausência e candidatos a duplicidade. Para mesmo dia, ordem precisa ser única por investimento entre todos os eventos efetivos.
3. Revisar duplicados; permitir excluir linha do lote explicitamente. Antes da confirmação, erros nas linhas selecionadas bloqueiam o lote. Revalidar contra versão do banco na confirmação.
4. Confirmar em transação única as linhas selecionadas; rejeição/erro não grava fatos. Mostrar recibo: importadas, ignoradas explicitamente e pendências geradas. Preservar lote, decisões e vínculo de cada fato, sem guardar chaves ou conteúdo desnecessário.
5. Reimportação: não dobrar dados sem resolução explícita; hash de arquivo repetido é aviso, não regra de negócio. Cancelamento preserva rastreabilidade e revalida movimentos posteriores.

### Testes mínimos CSV

Cada família: arquivo válido, cabeçalho trocado/duplicado, BOM, campo entre aspas contendo `;`, data inválida, escala excessiva, branco distinto de zero, código inexistente e erro atômico. Em movimentos: compra fracionada, provento retido, CDB com principal, Outros com custo baixado, sequência de venda impossível, duplicidade legítima e ID conflitante. Em eventos: split e amortização; em avaliações: fronteira no mesmo dia. Confirmar no parser real que cada linha tem exatamente a quantidade de colunas do cabeçalho.

## 4. Esboços de telas e critérios

### Painel

```text
Peculi     Painel | Investimentos | Categorias | Importar | Dados    [tema]
[Pendências: câmbio médio inicial 1 | avaliações Outros 2 | dados 1]
[Patrimônio investido: BRL ...] [Valor atualizado: BRL ...] [Parcial?]
Categoria          Investido        Atualizado       Objetivo / progresso
Reserva            ...              ...              80% (BRL ... / ...)
Exterior           ...              ...              60% (USD ... / ...)
Fontes e datas dos últimos valores | Atualizar agora
```

Critérios: custo e mercado não se confundem; moeda de visão e data de referência visíveis; dados ausentes marcam totais e progresso como parciais, nunca zero; fonte desatualizada é identificada. Para objetivos, mostrar moeda própria e câmbio usado. Atualização manual respeita cota do provedor e permite erros parciais. Pendência leva ao investimento específico.

### Investimento

```text
Nome | tipo | moeda | categoria
[Quantidade/principal] [Custo original] [Valor atual] [fonte/data]
[Alerta: falta câmbio médio da posição inicial] [Informar]
[Alerta: Outros precisa reavaliação] [Avaliar]
Movimentações / eventos / avaliações  [+ Novo]
```

Critérios: câmbio médio inicial é inserido em BRL por unidade de moeda, com nota de origem manual e revisão; não pedir mensalmente. Outros pede avaliação do mês e depois de movimento ainda não refletido; avaliação retroativa insuficiente não remove alerta. CDB exibe saldo bruto estimado, taxa/índice e data; Tesouro exibe preço indicativo e data; nenhum é declarado valor de resgate garantido.

### Formulário de movimentação

Campos mudam por tipo. Prévia mostra quantidade/custo antes e depois sem gravar; erros específicos preservam os campos. CDB resgatado apresenta bruto, principal, impostos e taxas separados. Outros retirada requer custo baixado manual. Confirmação grava uma vez e registra origem, sem controle de caixa.

### Importação

```text
1 Família e versão -> 2 Arquivo -> 3 Prévia e duplicidades -> 4 Confirmar -> 5 Recibo
Linha | estado | investimento | problema | ação
```

Indicar cabeçalho/formato baixável, erros por campo e linhas selecionadas; erro bloqueia confirmação do lote selecionado. Receber arquivo local, não ler caminhos arbitrários do servidor. Explicar que dados ficam locais e que nenhum CSV contém chaves.

### Estados comuns e acessibilidade

Suportar vazio, carregando, sucesso, erro, dado defasado e total parcial. HTML semântico, labels associados, foco após atualização HTMX, avisos acessíveis, navegação por teclado, contraste WCAG apropriado, sem depender só de cor. Responsividade desktop/mobile. Dark padrão e light persistido; validar contrastes reais das cores da identidade, ajustando texto/superfícies sem descaracterizar paleta. Usar timezone local configurado para mês calendário e datas civis sem conversão UTC indevida.

## 5. Plano de validação de fontes e fiscal

| Frente | Procedimento | Critério de saída | Dependências |
|---|---|---|---|
| brapi | Com chave pessoal local, testar ao menos ação, FII e ETF brasileiro, símbolo inválido, erro/429, dados e franquia | Registrar resposta sanitizada, preço, moeda, horário, cobertura, licença e limites gratuitos reais; sem chave em logs | Chave criada pelo usuário |
| EUA | Testar ao menos um stock, REIT e ETF com fonte gratuita candidata, inclusive fim de dia e preço não ajustado | Registrar cobertura, defasagem, licença, cota e comportamento sem chave/erro; se falhar, selecionar outra fonte ou manter manual | Chave gratuita pessoal |
| CDI | Conferir documentação oficial de unidade/série e dados em dias úteis, lacunas e revisão | Exemplo de contrato 100%/110% CDI reconciliado com fonte documentada, fórmula e arredondamento versionados | Metadados e regra contratual |
| Tesouro | Conferir metadados do CSV e o significado de preço de venda do investidor; testar tipos/vencimentos e datas | Identidade do título e preço selecionado justificados; detectar ausência/revisão e não baixar por título | Fonte oficial/metadados |
| PTAX | Consultar compra/venda, data útil e ausência em feriado; validar preço/horário | Registrar finalidade, lado e data solicitada/obtida; regra de dias sem cotação verificada por finalidade | BCB e norma aplicável |
| Fiscal | Analisar lei, IN RFB 2.180/2024 e alterações, instruções anuais da DAA e regras brasileiras por ativo | Matriz fonte/artigo/vigência/tipo/evento/dados/dúvidas; validar posições iniciais e câmbio médio manual | Fontes oficiais acessíveis; revisão especializada quando necessária |

Fontes e prazos de validade podem mudar. Sem a validação fiscal, **não rotular equivalente em BRL ou câmbio médio como apuração fiscal correta**. A ausência de testes com chave não impede finalizar o modelo de contratos, mas bloqueia prometer cobertura automática real.

## 6. Ordem e critérios de conclusão

1. Revisar esta especificação e compatibilidade com exemplos reais anonimizados; ajustar contratos e telas.
2. Prova técnica de dependências e fontes, documentação de resultados/limites.
3. Modelo e migrações SQLite, testes de precisão e reprocessamento de fatos.
4. Cadastros, categorias, movimentações e alertas, seguidos de importação atômica.
5. Provedores gratuitos, cache/cota e cálculo de valor atualizado; validar CDB/Tesouro antes de disponibilizar como confiáveis.
6. Testes de acessibilidade, segurança local, recuperação de falhas e fluxos completos. Sem backup automático nesta versão; documentar localização do banco e o risco de perda.

Critério de conclusão global: fluxos aceitos cobertos por testes; pendências fiscais e cobertura de provedores explicitadas na interface/documentação. Nenhuma geração ou cálculo de IRPF é parte da entrega.
