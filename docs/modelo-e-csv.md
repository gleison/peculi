# Modelo de dados, movimentações e CSV — proposta v1

Documento de planejamento, sem implementação. Complementa [plano](plano.md) e [validações](validacoes.md). As decisões de produto já aprovadas continuam válidas; escolhas técnicas e regras detalhadas abaixo são propostas para revisão, não apuração fiscal homologada. Para a versão mais detalhada dos contratos CSV, arquitetura, telas e testes, consulte [especificação das pendências](especificacao-v1.md), que prevalece sobre esboços técnicos deste documento.

## 1. Modelo de domínio proposto

### Cadastros e fatos

| Entidade | Dados principais e responsabilidade |
|---|---|
| Categoria | ID, nome livre, ativo/arquivado. Não determina classificação fiscal. |
| Objetivo | Categoria, valor positivo, moeda, data-alvo opcional. Inicialmente um objetivo vigente por categoria. |
| Ativo | ID, nome, tipo, país de domicílio/emissor quando conhecido, moeda, bolsa e símbolo quando aplicáveis; identificadores externos separados por provedor. |
| Investimento | ID, ativo, categoria, código estável definido no cadastro, método de avaliação, estado aberto/encerrado. Unidade que agrupa movimentações e possui posição. |
| Contrato de renda fixa | Investimento, emissor, data de contratação, vencimento, indexador, percentual/taxa e convenção contratual. Cada contrato com condições diferentes é investimento distinto. |
| Movimentação | ID, investimento, tipo, data efetiva, ordem no dia, quantidade quando aplicável, valor bruto, moeda, taxas, notas, origem, referência externa e revisão. Datas de negociação/liquidação podem ser registradas separadamente. |
| Imposto sobre movimentação | Movimentação, país, data de pagamento/retenção, moeda, valor, natureza e referência documental; informação de restituição/ajuste quando conhecida. Não presumir crédito fiscal. |
| Evento corporativo | Investimento, data/ordem, tipo, proporção ou valores, movimentações vinculadas e justificativa. |
| Posição inicial | Data-base, quantidade quando aplicável, custo remanescente apenas na moeda original, origem do custo e indicador de histórico incompleto. Para moeda estrangeira, câmbio médio informado pelo usuário, com origem manual, data de informação e revisões; sem campo de custo BRL informado. |
| Avaliação manual | Investimento, data-base, valor total, moeda, motivo, referência de conciliação e revisão. Não altera custo nem quantidade. |
| Cotação | Ativo, provedor, data/hora de referência, preço, moeda, tipo de preço, ajustado/não ajustado e obtenção. |
| Índice | Série/provedor, data, valor decimal, unidade, frequência e obtenção. |
| Câmbio | Par, data solicitada e efetiva, lado compra/venda, taxa, fonte e obtenção. Vínculo com cada fato para referência histórica; taxa efetiva separada. |
| Importação | Lote, versão do modelo, nome/hash do arquivo, linhas originais, validações, decisões de duplicidade e IDs criados. |
| Revisão | Entidade, valor anterior, valor novo, instante, origem e motivo de correção/cancelamento. Sem dados secretos. |

Categoria é associada ao investimento, não à cotação nem ao provedor. Proposta: o mesmo ativo negociável corresponde a uma posição consolidada por moeda/mercado, sem duplicá-lo apenas para dividir categorias. Isso respeita a regra de uma categoria por investimento. Contratos de renda fixa são separados, mesmo com o mesmo emissor ou nome comercial.

Para Tesouro, tipo e vencimento identificam o título; lotes de compra preservam datas e condições, mas formam uma posição consolidada do mesmo título. Títulos com cupons/amortizações exigem registro dos eventos; não confundir cupom recebido com redução automática do principal.

### Quantidades e investimentos sem cotas

- Ações, FIIs, ETFs, stocks, REITs e Tesouro: quantidade fracionária, preço unitário e custo total.
- CDB sem preço unitário: controlar principal/custo remanescente por contrato e eventos de aplicação/resgate; estimativa do saldo bruto é outra grandeza.
- Outros: controlar custo por aplicações/baixas e valor de mercado por avaliações manuais; não inventar cotas para um bem sem quantidade natural.
- Confirmado para CDB: resgate parcial registra separadamente valor bruto recebido, principal resgatado, impostos e taxas. Apenas o principal resgatado reduz o custo investido. Exemplo: bruto de R$ 1.100, composto por principal de R$ 1.000 e rendimento de R$ 100, reduz o custo em R$ 1.000. Não confundir bruto com líquido recebido após retenções. Principal baixado não pode exceder o principal remanescente; inconsistências devem ser sinalizadas, sem alterar dados silenciosamente.
- Confirmado para Outros: retirada parcial registra separadamente o valor recebido e o custo de aquisição da parcela retirada, informado pelo usuário. Apenas esse custo reduz o patrimônio investido; uma avaliação mensal não permite deduzi-lo automaticamente. Não aplicar automaticamente a regra dos CDBs nem reduzir custo pelo valor recebido. Custo baixado não pode exceder o remanescente. Regras específicas por contrato e casos de perda precisam de exemplos antes da implementação. O efeito da retirada no valor atualizado deve considerar a data-base da avaliação para não descontar duas vezes uma retirada já refletida no valor informado.

## 2. Precisão e invariantes

Confirmado: usar precisão decimal para quantidades, preços, câmbio e cálculos intermediários; preservar os centavos informados nos totais pagos/recebidos em BRL e USD e exibir valores monetários normalmente com duas casas. Não exigir casas adicionais do usuário para esses totais. Decimal finito não representa toda divisão exatamente: definir precisão intermediária e arredondamento explícitos, mantendo os totais de custo como referência para evitar resíduos no encerramento.

Proposta técnica de armazenamento: decimal em Go, persistido como texto decimal canônico no SQLite (sem separador de milhar nem expoente). Não usar `float32`, `float64` ou coluna `REAL` para fatos monetários. Biblioteca, escalas e limites foram definidos após provas isoladas no [relatório de prontidão](prontidao.md).

Valores importados não sofrem arredondamento silencioso. Exceder precisão suportada gera erro de validação. Cálculos intermediários usam precisão explícita, com arredondamento documentado apenas na operação necessária; exibir duas casas não significa reduzir a precisão armazenada. Total bruto informado deve ser preservado e comparado com quantidade × preço, admitindo apenas tolerância declarada de arredondamento.

Invariantes:

- Quantidades e valores respeitam o tipo de evento; compra/venda têm quantidade estritamente positiva e efeitos determinados pelo tipo, não por sinal digitado.
- Sem vendas a descoberto, alavancagem ou saldo negativo na v1. Venda maior que a posição é rejeitada.
- Proventos não alteram quantidade ou custo. Reinvestimento exige compra vinculável, não transformação implícita do provento.
- Valor ausente não é zero: custo/câmbio incompletos geram pendência e totais explicitamente parciais.
- Posição inicial substitui o histórico anterior à data-base; lançamentos anteriores ou na mesma data exigem revisão de corte para evitar dupla contagem.
- Lançamento retroativo e correção precisam revalidar todos os eventos subsequentes. Operação inválida não é gravada parcialmente.
- Mesma data não define sequência suficiente: preservar ordem explícita por investimento. Não depender da ordem aleatória das linhas retornadas pelo banco.

## 3. Custo e movimentações — regras propostas

### Ativos com quantidade: custo médio ponderado para acompanhamento

Confirmado pelo usuário: usar custo médio ponderado, com baixa proporcional na venda. Por esclarecimento posterior, o custo de entrada é informado **somente na moeda original**, sem cadastro ou importação de custo histórico BRL. Preservar referências cambiais (fonte, data, lado e finalidade) segundo a regra de IRPF aplicável; eventual equivalente em BRL é derivado, não um segundo custo fornecido pelo usuário. Não implementar cálculo tributário nesta fase.

Exemplo sem taxas: duas compras de 10 unidades, por USD 100 e USD 200, formam 20 unidades com custo USD 300. Venda de 5 baixa 25% do custo; restam 15 com custo USD 225. A conversão para BRL depende da regra aplicável e dos fatos/datas necessários, não de câmbio escolhido arbitrariamente.

Confirmado para posições iniciais consolidadas em moeda estrangeira: solicitar ao usuário o câmbio médio histórico, em BRL por unidade da moeda original. Enquanto não for informado, manter notificação persistente de atualização pendente, com acesso ao formulário, no mesmo padrão visual dos alertas de Outros. Preservar o custo original; conversões que dependam desse câmbio ficam pendentes, não viram zero. Ao informar taxa positiva e válida, remover a notificação. Diferentemente de Outros, essa pendência não se renova mensalmente: o câmbio médio é um dado histórico, não uma cotação atualizável a cada mês. Correções preservam revisões.

Uma posição inicial pode abranger aquisições em datas distintas: não preencher esse câmbio automaticamente pela data-base ou cotação atual. Registrar a taxa como média histórica informada, com origem manual, nunca como PTAX oficial ou valor fiscal homologado. Ajuda do formulário deve orientar média ponderada pelos custos originais, não média aritmética simples das cotações. Sua adequação fiscal depende da documentação/regra aplicável; o preenchimento resolve a pendência cadastral, não certifica conformidade tributária. A ausência de campo de custo BRL não é lacuna: foi removido por decisão do usuário. Conversão patrimonial para visualização/metas e conversão segundo IRPF continuam identificadas separadamente.

Taxas e tributos são fatos separados. Proposta para acompanhamento: taxas diretamente atribuíveis à compra podem compor o custo, mantendo seu valor original identificado. Imposto retido não é incluído automaticamente no custo. A regra final de taxas por produto precisa ser documentada antes da implementação; não misturar custo de acompanhamento e custo fiscal.

### Eventos

| Evento | Efeito proposto |
|---|---|
| Compra/aplicação | Aumenta posição ou principal e custo. |
| Venda/baixa/resgate | Reduz posição e custo atribuído à parcela baixada; preserva bruto, taxas e tributos separados. |
| Provento/juros/cupom | Registra rendimento bruto, impostos e taxas, sem saldo em dinheiro. Não altera custo salvo evento específico distinto. |
| Desdobramento/grupamento | Multiplica quantidade por razão exata, mantém custo total e recalcula custo unitário. Frações liquidadas em dinheiro são outro evento. |
| Amortização/devolução de capital | Preserva valor recebido e redução de custo informada/justificada separadamente; não presumir que todo pagamento reduz custo pelo mesmo valor. |
| Avaliação manual | Atualiza exclusivamente referência de valor, não cria rendimento recebido ou movimentação. |
| Correção/cancelamento | Preserva revisão original, recalcula posição e mantém vínculo com importação. Sem exclusão destrutiva do histórico. |

Operações vendendo toda a posição encerram quantidade e custo remanescente sem resíduos numéricos artificiais. Uma posição pode ser reaberta por compra posterior. Categoria arquivada não apaga seus investimentos/histórico.

## 4. Valor atualizado, conciliação e metas

- Com cotação: quantidade × preço não ajustado apropriado, com origem e data visíveis.
- CDB: estimativa bruta por contrato e série histórica completa. Índice ausente interrompe estimativa confiável; não interpolar silenciosamente.
- Outros: última avaliação até a data de referência. Falta de avaliação no mês atual mantém alerta; avaliação futura não o remove. Confirmado: uma aplicação ou retirada posterior à avaliação exige nova avaliação, mesmo no mesmo mês. Manter o último valor com aviso persistente de revisão pendente, sem somar aplicações ou subtrair retiradas automaticamente do valor de mercado. A nova avaliação deve refletir as movimentações até sua data-base; para eventos no mesmo dia, identificar explicitamente quais já estão refletidos, sem inferir apenas pela ordem de cadastro. Avaliação retroativa que não abranja o evento pendente não remove esse aviso.
- Valor informado para conciliação não altera fatos, não substitui silenciosamente a série de mercado e não vira nova base para capitalização sem regra explícita. Proposta: servir como avaliação pontual com procedência própria; política de prioridade/validade ainda deve ser detalhada para cada tipo.
- Totais e objetivos usam câmbio da data de avaliação disponível, não o câmbio histórico das compras. Mostrar datas e pendências; não incluir ativos sem preço como zero.
- Progresso pode ultrapassar 100%; valor sem conversão disponível deixa total identificado como parcial. Meta não deve orientar cálculo tributário.
- Alteração de categoria move a posição atual para a nova categoria. Histórico de metas/categorias ao longo do tempo não foi solicitado: não prometer gráficos retroativos por categoria na v1.

## 5. Contrato CSV proposto

### Formato

Modelo versionado, UTF-8 (aceitar BOM), delimitador `;`, cabeçalho obrigatório, campos entre aspas conforme CSV quando contiverem delimitador/quebra de linha. Datas ISO `AAAA-MM-DD`; decimais com ponto, sem milhar, moeda em código ISO como `BRL` e `USD`. Fornecer modelo para download e instruções de exportação da planilha. Não interpretar datas ou números pelo locale do computador.

Cada arquivo contém uma única família de dados, com versão selecionada na tela e registrada no lote. Famílias v1: **categorias**, **investimentos**, **movimentacoes**, **posicoes_iniciais**, **avaliacoes** e **eventos**. Categorias e investimentos devem existir antes dos movimentos; cadastro não é inferido silenciosamente.

Os cabeçalhos e exemplos preliminares foram substituídos por uma única fonte: [contrato CSV v1 na especificação](especificacao-v1.md#3-csv-v1--especificação-candidata) e [fixtures executáveis](validacao/fixtures/). Usar esses arquivos, não os esboços anteriores. Há códigos estáveis de categoria, data de contratação CDB e fronteira por data/ordem nas avaliações.

Posições iniciais continuam sem custo BRL de entrada: custo somente na moeda original e notificação persistente para informar posteriormente o câmbio médio histórico, sem preenchimento por cotação atual. Proventos importados sem natureza específica geram classificação pendente; avaliações CSV não se tornam base contratual CDB automaticamente. Formato estrutural validado não equivale à validação funcional do importador, ainda a implementar.

### Fluxo e idempotência

1. Upload com limite de tamanho/linhas e parse seguro; não executar conteúdo da planilha nem expressões.
2. Resolver códigos de investimentos previamente cadastrados; não adivinhar ticker, moeda ou contrato. Apontar cadastros ausentes.
3. Validar cada linha e o conjunto, simulando sequência sobre a posição existente. Identificar campos faltantes e inconsistências com linha/campo/motivo.
4. Prévia com totais, alertas e candidatos a duplicidade. Identificadores externos têm escopo explícito (origem e investimento); coincidência não autoriza sobrescrita silenciosa. Hash idêntico de arquivo gera aviso, não prova absoluta de duplicidade de negócio.
5. Antes de confirmar, o usuário resolve/rejeita candidatos; registros numericamente idênticos podem ser legítimos. Conflito com mesmo ID e conteúdo diferente exige revisão explícita, nunca novo lançamento automático.
6. Confirmar somente lote sem erros, inteiro em transação. Revalidar se o banco mudou após a prévia. Falha desfaz o lote; linhas não são importadas parcialmente de forma implícita.
7. Guardar resumo e vínculos para auditoria. Cancelar lote precisa validar efeitos posteriores e preservar histórico.

## 6. Telas e contratos HTTP — proposta

Go com `net/http`, `html/template` e HTMX; driver SQLite e biblioteca decimal definidos no [relatório de prontidão](prontidao.md). `GET` não grava movimentações; mutações por `POST`, com validação de origem/CSRF mesmo em loopback. Segredos ficam somente no processo servidor.

### Fluxo de navegação proposto

1. **Painel**: cartões de custo remanescente e valor atualizado, seleção de moeda de consolidação, totais por categoria, progresso de objetivos, data/defasagem das cotações e pendências (câmbio ausente, fonte indisponível, Outros desatualizado/inconsistente). Total parcial nunca é apresentado como completo.
2. **Categorias e objetivos**: criar/renomear/arquivar categorias, valor-alvo, moeda e data. Ao mover investimento, refletir mudança nos totais atuais; não alegar histórico retroativo de alocação.
3. **Investimentos**: lista filtrável por categoria, moeda, classe, ativo/pendência; criar investimento negociável, contrato CDB, Tesouro ou Outro. Sem contas/corretoras/saldos em dinheiro.
4. **Detalhe do investimento**: quantidade/principal e custo remanescente; custo na moeda original e conversão BRL quando disponível, identificando regra e referência cambial; último valor, fonte e data; timeline de movimentações/eventos/avaliações com filtros; lacunas e alertas. Mostrar claramente estimativa versus preço/avaliação manual.
5. **Nova movimentação**: formulário muda campos conforme tipo; prévia de impacto na posição; valida antes de gravar. Venda/resgate/retirada exige posição e baixa de custo/principal válida. Para Outros, aplicação/retirada cria pendência de avaliação.
6. **Importar CSV**: selecionar família/versão, mapear apenas se permitido pelo modelo, validar, revisar duplicidades, confirmar lote e ver recibo com linhas criadas/ignoradas/rejeitadas. Importar não cria investimentos implicitamente na primeira versão.
7. **Dados e preferências**: estado das integrações e cota diária sem revelar token; atualizar preços manualmente, datas da última referência e limites. Preferência de tema dark/light; fuso local para mês de avaliação.

### Comportamento HTTP/HTMX

HTML completo para navegação direta e recarga; HTMX atualiza fragmentos (tabela, painel, prévia, alertas) devolvidos pelo servidor. Os mesmos endpoints devem oferecer resposta HTML apropriada conforme solicitação HTMX ou navegação normal. Erros de validação retornam formulário/fragmento com mensagem acessível e valores digitados preservados. Após mutação bem-sucedida, redirecionar ou atualizar o fragmento de forma explícita; evitar submissão duplicada por clique/retry usando token/idempotência da operação quando aplicável.

Rotas candidatas: `GET /`, `GET/POST /investimentos`, `GET /investimentos/{id}`, `GET/POST /investimentos/{id}/movimentacoes`, `GET/POST /categorias`, `GET/POST /importacoes`, `POST /importacoes/{id}/confirmar`, `POST /atualizacoes/cotacoes`, `POST /preferencias/tema`. Não tratar essa lista como API pública estável.

Telas: painel, categorias/objetivos, investimentos, detalhe, lançamento/correção, importação/prévia/resultado e atualização/diagnósticos sem segredos. HTMX retorna fragmentos HTML para as mesmas operações de domínio, sem duplicar regras no navegador. Assets locais; tema dark padrão, escolha light persistida localmente.

Persistência: migrações versionadas, chaves estrangeiras habilitadas, transações, consultas parametrizadas. Não fazer somas monetárias com coerção numérica de texto pelo SQLite: agregação decimal na aplicação ou estratégia exata explicitamente validada. Integridade de tipos/escala é responsabilidade dos validadores e restrições aplicáveis.

## 7. Cenários mínimos de aceitação

- Compra fracionária, segunda compra, venda parcial e encerramento total sem resíduos.
- Custo original preservado após venda; conversão BRL derivada segundo regra identificada, sem exigir custo BRL no cadastro/CSV. Ausência de dados necessários à conversão produz pendência.
- Split mantém custo total; grupamento com fração não descarta patrimônio.
- Provento líquido confere com bruto menos retenção/taxas, sem criar saldo em conta.
- Dois CDBs do mesmo emissor com percentuais distintos mantêm contratos independentes.
- Outros sem avaliação do mês exibe alerta até atualização; avaliação não muda custo.
- Posição inicial não duplica compras anteriores à data-base.
- Posição inicial estrangeira sem câmbio médio gera notificação persistente; informar taxa válida remove a pendência cadastral e libera a conversão correspondente, identificada como baseada em dado manual. Não gerar cobrança mensal dessa taxa histórica. Posição em BRL não exige câmbio.
- Correção retroativa que tornaria uma venda inválida é rejeitada com explicação.
- Reimportar CSV alerta duplicidades; lançamento legitimamente idêntico pode ser confirmado.
- Erro em uma linha não grava parte do lote; alteração entre prévia/confirmação exige revalidação.
- Falha de API mantém último preço datado; limite gratuito respeitado em atualização manual.
- Meta USD pode agregar ativos BRL com conversão explícita; total incompleto não vira total zero.

## 8. Pontos prioritários para revisão

1. Confirmados custo médio ponderado, baixa proporcional e precisão decimal. Custo informado somente na moeda original; conversão segundo IRPF a partir de referência cambial aplicável. Detalhar escalas, arredondamento e dados necessários à conversão de posições iniciais.
2. Confirmadas a separação entre bruto, principal resgatado, impostos e taxas para CDB, a baixa de custo explicitamente informada nas retiradas parciais de Outros e a necessidade de reavaliar Outros após aplicações/retiradas não refletidas no último valor. Validar casos de perda e condições específicas de contratos.
3. Fechar cabeçalhos CSV após esses exemplos e validar ergonomia de exportação da planilha.
4. Bibliotecas escolhidas e provas isoladas concluídas. Testes das fontes com chave permanecem como condição de ativação, conforme [relatório de prontidão](prontidao.md).
