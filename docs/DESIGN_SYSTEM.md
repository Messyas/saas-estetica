# Design system: contrato para implementação

Use R05 do [checklist](ROADMAP.md) para acompanhar a revisão por componente, dispositivo, tema e estado da interface.

**Interações** · [Contrato e exemplos](INTERACOES.md). JavaScript local é parte do design system. Para cada componente, especifique estados, teclado, foco, cancelamento, histórico e comportamento após trocas HTMX. O caminho HTML de contingência pode usar uma página dedicada.

Referência visual, não cópia de interface proprietária: [case Otther / AbacatePay](https://otther.co/works/abacate-pay), [amostra Estúdio](amostra.html), [GUIA](GUIA.md) (seção 7 tem precedência sobre propostas antigas) e [catálogo de componentes com código e licenças](COMPONENTES.md). O design moderno deve resultar de hierarquia, composição, consistência e acessibilidade, não de animação ou cards decorativos. O produto é próprio.

## 1. Fundamentos e fontes de verdade

| Conceito | Contrato |
|---|---|
| Paleta | Verde-lima sólido para ações, neutros oliva nos dois temas. Estados usam texto e cor semântica, com esmeralda para sucesso, âmbar para atenção e terracota para erros. Preferir superfícies sólidas. |
| Tokens | [scss/base/_tokens.scss](../internal/platform/web/scss/base/_tokens.scss). --canvas, --surface, --text, --muted, --line, --control, --accent, --primary, --on-primary, --tint, --positive/--waiting e fundos associados. Usar tokens existentes e estender semanticamente quando houver caso real. |
| Identidade atual | Claro com fundo #eef0e6, superfície #fdfdf8 e primário #c3e86a. Escuro com fundo #10130d, superfície #181c14 e primário #cee983. Usar `--on-primary` em ações e `--accent` para texto ou indicadores finos sobre superfícies neutras. |
| Tipo e espaço | Font stack do sistema e tamanhos em rem, corpo legível, legendas ~.9rem, espaçamentos --xs a --xxl, --gutter fluido, --touch 2.75rem; --radius .625rem, --panel-radius .875rem. Evitar métricas minúsculas. |
| Breakpoints | $compact 54rem, $mobile 40rem, mobile-first na composição nova; evitar dezenas de breakpoints por tela. |
| Estrutura | Um #shell e main semântico, sidebar inset, canvas neutro, workspace de fundo sólido e borda sutil, topo contextual, h1 e área principal de rolagem. Sem caixas dentro de caixas, uma ação principal por contexto. |
| Fontes | HTML em templates/pages e templates/components, SCSS por componente com @use, CSS gerado e embutido, JS local mínimo. Proibido copiar JSX/Tailwind/React, criar estilo inline por página ou editar CSS gerado à mão. |

Theme inicial prefers-color-scheme; controle claro/escuro persistido em localStorage, fallback sem storage. Preservar navegação sem JS. Localização pt-BR e expansão de 30–50% de rótulos; bdi/dir=auto para nomes, propriedades CSS lógicas e RTL exercitado. Datas e BRL formatadas por locale (sem conversão implícita). Sem foto de referência proprietária, fontes remotas ou decoração sem utilidade.

## 2. Componentes e sequência

O [catálogo](COMPONENTES.md) contém links de GitHub com commits fixados para Card, Badge, Alert, Table, Empty, Button, Dialog, Sheet, Sidebar, Toast, Tabs, Field, Input, Textarea, Select, Checkbox, Radio, Calendar, Combobox, Skeleton, Switch e outros. Conferir implementação local antes de criar. Usar exemplos para anatomia, não copiar interface de SaaS. Verificar licença antes de incorporar código e registrar notices.

| Componente | Prioridade / comportamento esperado |
|---|---|
| Shell, Topbar, Sidebar | Existentes; estender destinos conforme módulos funcionem. Ícone + texto, aria-current, recolher com aria-expanded; botão de navegação acessível. Em mobile, navegação compacta com rótulos; quatro destinos essenciais somente se couberem. |
| Button, Link, Field, Input, Select | Reusar existentes; variantes primary, secondary/default, quiet, destructive, loading/disabled/focus. Labels sempre visíveis, aria-describedby, aria-invalid, autocomplete. Acionamento por teclado; submit duplo bloqueado também no servidor. |
| Card/Panel, Metric | Existing panel/metric; 1–3 indicadores principais com período, unidade, fonte real. Sem KPI fictício no dashboard, sem sparkline que não ajude decisão. |
| Badge | Estado técnico allowlisted, texto localizado e cor semântica; neutro para desconhecido, sem depender de cor. |
| Table/List, Pagination, Filter | Componentes novos compartilhados para clientes/campanhas/financeiro. Cabeçalho, caption, th/scope, botão de ação; busca debounce 300ms com hx-sync this:replace; filtros removíveis; mobile stacked cards com relações label-valor, ou scroll local não global. Paginação por cursor no servidor, ordem estável; 25 linhas padrão e no máximo 100. Ver [TABLES.md](TABLES.md). |
| Modal/Dialog, Sheet/Drawer | Implementar quando necessário. dialog nativo, título e descrição, foco inicial e retorno à origem, Escape e botão fechar, erros mantêm diálogo e campos; detalhes lateral desktop, bottom sheet/tela cheia mobile; página normal sem JS. Ação destrutiva com confirmação explícita. |
| Alert, Toast/Status, Empty, Skeleton | Urgente persistente e role=alert quando dinâmico, sucesso discretamente via role=status, região existente antes de swap. Empty inicial distinto de filtro sem resultado. Skeleton com dimensões aproximadas e reduced-motion, sem esconder controles. Nunca esconder erro financeiro em toast que desaparece. |
| Tabs/Calendar/Timeline | Navegação por rótulo e teclas apropriadas, seletor nativo quando suficiente; agenda em lista/dia e semana; calendário anual de campanha com acesso a meses sem depender de cor/gesto. Histórico em lista semântica. |

O [contrato de tabelas](TABLES.md) detalha toolbar, colunas, rodapé, paginação, busca, estados, carregamento sob demanda e testes de desempenho. Aplicar em todas as novas listas.

## 3. Composição por tela

| Tela | Desktop | Mobile / ação principal |
|---|---|---|
| Acesso e conta | Formulário simples, estado MFA/recovery, gestão Google e segurança | Largura confortável, inputs e códigos com labels, ação explícita; sem formulário minúsculo |
| Dashboard da clínica | Seções agenda, clientes, financeiro autorizado, campanhas/alertas; KPIs com período e freshness | Cards empilhados; links para detalhes; estado parcial/desatualizado explícito |
| Administração global | Shell próprio com marcação Administração da plataforma; KPIs de clínicas/atividade/saúde, período e tabela paginada | Cards priorizados, lista de clínicas sem PII; não misturar navegação de cliente com admin |
| Agenda (início) | Toolbar data, filtro profissional, pequenas métricas reais, horários e badge; detalhes de reserva ao lado | Lista com hora/cliente/estado, Nova reserva; edição completa, sem drag obrigatório |
| Clientes | Mês, busca e chips, tabela com presença/compra/saldo, ficha lateral preserva lista | Cards/buscador, Ver ficha, Cadastrar cliente; histórico e contato no detalhe |
| Catálogo/equipe | Lista de profissionais/itens, abas simples, permissões visíveis conforme role | Formulários de tela inteira, arquivar com confirmação |
| Campanhas | Ano/mês, estados, tabela e indicadores de resultados, formulário, prévia de público | Lista por mês + Nova campanha; ações pausar/retomar e tarefas em fila |
| Modelos/contatos | Formulário texto com variáveis, prévia, tarefas com status de abertura e envio | Prévia legível, Abrir WhatsApp, marcar Enviei separado; nunca pressupor entrega |
| Alertas | Lista ordenada por prazo, filtros e actions; contador real | Próximas pendências e ação direta, adiar/resolver; sem gestos obrigatórios |
| Financeiro | Período e filtros, métricas faturado/recebido/a receber, compradores/ticket conforme área, parcelas e venda em detalhe | Cards empilhados, listas legíveis, Registrar venda/baixa, confirmação persistente e histórico |

O [contrato dos dashboards](DASHBOARDS.md) define fontes dos indicadores, restrições de dados e estados de atualização. Nenhum widget financeiro restrito é enviado no HTML de role sem permissão. Ambos aplicam o mesmo catálogo e tokens, sem novo framework.

## 4. Estados obrigatórios e acessibilidade

Para cada tela: inicial sem registros, preenchido (curto e longo), resultado zero após filtro, carregamento, validação por campo, permissão negada, falha 5xx/rede, sucesso, ação desabilitada e sessão expirada. Não preencher ausência de dados com 0 quando o dado é desconhecido; mostrar estado indisponível e nova tentativa. Requisição HTMX com erro esperado deve mostrar resposta correta e liberar loading; erro de rede não duplica POST. Manter #shell único, targets previsíveis, região de status e foco entre swaps. Testar history restore e HTML completo, todos os fluxos essenciais sem JS.

- WCAG 2.2 AA como alvo, ver GUIA: texto normal 4.5:1, grande 3:1; controles e informação visual não textual 3:1 quando exigido. Testar tema interativo, badges e foco. Preferir alvos de 44×44 px, no mínimo 24×24 nos casos sem exceção. Não esconder label em placeholder.
- Teclado Tab/Shift+Tab/Enter/Escape, focus ring visível e não obscurecido, skip link se necessário, respeitar reduced-motion. Modal sem fuga de foco, restaurar ao fechar, notificação sem roubar foco.
- 320/360/768/1440 px, zoom 200%, rótulos longos e nomes RTL, sem scroll horizontal da página. Sem carrossel para KPI essencial. Teste de leitor de tela quando disponível.
- Medir peso comprimido JS (incluindo HTMX) até 30 KiB e CSS até 20 KiB como orçamento inicial do GUIA; sem CDN de JS, imagens pesadas, gráfico decorativo ou runtime React. Novos componentes e tokens precisam de teste no catálogo.

## 5. Como revisar visual com a outra IA

Antes de implementar, descrever wireframe, anatomia, componentes reutilizados, estado real, ação principal, versão mobile e teclado. Depois, comparar com amostra e referência pelos princípios visuais (não pixel a pixel com marca alheia), gerar CSS/demo e testar navegador local. Capturar evidências de tela sem PII, não usar dados de demo como prova de funcionalidade. Rodar matriz [TESTING.md](TESTING.md). Se uma mudança exige token, variante ou dependência nova, justificar no catálogo. Toda rota deve representar um fluxo real e não um menu de botão sem função.

## Atendimento e modo cliente

Usar os [fluxos e estados CARE](ATENDIMENTO.md) como contrato para o formulário repetível, histórico, galeria comparativa, equipe e leitura. Reservar um layout sem navegação interna para a [assinatura no tablet](CARE_GOVERNANCE.md#assinatura-presencial-no-tablet). Diferenciar por texto rascunho, pendência, recusa e finalização. Nunca reduzir somente leitura a um campo desabilitado no navegador. Variantes propostas, ainda sem implementação.
