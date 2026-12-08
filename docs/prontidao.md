# Prontidão para implementação — resultado das validações

Consulta e execução: **07/12/2026**. Escopo: planejamento de aplicação local para pessoa física residente no Brasil, sem cálculos ou geração de IRPF. Este documento prevalece sobre propostas técnicas anteriores quando houver conflito. Requisitos aprovados pelo usuário continuam em vigor.

## Conclusão

**Pronto para iniciar a implementação local em Go + HTMX + SQLite.** Não há decisão de produto bloqueando a base. Há condições de ativação de integrações e testes de entrega que não podem ser declarados concluídos antes de existir a implementação ou sem credenciais. Em particular, **não está comprovada a cobertura gratuita real de todos os ativos brasileiros e americanos**. Não apresentar integrações como funcionando antes de testá-las com chave própria no ambiente local.

O planejamento não exige que o usuário forneça chaves pelo chat, contrate serviço pago ou aceite cálculo fiscal presumido. O núcleo deve permitir cadastros/CSV mesmo sem chave. Stocks, REITs e ETFs permanecem tipos de primeira classe; falta de cotação automática não os transforma em Outros.

Revisão independente concluída após corrigir duplicidades, datas por evento, campos CSV incompatíveis, classificação de proventos e abertura contratual CDB. Não foram identificados bloqueios concretos persistentes para começar localmente. Os contratos esclarecem o comportamento esperado; sua implementação funcional ainda terá de passar pelos testes de aceitação.

## 1. Resultados executados

Provas reproduzíveis em [`validacao/`](validacao/README.md), módulo separado da aplicação.

| Validação | Resultado e limite |
|---|---|
| APD decimal | Soma `0.1 + 0.2 = 0.3`, divisão inexata, half-even e baixa total sem resíduo passaram. |
| SQLite local sem CGO | Round-trip TEXT, rollback, unicidade, WAL, FK por conexão e 20 escritas concorrentes passaram em macOS/arm64. |
| Compatibilidade Go | Provas passaram com Go 1.26.11 e Go 1.27.4. O driver exige Go mínimo 1.26.0. |
| Compilação Linux | Binários de teste compilados para Linux amd64 e arm64, CGO=0, cerca de 11 MiB cada. **Não executados em Linux.** Docker instalado, mas daemon indisponível; runtime Docker é gate de distribuição, não do início local. |
| Concorrência e ferramentas | `go test -race`, `go vet` e `govulncheck v1.10.0` passaram no módulo de prova. Nenhuma vulnerabilidade encontrada na consulta; não garante ausência futura nem cobre código ainda inexistente. |
| CSV | Seis famílias, fixtures fictícias, número de colunas, formatos, referências e rejeições estruturais passaram. Corrigida coluna excedente no exemplo antigo de provento. Ainda não é teste de importador funcional. |
| Paleta | Texto creme/grafite: 11,11:1; cinza/carvão: 6,04:1; grafite/amarelo: 7,73:1. Amarelo sobre creme: 1,44:1, inadequado para texto normal. |
| brapi sandbox | `GET /api/quote/PETR4` retornou preço, BRL e horário; FII fora do sandbox retornou 401 sem token. Isso **não** prova cobertura de FII/ETF no plano grátis. Símbolo inválido sem token também retorna 401 antes de validar símbolo. |
| BCB CDI | Série 12 retornou dados públicos. Metadados SGS confirmaram **percentual ao dia**, frequência diária e seis casas de divulgação. |
| BCB PTAX | Dia útil retornou compra/venda e horário; domingo retornou lista vazia. Não substituir ausência por zero. |
| Tesouro | CSV oficial e metadados PDF baixados/analisados. Metadados resolvem diferença D0/D+1 e admitem revisões. |
| EUA | Demo Alpha Vantage retornou cotação IBM com último pregão; SPY e O retornaram somente mensagem exigindo chave própria, com HTTP 200. Não tratar HTTP 200 como cotação válida. Cobertura ETF/REIT continua não demonstrada. |
| HTMX e fontes | Pacote HTMX 2.0.11 baixado, integridade SHA-512 conferida contra registro npm. Licença 0BSD. Nunito: SIL OFL 1.1. |
| Fiscal | Lei 14.754/2023 pela Câmara; IN RFB 2.180/2024 em consulta pública oficial; Perguntas e Respostas IRPF 2026 oficial, versão 1.00, consultados. Matriz abaixo. Não é homologação contábil. |

## 2. Decisões técnicas fechadas para começar

- **Go:** mínimo 1.26.0; build inicial com patch 1.26.11, CI também em 1.27.4. Atualizar o `go.mod` da aplicação somente ao iniciar implementação. Sem framework HTTP obrigatório; `net/http` + `html/template`.
- **SQLite:** `modernc.org/sqlite v1.64.0`, Go puro, BSD-3-Clause; **decimal:** `github.com/cockroachdb/apd/v3 v3.2.3`, Apache-2.0. Incluir avisos de licença e dependências transitivas no pacote distribuído. Versões/`go.sum` de prova preservados, não dependências adicionadas ao aplicativo.
- **HTMX 2.0.11** local e CSS próprio; sem React/SPA/build Node obrigatório. Fonte Nunito local com licença. Templates/arquivos incorporados com `embed`.
- **Decimal:** contexto 34 algarismos, half-even para acompanhamento; totais BRL/USD de entrada até duas casas, quantidades/preços/câmbio até oito, taxas até seis. Limites de magnitude iniciais: totais até 15 dígitos inteiros, quantidade/preço até 12 e câmbio/taxas até seis; rejeitar overflow/escala em vez de truncar. Projeções internas podem exigir mais casas que entrada. Preservar bruto informado. Nenhum arredondamento desta política deve ser rotulado como regra fiscal.
- Persistir fatos decimais em `TEXT`; ausência em `NULL`, não `0`. Validar texto canônico no domínio e restrições aplicáveis. Agregar monetários com decimal em Go, não `SUM(CAST(... AS REAL))` no SQLite. Esquema final e migrações são trabalho de implementação coberto por testes.
- Datas civis ISO separadas de timestamps UTC de obtenção/auditoria. Fuso de uso local configurado, usado para mês de avaliação e limites de atualização. Preservar ordem no mesmo dia.
- Bind a `127.0.0.1`, sem login; permitir somente Host esperado e origem local, CSRF em mutações, limites e timeouts. Sem exposição pública ou implementação de backup automático.
- Configuração candidata: `PECULI_DB_PATH`, `PECULI_PORT`, `PECULI_TIMEZONE`, `BRAPI_TOKEN`, `ALPHAVANTAGE_API_KEY`. Banco/pasta local com permissão restrita; não persistir segredos. Não ler ou pedir chaves pelo chat.
- HTMX: configurar tratamento de HTTP 422 para exibir erros no fragmento (o padrão não troca respostas 4xx); HTML completo em navegação normal, 303 após POST não-HTMX e fragmento/redirect explícito no fluxo HTMX. Desabilitar avaliação dinâmica e scripts em respostas (`allowEval=false`, `allowScriptTags=false`, `selfRequestsOnly=true`); listeners em JS local, sem `hx-on` com código dinâmico. CSP compatível com assets locais e sem dados de usuário em HTML seguro arbitrário.

## 3. Fontes e regras de atualização

### CDI/CDB

Fonte: [SGS série 12](https://api.bcb.gov.br/dados/serie/bcdata.sgs.12/dados?formato=json&dataInicial=01/12/2026&dataFinal=06/12/2026). [Metadados públicos](https://www3.bcb.gov.br/sgspub/consultarmetadados/consultarMetadadosSeries.do?method=consultarMetadadosSeriesInternet&hdOidSerieSelecionada=12), inclusive abas de dados básicos e metodologia.

A série já é **% ao dia**, não taxa anual a converter por 252. Estimativa matemática candidata para CDB percentual do CDI: produto dos fatores `1 + (CDI_diario / 100) × (percentual_contratado / 100)`. Exemplo sintético de dois dias a 1% diário e 110%: R$ 10.000 → R$ 10.221,21; prova executada. Não confundir isso com conciliação de um extrato real ou regra de arredondamento B3/contrato.

Definir intervalo contratual como datas explícitas e exibir último dia efetivamente capitalizado. Não capitalizar feriados/fins de semana fictícios. Série sem observação em dia esperado exige diagnóstico, não assumir CDI zero. Aplicação, resgate, carência, indexação e eventual deságio precisam ser respeitados por contrato.

**Posição inicial CDB:** custo/principal original não revela juros já acumulados. Exigir saldo bruto de abertura com data para iniciar estimativa confiável, ou deixar valor atualizado manual/pendente. Esse dado usa avaliação identificada como `ABERTURA_CONTRATUAL`, diferente de conciliação comum, sem alterar custo. Não inventar juros anteriores ao corte. Para resgate parcial, registrar principal e bruto separados; projeção de rendimento remanescente depende de que a parcela retirada seja representável pelo contrato. Se não for, pedir nova conciliação/base explícita e suspender estimativa até resolução.

Para contratos prefixados/IPCA+, registrar indexador e condições sem prometer fórmula automática ainda não validada. Nunca aplicar fórmula CDI a outro indexador. Este é limite de ativação de uma calculadora específica, não proibição de cadastrar o investimento.

### Tesouro: correção de preço de referência

[CSV e catálogo oficial](https://www.tesourotransparente.gov.br/ckan/dataset/taxas-dos-titulos-ofertados-pelo-tesouro-direto); [metadados PDF](https://www.tesourotransparente.gov.br/ckan/dataset/df56aa42-484a-4a59-8184-7676580c81e3/resource/1a8eb2e3-4902-4a38-a1eb-6410f23d90de/download/taxa.pdf).

- `PU Compra Manha`: compra, liquidação D+1.
- `PU Venda Manha`: venda, liquidação D+1.
- **`PU Base Manha`: preço pela taxa de venda com liquidação D0; o metadado o indica expressamente para marcar a mercado os títulos adquiridos. Esse é o preço de referência da carteira.**

Preservar todos os campos recebidos; não tratar como valor líquido garantido de resgate. Série diária, divulgada no primeiro dia útil após fechamento; atraso compatível com calendário não é falha automaticamente. Tipos/vencimentos identificam título, não ticker adivinhado. Cupons e amortizações são eventos separados. Arquivo completo importado idempotentemente; ETag/Last-Modified usados só se o servidor os suportar. Permitir revisões sem perder procedência. Não prometer endpoint incremental inexistente.

### brapi e EUA

brapi: [preços/limites](https://brapi.dev/pricing), [termos](https://brapi.dev/legal/terms-of-use). Plano gratuito anunciado com 1.000 consultas mensais, uma por ativo e uma simultânea; franquia de teste Pro não é cobertura permanente. Implementar adaptador isolado com validação de resposta, fila serial e orçamento. Antes de liberar cobertura, testar chave gratuita em ação, FII e ETF, documentar direito de uso e erros. Sem chave: sandbox apenas, com status explícito.

Alpha Vantage: [FAQ](https://www.alphavantage.co/support/#api-key), [planos](https://www.alphavantage.co/premium/), [termos](https://www.alphavantage.co/terms_of_service/). Candidato inicial para EUA por oferecer chave gratuita e limite declarado de 25 consultas/dia. Termos não ficaram acessíveis nesta rodada (403); **não afirmar licença gratuita irrestrita**. Ativação depende de confirmar termos e endpoint diário não ajustado para stock, REIT e ETF com chave própria. Se não atender, trocar o adaptador por fonte gratuita validada, sem mudar o domínio. Nenhuma assinatura paga ou scraping de endpoint não documentado é fallback automático.

Guardar payload mínimo necessário sem chave, data de mercado e data de obtenção. Dados ajustados por splits/dividendos não podem ser usados como preço bruto com quantidade não ajustada. HTTP 200 com `Information`, erro ou resultado vazio é indisponibilidade, não preço zero.

**Cotas:** tentativa automática no máximo uma vez/dia por recurso, impedir tempestade de retries; última tentativa distinta de última cotação válida. Manual respeita limites, exibe consumo estimado e pode tentar antes de amanhã quando permitido. O consumo real pode divergir se chave for usada fora do aplicativo; informar isso. Selecionar apenas posições abertas e compartilhar dados por ativo/índice entre posições. Falha conserva último valor datado; nunca apagar histórico. Atualização deve buscar datas novas, lacunas e janela recente de revisões, não consultar de novo todo histórico sem necessidade.

### Câmbio

[PTAX oficial](https://olinda.bcb.gov.br/olinda/servico/PTAX/versao/v1/odata/CotacaoDolarDia(dataCotacao=@dataCotacao)?@dataCotacao='12-04-2026'&$format=json): ambos os lados disponíveis. Domingo testado retorna `value: []`. Para conversão patrimonial atual, usar última referência conhecida até a data-alvo, com data visível. Para finalidade fiscal, não aplicar silenciosamente essa política como regra legal: quando a data requerida não tem observação e a regra de substituição ainda não foi verificada, manter pendência ou referência manual explícita. Sem cotação cambial atual, a falta do câmbio médio de abertura não deve inutilizar os valores originais nem ser confundida com falta de preço atual.

## 4. Matriz fiscal para a base, sem cálculo tributário

Fontes efetivamente consultadas:

- [Lei 14.754/2023, versão atualizada da Câmara](https://www2.camara.leg.br/legin/fed/lei/2023/lei-14754-12-dezembro-2023-795058-normaatualizada-pl.html).
- [IN RFB 2.180/2024 — consulta oficial](https://normasinternet2.receita.fazenda.gov.br/#/consulta/externa/136603), [resposta pública multivigente consultada](https://normasinternet2.receita.fazenda.gov.br/api/consulta-externa/ato/136603/visao/multivigente). Conferidos segmentos não omitidos/não tachados; revisar novamente vigência ao implementar futura função fiscal.
- [Perguntas e Respostas IRPF 2026, v1.00 de 23/04/2026](https://www.gov.br/receitafederal/pt-br/centrais-de-conteudo/publicacoes/perguntas-e-respostas/dirpf/p-r-irpf-2026-v1-00-2026-04-23.pdf). Refere-se à declaração de 2026/ano-calendário 2025; não deve ser aplicado como manual universal de todos os anos posteriores.

| Tema verificado | Fonte | Consequência no modelo |
|---|---|---|
| Regime exterior atual e legado | Lei arts. 3, 46 e 47; P&R 639–641 | Não exigir origem do dólar no novo fluxo; preservar período e documentos de fatos antigos sem apuração retroativa automática. |
| Custo declarado de aplicação estrangeira | P&R 474, pp. 222–223 | Custo em reais ajustado por aplicações/resgates; conversão pela cotação de fechamento **venda na aquisição**. Preservar cada compra, moeda e data; não usar taxa atual para custo. Sem campo de custo BRL informado, equivalente é derivado. |
| Rendimentos de não controladas | IN arts. 8–10; P&R 138 e 474 | Stock/REIT/ETF não implica controle societário. Base orientada a aplicações diretas não controladas; trust/controladas não são funcionalidades prometidas nesta versão. Preservar tipo/natureza e recebimento. |
| Conversão geral e exceções | Lei art. 15; IN art. 57; P&R 171 | Fechamento venda no fato gerador dentro do regime aplicável; registrar finalidade, data e lado. Não aplicar regra única a todo “Outros”. |
| Imposto estrangeiro | IN art. 12, §§ 2–5; P&R 140 | **Compra no dia do pagamento**; vincular imposto ao rendimento/investimento correspondente, com país, moeda, data e possibilidade de restituição. Não criar crédito fiscal automaticamente. |
| Perdas comprovadas | IN art. 11; Lei art. 9 | Conservar eventos e referências de comprovantes, não somente totais anuais. Sem controle de compensação de perdas nesta versão. |
| Média ponderada Brasil | P&R 719–720 | Média ponderada e consolidação da mesma espécie mesmo em instituições distintas; compatível com não controlar corretoras. |
| Split | P&R 722 | Quantidade muda, custo total permanece. Não confundir bonificação com split (P&R 721). |
| Opções transitórias/atualização | Lei art. 14; IN arts. 48 e seguintes; P&R 646 | Histórico informado pode incorporar escolhas documentadas. Câmbio médio manual não prova nem reconstrói sozinho todos os ajustes fiscais. Registrar observações e lacunas, sem inventar base fiscal. |

### Ajustes necessários ao cadastro

- Diferenciar país de localização, país de domicílio/emissor e país do imposto. Em CSV `pais` significa localização informada do investimento; não inferir domicílio de um ETF pela bolsa americana. Permitir informações adicionais no formulário.
- Proventos: natureza (`DIVIDENDO`, `JUROS`, `JCP`, `DISTRIBUICAO_NAO_CLASSIFICADA` ou equivalente), bruto e retenções; não presumir que toda distribuição REIT seja dividendo. Reclassificação preserva revisão e pode gerar evento de capital separado. Eventos não representáveis geram pendência, não conversão silenciosa.
- Preservar data de negociação, liquidação e recebimento quando distintas. Para CSV simplificado, `data` é data de negociação de compra/venda e data de recebimento de provento/resgate; se forem necessários outros fatos/datas, usar formulário completo e sinalizar incompletude fiscal. Não escolher data fiscal definitiva a partir de um campo genérico sem contexto.
- Identificadores de emissor/ativo (incluindo CNPJ quando aplicável) e referências textuais a documentos são dados de cadastro, não controle de corretora. Documentos em si não são anexados automaticamente nem exigem leitura arbitrária de caminho local.
- Posição inicial estrangeira pede somente custo original e, por notificação persistente, câmbio médio histórico manual. Média ponderada pelos custos originais; se houver custo anterior já declarado ou ajuste fiscal, usuário deve fundamentar a taxa/observação. Preenchimento remove pendência cadastral, **não garante equivalência à declaração anterior ou homologação fiscal**.

Para regras anuais posteriores, particularidades brasileiras de fundos/renda fixa, distribuições complexas, taxas dedutíveis e eventos não cobertos: preservar fatos e marcar classificação pendente. Como não há apuração de IRPF nesta entrega, essas dúvidas não bloqueiam construir a base; bloqueiam apenas alegar relatório fiscal correto. A validação aqui não é aconselhamento contábil e não promete que uma posição sem histórico se torna fiscalmente completa só com uma taxa média.

## 5. CSV e fluxos fechados para desenvolvimento

Famílias v1 e cabeçalhos definitivos **para a implementação inicial** estão em [`especificacao-v1.md`](especificacao-v1.md) e arquivos correspondentes em [`validacao/fixtures/`](validacao/fixtures/). Versão é metadado do lote escolhido na tela. Formatos não são inferidos por locale. Mudança de contrato após publicação exige nova versão.

Divergências dos primeiros esboços resolvidas:

- Categoria usa `codigo` estável e investimento usa `categoria_codigo`; importar categorias explicitamente antes de investimentos.
- CDB inclui `data_contratacao`, indexador e percentual. Não representa juros anteriores a uma posição inicial sem avaliação de abertura.
- Avaliação referencia fronteira `(data, ordem)` dos movimentos refletidos; data isolada não elimina aviso no mesmo dia. Se fronteira desconhecida, preservar avaliação sem certificar cobertura de eventos.
- `custo_baixado` explícito para resgate CDB, retirada Outros e amortização, nunca substituído por bruto recebido.
- Custo BRL não é coluna de entrada. Câmbio médio inicial permanece preenchimento posterior com alerta e revisão, não obrigação mensal.
- CSV v1 aceita impostos/taxas apenas na moeda do investimento e uma retenção por movimento. Imposto zero explícito difere de desconhecido. Formulário completo permite múltiplas retenções/moedas; não reduzir dados para caber na planilha.
- Prévia não grava fatos; confirmação atômica revalida banco, registra linhas explicitamente ignoradas e não ignora duplicidade silenciosamente. IDs externos têm origem/investimento como escopo. Mesmo ID/conteúdo diferente exige correção ou nova identificação legítima, não sobrescrita silenciosa.

Telas da especificação mantidas. Paleta fechada: creme/grafite para texto principal; cinza/carvão para secundário; grafite sobre botão amarelo. No light, amarelo/argila/sálvia não servem como texto normal sobre creme; usar como preenchimento/marcador com texto escuro. Contraste numérico passou; testes de navegador, teclado e foco ficam na implementação.

## 6. Plano executável de implementação e gates

| Etapa | Entrega e testes de aceitação | Bloqueios externos |
|---|---|---|
| 1 — Fundação | Go/toolchain, SQLite/migrações, decimal, servidor loopback, temas/assets locais; smoke HTTP e testes SQLite | Nenhum para desenvolvimento macOS local |
| 2 — Domínio | Cadastros, categorias/metas, movimentos, custo médio e revisões; compra fracionária, venda parcial/total, split, amortização, corte inicial, operação retroativa inválida | Nenhum; não produzir apuração fiscal |
| 3 — Manual e alertas | Outros, fronteira de avaliação, saldo inicial, câmbio médio; alertas persistentes e totais parciais; formulários HTMX e validação 422 | Nenhum |
| 4 — CSV | Seis famílias, modelos, parse, preview, duplicidade, transação, recibo/cancelamento; testes de erro por linha e ausência de gravação parcial | Nenhum |
| 5 — Fontes públicas | Adaptadores BCB/Tesouro, cache, cota e procedência; dados ausentes, revisões e períodos sem observação | Fontes acessíveis; erro de rede tem fallback explícito |
| 6 — Fontes com chave | brapi e provedor EUA, testes reais stock/REIT/ETF/ação/FII/ETF, licença e limite; só indicar integração validada após passar | Chave local + termos/cobertura. Não encerrados nesta rodada |
| 7 — Estimativas e entrega | CDI conforme contrato com conciliação e abertura, avaliações manuais, metas multimoeda; testes de fluxo, acessibilidade e segurança; binário local e eventual Docker | Extrato/condições anonimizados para conciliação; Docker runtime disponível se for distribuído |

Para primeira entrega local, manual é fallback operacional, **não substitui o compromisso de validar cobertura gratuita automática dos EUA**: concluir gate 6 antes de afirmar que esse requisito foi atendido. Se nenhum serviço gratuito cobrir a carteira dentro dos limites aceitos, registrar impedimento e apresentar alternativas gratuitas/manual sem contratar API.

Casos obrigatórios adicionais de implementação: agrupamento com quantidade fracionária não descartada; rendimentos negativos/perda em resgate com principal informado; total encerramento a zero; amortização de Outros ainda não refletida exige avaliação; falha de fonte não vira zero; objetivo >100%; custo convertido com referência histórica distinto de valor atual a câmbio de visualização; retry do mesmo POST não duplica operação.

**Nenhum código funcional de investimento foi implementado nesta rodada.** Apenas provas isoladas e fixtures de especificação. Testes existentes da aplicação continuam como referência do protótipo, não prova de correção fiscal.

## 7. Identificação das evidências consultadas

Arquivos oficiais baixados ficaram fora do repositório; não incluir 14 MB de histórico ou documentos externos automaticamente. Hash SHA-256 permite identificar o conteúdo desta rodada; a fonte pode atualizar o arquivo depois.

```text
P&R IRPF 2026 PDF: f3740385c07fa4dc52f8614d009dd5bd038fbeb8bd935f89da4e9bc26ed2a3b0
IN 2180 JSON multivigente: 611cf4edb00f22a9fa58d6f28d350eb5f94544726e759155d3432db43ac4e896
Tesouro metadados PDF: eebabe5da6f3ad62aea4c32a85c2e9b20171b6766bc2b1de5948841623a8847c
Tesouro CSV: 8dad0866f2c35433c50a4e9706bdf8a60259287f1a049f6c894817c9e6b28d3f
```

Resultados de acesso, respostas sem dados e condições não verificáveis foram mantidos como limites, não convertidos em evidências de cobertura. Nenhum segredo foi solicitado ou gravado.
