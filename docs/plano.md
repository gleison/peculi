# Peculi — plano inicial

Status: **pronto para iniciar implementação local**, sem homologação fiscal. A implementação funcional ainda não foi iniciada. Consulte o [relatório de prontidão](prontidao.md) para resultados, decisões e condições de ativação das integrações; [especificação](especificacao-v1.md) para CSV/telas/arquitetura; [modelo de domínio](modelo-e-csv.md) e [registro histórico da rodada 1](validacoes.md).

## Objetivo e escopo

Aplicação web local, de uso pessoal, destinada inicialmente a pessoa física residente fiscal no Brasil, para acompanhar investimentos em diferentes moedas. Exibir, por investimento e categoria, o custo de aquisição dos ativos ainda em carteira (patrimônio investido) e o valor atualizado, sem misturar os dois. Manter uma base rastreável para uma futura funcionalidade de IRPF, **sem calcular imposto ou gerar declaração nesta versão**.

Não controlar saldos em dinheiro, contas, corretoras nem transferências entre elas. Sem autenticação, acesso público ou sistema de backup na primeira versão. Acesso HTTP restrito ao próprio computador (loopback), sem exposição à rede. APIs gratuitas podem exigir cadastro e chave própria, fornecida por variáveis de ambiente; não persistir chaves no SQLite nem expô-las em logs ou páginas. O banco local contém o histórico; sua perda implica perda dos dados. Uso pela rede e segurança para exposição pública estão fora do escopo.

## Funcionalidades acordadas

- Investimentos brasileiros e estrangeiros, com moeda original; visão consolidada em BRL por padrão. Inicialmente, stocks, REITs e ETFs listados nos EUA em USD; demais ativos podem ter atualização manual sem necessariamente serem classificados como Outros.
- Movimentações individuais de compra e venda; proventos com data, moeda, valor bruto, imposto retido e taxas. Reinvestimento é uma nova compra. Suporte manual a desdobramentos, grupamentos e amortizações.
- Posição inicial consolidada quando não houver histórico, identificada como tal, com custo informado na moeda original. Para moeda estrangeira, solicitar câmbio médio histórico ao usuário por notificação persistente, no padrão dos alertas de Outros, até o preenchimento. Taxa em BRL por unidade da moeda original, identificada como manual; não é atualização mensal nem homologação fiscal. Não inventar movimentações anteriores; sinalizar lacunas que possam afetar a confiabilidade fiscal.
- Patrimônio investido é o custo remanescente das posições, não o total histórico comprado nem aportes líquidos. Preservar custos históricos e dados originais; a forma de apuração fiscal depende do ativo e das regras aplicáveis. Custos e quantidades precisam suportar frações e precisão decimal, sem `float32`.
- Cada investimento pertence a uma categoria livre. Mostrar custo e valor atualizado por categoria. Cada categoria pode ter objetivo em valor, moeda própria e data-alvo opcional; progresso = valor atualizado convertido para a moeda da meta / objetivo.
- Custo informado apenas na moeda original, sem campo manual ou CSV de custo histórico BRL. Conversão para fins de IRPF usa câmbio conforme a regra aplicável verificada, com fonte, data e lado preservados. Câmbio histórico de referência e taxa efetiva informada pelo usuário, quando houver, armazenados separadamente. Não presumir que taxa efetiva, data-base de posição inicial ou taxa de visualização atendam automaticamente à conversão fiscal; falta de dados necessários gera pendência, sem inventar valores.
- Renda fixa: taxa e condições da aplicação, incluindo CDB percentual do CDI; estimativa bruta baseada no histórico do índice. Tesouro Direto com preço indicativo de mercado e vencimento. Taxa contratada e preço de mercado são dados distintos. Marcar estimativas como tais e permitir conciliação com valor informado.
- Tipo Outros: avaliação manual com valor total e data, mantendo histórico. Se não houver avaliação no mês calendário atual, usar o último valor com alerta persistente até nova avaliação. Aplicações ou retiradas não refletidas na última avaliação também exigem revisão, mesmo no mesmo mês; manter o último valor sinalizado sem ajustá-lo automaticamente. Retirada parcial registra separadamente valor recebido e custo da parcela retirada, informado pelo usuário.
- Importação por CSV em modelo próprio, incluindo movimentações e posições iniciais, com prévia, validação por linha e indicação de possíveis duplicidades antes da confirmação. Não importar silenciosamente registros problemáticos.
- Cotações e índices em SQLite: guardar observações com data de referência, fonte e data de obtenção. Atualização automática sob demanda no máximo uma vez por dia, mais atualização manual. Consultar períodos faltantes e dados novos; não congelar para sempre a observação mais recente. Exibir defasagem e falhas, usando último valor conhecido quando apropriado.
- Interface conforme [gleison/identidade-visual](https://github.com/gleison/identidade-visual): dark padrão e light selecionável. Paleta: grafite `#35332F`, carvão `#4A473F`, creme `#F6F0E5`, cinza `#D6D0C4`, amarelo `#E6C95F`, argila `#D7A186`, sálvia `#AAB49B`; tipografia Nunito. Validar contraste e legibilidade em ambos os temas.

## Arquitetura proposta

Monólito em **Go**, com HTML renderizado no servidor usando `html/template` e **HTMX** para interações parciais; SQLite como armazenamento local. Formulários e validações no servidor; usar JavaScript adicional apenas onde necessário. As provas isoladas validaram Go mínimo 1.26.0, SQLite `modernc.org/sqlite v1.64.0` e decimal APD v3.2.3 para início local. HTMX 2.0.11 e assets locais; detalhes e gates de distribuição em [prontidão](prontidao.md).

Separar domínio, casos de uso, persistência, provedores externos e HTTP/templates. Usar migrações versionadas do SQLite, transações para importação e alterações relacionadas, parâmetros SQL e `html/template` para evitar injeção. Datas de operação, liquidação e competência devem ser campos distintos quando aplicáveis, sem inventar datas ausentes. Registrar origem, momento e histórico de alterações relevantes para rastreabilidade; definir política de correção/cancelamento antes de implementar.

Modelos candidatos: investimento, categoria e objetivo; movimentação e evento corporativo; posição inicial; avaliação manual; observação de mercado, índice e câmbio; lote e linhas de importação. Identificadores de mercado devem distinguir bolsa, símbolo e moeda. Quantidades, preços, custos e câmbio devem usar representação decimal exata, com regras explícitas de escala e arredondamento.

### Estado do projeto

O repositório já usa Go, serve HTML estático e possui uma função básica de preço médio com testes. Não há persistência implementada. O modelo atual usa `float32` e quantidade inteira, inadequados para os requisitos novos; a função existente não deve ser considerada motor fiscal. Reavaliar seus testes e comportamento ao migrar, preservando o que continuar válido.

## Próxima etapa: validações técnicas e fiscais

### Fontes de dados

| Necessidade | Candidato e evidência inicial | Pendente |
|---|---|---|
| Ativos brasileiros | [brapi](https://brapi.dev/docs), preferencialmente cobertura gratuita | Confirmar símbolos, limites, chave, defasagem, condições e preços disponíveis no plano gratuito. |
| CDI | [BCB SGS série 12](https://api.bcb.gov.br/dados/serie/bcdata.sgs.12/dados/ultimos/2?formato=json): acesso público e metadados conferidos, percentual diário com seis casas | Conciliar estimativa com condições/extrato de contrato; abrir CDB legado com saldo bruto conhecido ou avaliação manual. |
| Tesouro | [Tesouro Transparente](https://www.tesourotransparente.gov.br/ckan/dataset/taxas-dos-titulos-ofertados-pelo-tesouro-direto): CSV e metadados analisados; **PU Base Manhã (D0)** para marcação a mercado | Testar adaptador/revisões e eventos na implementação; preço é referência bruta, não garantia de resgate. |
| Stocks, REITs e ETFs dos EUA | [Alpha Vantage](https://www.alphavantage.co/documentation/) é candidato, não escolhido | Validar plano gratuito vigente, chave, limites, licença para uso, cobertura real dos três tipos, defasagem e preços não ajustados. Se não atender, pesquisar alternativa gratuita. |
| Câmbio histórico | Fonte oficial do Banco Central, candidata | Identificar série/API, taxa e data adequadas a cada finalidade, inclusive dias sem cotação. Taxa de exibição e referência fiscal podem diferir. |

As consultas acima são investigação inicial, não garantia de acesso ou cobertura futura. Permitir atualização manual e mostrar a origem e data dos valores. Não assumir que o preço indicativo seja o valor exato de resgate.

### Requisitos fiscais — evidências e limites

Consultados Lei nº 14.754/2023 pela Câmara, IN RFB nº 2.180/2024 no sistema oficial e P&R IRPF 2026 da Receita. A matriz em [prontidão](prontidao.md) identifica regras, vigência e dados a preservar, incluindo fechamento venda na aquisição para custo de aplicações estrangeiras e compra no pagamento de imposto estrangeiro. **Não há homologação fiscal nem motor de IRPF.** Origem dos recursos não será obrigatória no fluxo atual; dados legados, escolhas históricas e eventos especiais exigem contextualização. Não aplicar manual de um exercício indiscriminadamente a anos posteriores.

Mapear por tipo de ativo e período quais datas, quantidades, custos, câmbios, impostos retidos, taxas, eventos e documentos comprovantes devem ser preservados. Diferenciar regra de declaração, conversão cambial e cálculo tributário; incluir casos anteriores à mudança de legislação e posições iniciais incompletas. O público-alvo fiscal inicial foi confirmado: pessoa física residente no Brasil. Registrar fontes oficiais, data da consulta, hipóteses e dúvidas; quando necessário, recomendar revisão contábil especializada.

## Etapas propostas

1. Validar fontes gratuitas e regras fiscais necessárias à modelagem; registrar lacunas e decisões, sem implementar cálculo fiscal.
2. Detalhar modelo de dados, precisão numérica, custo remanescente por tipo de evento, contratos de provedores, importação CSV e protótipos das telas.
3. Criar base Go/HTMX/SQLite, migrações, temas e cadastros; testes de domínio e persistência.
4. Implementar movimentações, posições iniciais, eventos, categorias e objetivos; demonstrar custo versus valor atualizado.
5. Implementar integrações validadas, cache, câmbio, estimativas de renda fixa, avaliações manuais e alertas.
6. Implementar importação CSV e testes de ponta a ponta, incluindo duplicidades, falhas de rede, valores desatualizados e cenários multimoeda.

A ordem poderá ser ajustada após a validação. Cada etapa deve funcionar localmente e incluir testes apropriados. Sem prazo ou compromisso de cobertura fiscal completa nesta versão.
