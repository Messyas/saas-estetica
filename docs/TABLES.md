# Tabelas e listas de dados — TABLE-01, PAGE-01, LAZY-01

Contrato de implementação para todas as listagens do MVP, inclusive áreas de clínica e administração da plataforma. Complementa [DASHBOARDS.md](DASHBOARDS.md), [DESIGN_SYSTEM.md](DESIGN_SYSTEM.md), [COMPONENTES.md](COMPONENTES.md) e [TESTING.md](TESTING.md). Trata-se de especificação futura; não indica que os componentes ou benchmarks já existam.

## 1. Decisões de interface

Uma tabela moderna não é uma tabela que recebe milhares de linhas e as esconde com CSS/JavaScript. É uma lista semântica, responsiva, que solicita ao servidor somente o recorte necessário. Usar o mesmo componente base para todas as telas, com colunas declaradas no view model do respectivo módulo.

| Elemento | Contrato |
|---|---|
| Toolbar | Título, busca com label, filtros úteis, ação principal e opcional seletor de quantidade. Filtros ativos visíveis e removíveis; Limpar filtros sem apagar dados. |
| Conteúdo | HTML table, caption (pode ser visualmente oculto), thead/tbody, th scope=col, link para detalhe, ações por linha. Semântico antes de ARIA; não usar role=grid sem implementar o teclado completo. |
| Ordenação | Botão nas colunas ordenáveis, seta + estado acessível (aria-sort no cabeçalho ativo). Enviar ordenação ao servidor; ordem estável e desempate por ID. |
| Rodapé | Anterior / Próximo com estados indisponíveis, quantidade carregada e opções 25/50/100. Não inventar total de páginas. 25 linhas padrão; máximo 100 por resposta. |
| Desktop | Densidade confortável, cabeçalho sticky apenas quando útil, estados textuais em badges, números monetários alinhados ao fim. Evitar coluna de ação fixa se encobrir foco. |
| Mobile | Mesmos dados paginados em cards semânticos label/valor ou rolagem local da tabela quando comparação exigir colunas. Nunca renderizar duas cópias interativas dos mesmos IDs. |
| Feedback | Loading somente na região afetada, preservar busca e controles, anúncio discreto de resultados via role=status; distinguir vazio inicial, filtro sem resultado, falha e lista indisponível. |
| Acessibilidade | Tab, Shift+Tab, Enter, foco após troca, contraste light/dark, alvos de toque confortáveis, nomes longos, zoom a 200%, 320–1440 px. Não tornar toda linha uma área clicável sem link/botão acessível. |

Reutilizar primitivas HTML/SCSS e variantes de [Table](COMPONENTES.md), Badge, Button, Field, Pagination, Skeleton. O catálogo já contém links fixados por commit para referências externas. Implementar em html/template, com SCSS separado por componente, sem DataTables, React ou nova biblioteca JS por padrão. Não permitir que HTML bruto do usuário defina coluna, ação ou badge.

## 2. Quando usar cada estratégia

| Tela / volume | Estratégia inicial | O que carregar depois |
|---|---|---|
| Clientes e lista mensal | Cursor, 25 por página; filtro presença/compra e busca server-side | Ficha, histórico e detalhes ao abrir |
| Agenda diária/semanal | Buscar intervalo escolhido, limite explícito; paginação por cursor se grande | Próximo dia/semana por ação; detalhe da reserva sob demanda |
| Vendas, pagamentos e recebíveis | Cursor, 25/50, filtros de período e situação | Itens/parcelas/ajustes ao abrir venda; não prefetch de todas as linhas |
| Campanhas e tarefas | Cursor na fila de clientes e contatos; configurações pequenas podem usar OFFSET limitado | Mensagens e resultados detalhados sob demanda |
| Alertas | Cursor por prioridade/data/id, ou Carregar mais quando lista cronológica | Detalhes e histórico da condição |
| Admin: clínicas, membros, auditoria | Cursor e campos permitidos pelo papel; histórico cronológico pode usar Carregar mais | Detalhes operacionais autorizados, jamais lista nominal de clientes de outra clínica |
| Catálogo pequeno e opções de formulário | SELECT limitado, paginação simples se necessário | Busca assíncrona de opções somente quando catálogo crescer |
| Dashboard de clínica e global | Resumos pré-calculados e lista curta (ex. 10) | Link Ver todos para rota paginada; lazy de seção secundária quando mensurado útil |

Para pickers de cliente/profissional, não preencher select com milhares de opções. Usar busca paginada/com limite explícito, fallback de formulário e teclado, com IDs selecionados validados pelo servidor. Exportação completa de dados não é parte automática da paginação: se vier a ser solicitada, usar fluxo separado, autorizado e limitado, sem bloquear carregamento de tabela.

## 3. Paginação moderna — PAGE-01

**Keyset/cursor pagination é o padrão para listas que crescem**. Não usar OFFSET crescente como default: o PostgreSQL ainda precisa processar as linhas descartadas por OFFSET. ORDER BY único é obrigatório para ambos. [Documentação LIMIT/OFFSET](https://www.postgresql.org/docs/17/queries-limit.html).

- Contrato GET para filtros públicos/não sensíveis: limit=25, sort=recent, after=cursor ou before=cursor. Não aceitar os dois cursores simultaneamente. Limite em allowlist (25, 50, 100) e teto absoluto; rejeitar inválidos com código tipado. Pesquisa por nome, telefone, e-mail ou outro dado pessoal usa POST com CSRF e formulário/fragmento, sem termo pessoal na query string, histórico ou logs; botões próximo/anterior submetem o contexto de pesquisa, não mostram dados pessoais na URL.
- SQL busca limit+1 registros, devolve somente limit, usa o extra para has_more; next_cursor vem do último item devolvido, nunca do extra. Anterior usa predicado invertido e ordenação invertida, reordenando página limitada antes de retornar. Se before/after estiver sem itens por mudanças concorrentes, oferecer voltar/atualizar/reset sem laço.
- Cursor opaco e versionado, autenticado (ex. HMAC com chave dedicada), tamanho limitado, expiração proposta de 30 min, com identificador de lista, escopo/role efetiva, hash autenticado de filtros normalizados, sort/direção, valor de ordenação e desempate. Validação ocorre antes da consulta; invalidar em troca de clínica, papel, filtro, ordenação, tamanho ou sessão quando aplicável. Assinatura não cifra: base64/HMAC não ocultam payload. Se cursor contiver nome/dado sensível, manter em corpo POST protegido ou usar identificador aleatório referenciando estado server-side expirável; nunca incluir PII na URL/cursor público. Não logar tokens ou corpo de busca. Cursor nunca concede autorização; usar membership/role atual em cada query. Erros propostos: INVALID_CURSOR, CURSOR_EXPIRED, INVALID_PAGE_SIZE, INVALID_SORT.
- Navegação primeiro/anterior/próximo, sem exigir número de página para cursor. Mostrar “25 registros nesta página” e “Mais resultados disponíveis” quando aplicável. Contagem exata apenas quando requisito exigir (consulta separada medida, projeção pré-calculada quando filtro permitir ou sob demanda); jamais COUNT(*)/COUNT DISTINCT de toda a base por clique. Indicadores do dashboard não podem ser confundidos com total filtrado da lista. Sem “página 1 de 99” inventado.
- OFFSET é permitido em tabela pequena com volume e profundidade máximos conhecidos e caso de uso real de salto numérico; impor teto documentado, order estável, teste/benchmark e registrar por que cursor não é melhor. Não migrar tudo para cursor se a lista tem 8 itens estáveis.
- Lista é viva: inserções no início, remoções e alterações de ordenação podem mudar o conjunto entre requisições. Garantir ausência de duplicação/lacunas em dataset estático; em live list, não prometer snapshot perfeito com sort mutável. Preferir chave de ordenação imutável (created_at,id) em históricos, sinalizar atualização e deixar reiniciar. Se consistência as-of estrita for requisito, projetar snapshot/versionamento específico, sem transação aberta entre páginas. Carregar mais deduplica por ID como defesa de UI, não como substituto da consulta correta.

### Exemplo SQL ilustrativo (vendas recentes)

A autorização e filtros são parâmetros do handler, não dados confiados do cursor. Assumir confirmed_at NOT NULL nas linhas consideradas, ID único consistente, mesma direção de ordenação. Primeira página omite o predicado de cursor, sem OR global que comprometa o plano.

```sql
SELECT id, confirmed_at, client_id, net_cents, status
FROM sales
WHERE clinic_id = $1
  AND confirmed_at >= $2
  AND confirmed_at < $3
  AND (confirmed_at, id) < ($4, $5)
ORDER BY confirmed_at DESC, id DESC
LIMIT $6; -- validated page size + 1
```

Índice candidato `sales (clinic_id, confirmed_at DESC, id DESC)`; o plano real decide se índice adicional por status/profissional é útil. Para anterior: comparação > e ordem ASC/ASC antes de inverter o conjunto de página devolvido. Colunas nullable exigem regra explícita de ordenação NULL e cursor compatível (ou sort sobre chave não nula); ordenação mista ASC/DESC exige predicado lexicográfico correspondente, não copiar tuple de DESC/DESC. Testar empates. Apenas ORDER BYs allowlisted no código; todos os valores SQL parametrizados. Evitar SELECT *, join multiplicador de linhas, N+1, funções desnecessárias na coluna indexada, filtro em Go após buscar base. Paginar entidade raiz antes de obter detalhes 1:N; usar consulta em lote ou join compatível, preservando clínica/role em todos os joins. Não fazer SQL em loop de linhas.

## 4. Lazy loading e HTMX — LAZY-01

Lazy loading significa adiar custo de uma operação que não é necessária para a tarefa inicial, não esconder conteúdo já carregado. **Carregar a primeira página e ações essenciais no HTML inicial**. Evitar skeleton artificial, requests por célula, dividir uma tabela simples em uma dezena de fragments ou usar lazy como regra universal.

| Usar sob demanda | Evitar |
|---|---|
| Ficha lateral, abas de histórico, parcelas, itens de venda, detalhe de campanha | Buscar ficha completa de cada linha antecipadamente |
| Seção abaixo da dobra com custo significativo e pouca frequência de uso | Adiar KPIs principais ou primeiro lote de dados do dashboard |
| Carregar mais em histórico/alertas não críticos, com limite | Scroll infinito em cobrança, vendas, listas administrativas ou formulários que precisam de posição e foco estáveis |
| Imagens opcionais fora da dobra (se forem introduzidas, loading=lazy, dimensões explícitas) | Adiar visual essencial; carregar imagens de clientes sem requisito/privacidade |

HTMX 2.x já vendorizado. Priorizar links/formulários normais, com hx-get/hx-post, hx-target para região estável e hx-swap para substituir a lista/rodapé; enviar página completa em navegação/F5/history restore e fragmento somente no contexto esperado. Usar debounce de ~300 ms na busca textual, mesma região estável como alvo de hx-sync (replace em busca/filtros, drop/disabled para repetição de paginação enquanto em voo); testar concorrência entre filtro e paginação. Se necessário, token de revisão do pedido para descartar resposta obsoleta. Preservar inputs e foco. Cancelamento do cliente não basta: propagar contexto/timeout para SQL, e limitar carga/abuso.

Carregar mais por botão/link explícito é a primeira opção. Acrescentar só próximo lote, atualizar cursor e remover/desabilitar trigger antigo; prevenir duplo clique, duplicação e requests simultâneos. Se houver benefício medido de auto-load, usar sentinela HTMX revealed para viewport ou intersect once em contêiner de rolagem, testar fallback Carregar mais/Próximo, acessibilidade e final de lista. Nunca tornar scroll obrigatório. Limite DOM sugerido de 200 linhas em modo append, então oferecer próxima página/limpar lotes; não manter milhares de elementos. Não carregar páginas automaticamente em cascata sem interação. Em rota tradicional sem JS, mesma URL/formulário acessa a próxima página.

Filtros seguros podem ir a URL (histórico navegável); busca sensível POST mantém estado no formulário/contexto efêmero sem URL com PII. Para Voltar/F5 em busca sensível, retornar ao filtro seguro e deixar explícito se a busca precisa ser repetida. Preservar hx-history=false, historyCacheSize=0 e Cache-Control private,no-store; nenhuma PII em cache histórico, query strings ou logs. Toda requisição de lista/detalhe/fragmento revalida autorização; sem prefetch de dados privados. [HTMX sync](https://htmx.org/attributes/hx-sync/) · [HTMX trigger](https://htmx.org/attributes/hx-trigger/) · [Infinite scroll como referência, não default](https://htmx.org/examples/infinite-scroll/) · [HX History](https://htmx.org/attributes/hx-history/).

## 5. Estrutura e desempenho — TABLE-01

Separar componente de apresentação do query object específico do domínio. Opcional módulo interno pagination com PageRequest/PageResult e codec de cursor quando o primeiro caso real justificar reuso; não criar repositório genérico que esconda SQL, autorização ou constraints. Templates/components (table, pagination, filters) e SCSS por componente, integrados a ui.scss; view models tipados, definição de colunas explícita por tela e role. Atualizar [ESTRUTURA.md](ESTRUTURA.md), catálogo e exemplos ao implementar.

| Meta proposta | Critério |
|---|---|
| Registros por resposta | 25 padrão; 50/100 opcionais, máximo 100 expostos, SQL limit+1 |
| Query count da lista | <= 5 SELECTs incluindo autenticação/autorização e queries da lista; nenhum SELECT por linha, contagem separada se justificada dentro do orçamento |
| Resultado inicial e próxima página | HTTP p95 local <= 200 ms em fixture de DASHBOARDS.md, 10 acessos simultâneos; medir SQL e bytes transferidos |
| Profundidade | Comparar página inicial e cursor em posição profunda (ex. após 90% dos dados); plano e I/O não crescem por descarte linear de OFFSET. Não exigir p95 idêntico se seletividade muda. |
| Lazy | Nenhum request/consulta de detalhes adiados antes de ativação/visibilidade autorizada; medir resultado com e sem lazy, não adotar se custo/latência piorarem |
| Payload/DOM | Resposta limitada a colunas relevantes e quantidade de linhas; no modo append preservar limite sugerido. Assets e UI dentro dos orçamentos do GUIA. |

Usar dados sintéticos grandes e duas clínicas, tabela com distribuição desigual, nomes/datas repetidos, registros arquivados; medir first/next/prev, filtros e busca, planos EXPLAIN (ANALYZE, BUFFERS) em banco de teste, pool/locks e número de queries. Não adicionar índice por coluna sem plano e análise de custo de escrita. Busca por prefixo versus substring exige estratégia apropriada ao padrão e locale; índice trigram só se benchmark justificar, não carregar toda a base para filtrar no navegador.

## 6. TDD e critérios de aceite

Suplemento obrigatório da matriz [TESTING.md](TESTING.md). Escrever RED/GREEN/REFACTOR por caso, com PostgreSQL real para SQL/cursores e browser para comportamento HTMX/no JS. Os nomes/limites são propostas de contrato, não testes já aprovados.

| ID | Cenário | Esperado |
|---|---|---|
| TABLE-01 | 0, 1, 25, 26, 100 e milhares de linhas | Exibir 25 padrão, vazio correto, has_more correto, nenhum excesso de registros no HTML |
| PAGE-01 | Percorrer todas páginas em conjunto estático com timestamp igual e IDs diferentes, depois voltar | Ordem única previsível, nenhum ID omitido/repetido, página anterior reproduzida, último cursor correto |
| PAGE-01 | before/after simultâneos, cursor alterado/expirado, tamanho 0/negativo/100000, sort Injection | Rejeição tipada, sem SQL arbitrário ou leitura ilimitada; erro seguro |
| PAGE-01 | Cursor de clínica A em B, papel revogado, admin não autorizado, filtros diferentes | Rejeição, sem vazamento de registros/cursor/contagem; todos os joins escopados |
| PAGE-01 | Busca de nome/e-mail/telefone, acentos e caracteres especiais; back/F5 | Filtra no servidor, mantém cursor consistente via POST, PII não aparece em URL/log/cache, fallback claro |
| PAGE-01 | Alterar filtro/tamanho/sort com resposta anterior atrasada; dados atualizados entre páginas | Cursor reinicia, resposta velha não sobrescreve lista nova; live list oferece atualizar sem promessa de snapshot |
| PAGE-01 | Consulta com join 1:N e 100 linhas; contagem de queries | Sem multiplicar entidade, sem N+1, sem COUNT global automático; first/deep page com planos registrados |
| LAZY-01 | Abrir listagem de vendas/cliente sem clicar em detalhe, depois abrir/fechar/reabrir | Nenhuma consulta de detalhe inicial; solicita somente sob ação, foco volta à origem, auth novamente |
| LAZY-01 | Carregar mais duas vezes rápido, final da lista, timeout e retry | Uma solicitação válida por cursor, nenhum append duplicado, final sem trigger, erro com ação retry, DOM limitado |
| LAZY-01 | Lazy opcional dentro de scroll container, aba em foco, filtro trocado antes de resultado | Trigger correto, nada de cascata ilimitada, resultado obsoleto descartado, alternativa manual |
| TABLE-01 | Claro/escuro, 320/360/768/1440px, teclado, zoom 200%, leitor de tela/no JS | Controles e rótulos legíveis, foco preservado, sem overflow global, navegação e busca essencial funcionam |
| TABLE-01 | Fixture pequena vs grande, 10 usuários, query budget e p95 | Sem carregamento integral/linear por página profunda, evidência benchmark, payload medido; regressões corrigidas ou explicitamente justificadas |

Não declarar a tabela pronta se houver paginação apenas no frontend, se o servidor recuperar todos os registros, se detalhes forem carregados antes sem necessidade, se os testes de isolamento falharem ou se a navegação essencial depender de JavaScript. Sem CI/CD ou deploy.

## Histórico da cliente

R01.3 · [Implementação](../internal/clients/timeline.go) e [índices da migração 0014](../internal/platform/database/migrations/0014_client_timeline.sql). Acesse `/clients/{id}?section=timeline` ou o fragmento `/clients/{id}/detail?section=timeline`. O filtro `kind` aceita all, profile, visits ou finance. Omiti-lo equivale a all. A troca de filtro começa na primeira página. O histórico comercial exclui conteúdos de atendimento e campos de texto livre.

| Origem | Instante efetivo | Autoria |
|---|---|---|
| 1 · Criação, edição, arquivamento e reativação | audit_events.created_at | Conta da ação |
| 2 · Mudança de situação da reserva | appointment_events.occurred_at | Conta da transição |
| 3 · Venda confirmada | sales.confirmed_at | Primeiro evento sale.confirmed da mesma venda e clínica |
| 4 · Baixa | payments.received_at | Conta que registrou o pagamento |
| 5 · Devolução ou reembolso | financial_adjustments.effective_at | Conta do ajuste |
| 6 · Consumo de sessão | package_uses.used_at | Conta que registrou a utilização |

A tela mostra o número da conta, sem expor e-mail. Ausência de autoria fica explícita. A data da transição difere da data agendada. Devolução e reembolso podem pertencer à mesma operação. Valores apresentados têm função histórica, sem totalização. O histórico só representa eventos registrados nas fontes. Não sintetizar autoria ou criar eventos para preencher lacunas.

A consulta da ficha lê o cabeçalho e executa uma instrução de histórico, sem chamadas Go por linha. A autorização exclui ramos financeiros antes do UNION ALL. Cada ramo busca até 26 candidatos, e o resultado consolidado também tem limite 26. O item extra indica continuidade. O acesso à autoria da venda ocorre por subconsulta indexada no mesmo comando. Há custo por venda no banco, sem nova ida à aplicação.

A chave decrescente é (instante, origem numérica, ID da origem). A página anterior inverte a comparação e a ordenação e depois reverte os itens visíveis. Não renumerar origens sem mudar a versão do cursor. A proteção do cursor inclui direção, clínica, cliente, conta, papel, acesso financeiro e filtro. Cada requisição revalida a sessão. Os links consultam a base atual, sem congelar uma fotografia do histórico. Para ver eventos novos acima do cursor, volte ao início.

Executar TestClientTimeline com PostgreSQL descartável e TestTimelineScale para examinar o plano. Ver [medições locais](PERFORMANCE_REPORT.md#r013).
