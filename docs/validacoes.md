# Validações de planejamento — rodada 1

**Registro histórico da primeira rodada**, não implementação nem homologação fiscal. Os resultados posteriores e correções estão em [prontidão](prontidao.md), que prevalece sobre pendências deste registro. Consultas realizadas em 07/12/2026; limites e documentação de terceiros podem mudar. Público-alvo confirmado: pessoa física residente fiscal no Brasil.

## 1. Fontes gratuitas: evidências e consequências

### Brasil — brapi

A [página de preços](https://brapi.dev/pricing) consultada informa para o plano gratuito: 1.000 requisições por mês, um ativo por requisição, até três meses de histórico e uma requisição simultânea. O sandbox sem token é limitado; não equivale à cobertura da conta gratuita. A página também anuncia consultas de teste com dados Pro; não confundir essa franquia de demonstração com cobertura gratuita permanente.

**Consequências propostas:** fila serial, controle local de orçamento, cache por ativo/data e proteção contra repetição automática após erro. Atualizar apenas investimentos em carteira, sem consultas desnecessárias de posições encerradas. Atualização manual também consome franquia e não pode contornar os limites. Aproximadamente 30 ativos atualizados em 22 pregões exigiriam 660 consultas mensais, antes de outros usos; o limite não permite prometer cobertura diária ilimitada.

Pendente: validar com chave gratuita cobertura real de ações, ETFs e cotações de FIIs, autenticação, semântica dos preços e licenciamento. Não inferir cobertura a partir da tabela de preços convertida para texto, que perde os marcadores de disponibilidade.

### CDI — Banco Central

A consulta pública abaixo respondeu HTTP 200, com datas e valores decimais, sem autenticação:

<https://api.bcb.gov.br/dados/serie/bcdata.sgs.12/dados?formato=json&dataInicial=01/12/2026&dataFinal=04/12/2026>

**Resultado:** viabilidade técnica inicial confirmada para obter observações da série 12. Isso não valida sozinho unidade, fórmula contratual nem calendário. Não tratar a observação como taxa anual nem aplicar simplesmente a última taxa a todo o passado. Confirmar metadados oficiais, convenção de dias úteis e precisão antes de especificar a estimativa do CDB. Manter prazo, percentual contratado, datas de aportes/resgates e condições específicas por aplicação; aplicações com contratos diferentes não podem ser fundidas apenas por terem o mesmo nome.

### Câmbio — PTAX do Banco Central

Consulta pública respondida com cotações de compra, venda e horário de referência, sem autenticação:

<https://olinda.bcb.gov.br/olinda/servico/PTAX/versao/v1/odata/CotacaoDolarDia(dataCotacao=@dataCotacao)?@dataCotacao='12-04-2026'&$format=json>

**Consequência proposta:** modelo precisa distinguir lado da cotação, moeda base/cotada, finalidade, data solicitada, data efetiva, fonte e obtenção. Guardar compra e venda: a legislação consultada exige lados diferentes para situações diferentes. Dias sem observação precisam de regra explícita por finalidade; nunca criar uma cotação fictícia para preencher o calendário. Preservar separadamente a taxa efetiva informada pelo usuário.

### Tesouro Direto — Tesouro Transparente

O [catálogo oficial](https://www.tesourotransparente.gov.br/ckan/dataset/taxas-dos-titulos-ofertados-pelo-tesouro-direto) e seu recurso CSV responderam. O arquivo foi baixado e analisado: cerca de 14 MB e 179 mil registros nesta consulta, delimitador `;`, decimais com vírgula, datas `DD/MM/AAAA`.

Colunas verificadas: `Tipo Titulo`, `Data Vencimento`, `Data Base`, `Taxa Compra Manha`, `Taxa Venda Manha`, `PU Compra Manha`, `PU Venda Manha`, `PU Base Manha`.

Tipos encontrados: Selic, Prefixado, Prefixado com Juros Semestrais, IPCA+, IPCA+ com Juros Semestrais, IGPM+ com Juros Semestrais, Educa+ e Renda+ Aposentadoria Extra. Isso comprova registros no histórico, não oferta atual ou cobertura diária sem lacunas de todos os vencimentos.

**Consequências propostas:** identificar título por tipo e vencimento, armazenar quantidade fracionária, preservar os diferentes preços e taxas. Na rodada seguinte, os metadados confirmaram **PU Base Manhã (D0)** para marcação a mercado; não confundir com PU Venda Manhã (D+1). Separar marcação a mercado de rentabilidade contratada. Títulos com cupons ou amortizações precisam de eventos; cotação sozinha não descreve o fluxo de caixa.

O recurso observado é um arquivo completo: não prometer download incremental por data sem um endpoint que o permita. Fazer importação local idempotente e usar requisição condicional se o servidor oferecer ETag/Last-Modified. Inserir observações faltantes e tratar revisões sem apagar a rastreabilidade. Evitar baixar o histórico inteiro para cada título ou a cada abertura de página.

### EUA — Alpha Vantage, candidato não aprovado

A [FAQ oficial](https://www.alphavantage.co/support/#api-key) e a [página premium](https://www.alphavantage.co/premium/) consultadas informam limite padrão gratuito de **25 requisições por dia**. A FAQ oferece cadastro para chave gratuita e diferencia dados em tempo real/atrasados de dados gratuitos; não presumir preço intradiário gratuito.

**Pendente para escolher a fonte:** testar, com chave, um stock, um ETF e um REIT reais; validar preço diário não ajustado, data, moeda, cobertura e termos. Não criar conta pelo usuário nem depender de chave de demonstração para cobertura real. Documentar quais endpoints são efetivamente gratuitos. Caso a carteira ou cobertura exceda o plano, validar outra fonte gratuita ou permitir atualização escalonada/manual, sem prometer atualização diária de todos os ativos.

Preços históricos ajustados por dividendos/desdobramentos não devem ser usados inadvertidamente com quantidades históricas não ajustadas. Escolha de endpoint exige verificar esse aspecto para evitar dupla contagem.

## 2. Pesquisa fiscal: avanço verificável

O acesso direto ao Planalto falhou, mas foi possível consultar a **versão atualizada disponibilizada pela Câmara dos Deputados** da [Lei nº 14.754/2023](https://www2.camara.leg.br/legin/fed/lei/2023/lei-14754-12-dezembro-2023-795058-normaatualizada-pl.html). Estes achados não substituem a análise das normas complementares, instruções anuais e eventuais alterações fora da consolidação consultada.

### Trechos verificados e impacto na base

- **Arts. 2º e 3º:** tratamento de aplicações financeiras no exterior para pessoa física residente no País; a definição inclui títulos de renda fixa/variável, cotas de fundos e participações não tratadas como controladas. Distinguir país, natureza do investimento e tipo de rendimento; não considerar todo ativo estrangeiro automaticamente sujeito ao mesmo regime.
- **Art. 3º, § 1º, II e § 2º:** inclui variação cambial nos rendimentos e relaciona recebimento, resgate, amortização, alienação, vencimento e liquidação. Preservar moeda, valores, custo e datas dos eventos, não apenas saldos anuais. Valorização não realizada exibida no painel não equivale automaticamente a rendimento tributável.
- **Art. 4º, §§ 2º e 3º:** para o imposto pago no exterior, especifica cotação de fechamento para **compra** no dia do pagamento e diferencia imposto passível de restituição/compensação. Além do bruto, registrar país, moeda, valor e data do imposto; retenção não implica automaticamente imposto compensável. Prever observações e referência documental sobre restituição/ajustes sem calcular crédito nesta versão.
- **Art. 9º:** compensação de perdas depende de documentação hábil e idônea. A base precisa conservar eventos e permitir referência a comprovantes, inclusive quando o histórico foi importado ou corrigido.
- **Art. 15:** regra geral de conversão pela cotação de fechamento para **venda** na data do fato gerador, ressalvadas disposições específicas. Não existe uma única coluna genérica de câmbio que resolva todos os usos.
- **Arts. 46, IX, e 47, II:** revogação do art. 24 da MP nº 2.158-35/2001 e efeitos, para esses dispositivos, a partir de 01/01/2024. A distinção antiga de origem dos recursos não será regra obrigatória do novo fluxo. Dados legados e escolhas históricas não devem ser apagados por esse motivo.
- **Art. 14:** houve opção transitória de atualização de bens e direitos. Uma posição inicial pode ter custo fiscal documentado diferente de uma reconstrução simples das compras. Preservar valor declarado e sua justificativa separadamente, sem reavaliar automaticamente custos fiscais pela cotação atual.

### Limites e próximas verificações fiscais

Não foram homologados: regulamentação consolidada da IN RFB nº 2.180/2024 e alterações, instruções anuais da DAA, critérios detalhados para ativos brasileiros, taxas incorporáveis ao custo, critérios de custo por tipo de ativo, tratamento de eventos corporativos e particularidades de distribuições dos REITs. Não assumir que a classificação comercial de todo pagamento como “dividendo” descreva sua natureza fiscal.

A classificação “Outros” é operacional, não uma classificação fiscal. Categorias livres e objetivos também não alteram o regime do investimento. Investimentos ou eventos de períodos anteriores a 2024 devem preservar a identificação do período e eventuais lacunas; sem automatizar regras antigas ou novas nesta fase.

## 3. Refinamentos propostos para a modelagem

Estes são recomendações técnicas a detalhar, não novas funcionalidades aprovadas implicitamente:

1. Separar **ativo negociável** de **aplicação/contrato** de renda fixa. Ticker não é identificador universal; emissor, país, bolsa, moeda e vencimento podem ser relevantes mesmo sem controlar corretoras.
2. Preservar fatos originais e derivar posições. Custo de acompanhamento, valor atualizado e eventual custo fiscal documentado são conceitos diferentes. Não chamar o custo mostrado no painel de base fiscal homologada.
3. Datas de negociação, liquidação, recebimento e pagamento de imposto podem divergir; campos e validações devem respeitar o tipo de evento.
4. Projeções de quantidade/custo devem ser reproduzíveis, sem arredondar o acumulado a cada lançamento. Definir precisão decimal antes do esquema SQL. Não usar `REAL` do SQLite para fatos monetários exatos.
5. Rastrear criação, origem (manual/CSV/provedor), lote de importação e correções. Proposta: correções preservam revisão anterior; cancelamento não apaga a evidência original. Definir fluxo simples antes de implementar.
6. Falta de câmbio ou cotação não vira zero: mostrar pendência e identificar totais parciais. Uma falha do provedor não deve bloquear o registro de movimentação.
7. Os alertas de Outros seguem o mês calendário local. Avaliação futura não satisfaz indevidamente a obrigação do mês atual. Definir fuso local explicitamente na implementação.
8. Execução local deve vincular HTTP a loopback por padrão; ausência de login não autoriza exposição em todas as interfaces. Recursos HTMX, CSS e fontes devem ser locais para a interface não depender de CDNs.

## 4. Próximas decisões e critérios de saída

- **Confirmado pelo usuário:** APIs gratuitas podem exigir cadastro e chave própria. Aplicação sem login, acessível somente por loopback. Chaves por variáveis de ambiente, sem persistência no SQLite ou exposição em logs/páginas. Validar cobertura real com os ativos que ele pretende acompanhar e estimar consumo; testes autenticados continuam pendentes. Não solicitar chaves pelo chat nem incluí-las em CSV ou arquivos versionados.
- Completar pesquisa fiscal com fontes oficiais, mantendo registro dos pontos não resolvidos. Não bloquear o restante do planejamento por não existir motor tributário nesta versão.
- Especificar esquema e contratos de domínio; exemplos de compras fracionárias, venda parcial, split, amortização, posição inicial sem histórico, dois CDBs com taxas diferentes e conversão para meta em USD.
- Desenhar modelo CSV com decimal/datas/moedas inequívocos, identificadores de linha e confirmação atômica por lote. Detecção de duplicidade deve permitir revisão, pois lançamentos idênticos podem ser legítimos.
- Detalhar páginas HTML e fragmentos HTMX: painel, categorias/metas, investimento/movimentações, importação e pendências de atualização.

Sem implementação funcional nesta rodada.
