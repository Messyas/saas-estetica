# Catálogo de componentes • CRM

> Atualização pós-refatoração: o mapeamento completo de referências, licenças, estados e adaptação Go + HTMX + SCSS + `ui.js` dos componentes P1 implementados está em [UI_ENGINEERING.md](UI_ENGINEERING.md). A página interna de demonstração (`/_dev/components`) responde apenas quando `APP_ENV=local`.

O [contrato de design](DESIGN_SYSTEM.md) define prioridades, telas, variantes e casos de teste. A coluna de referências não indica componentes prontos.

## Implementações locais

Os caminhos abaixo partem de [internal/platform/web](../internal/platform/web/). Veja o [mapa da interface](ESTRUTURA.md) para compilar.

| Componente e variantes | HTML | SCSS | Testes |
|---|---|---|---|
| Acesso e painel com área de trabalho fixa | templates/layout.html | layout/_shell.scss e layout/_primitives.scss | TestLayoutContracts, TestWorkspaceShell e TestBrowserAcceptance |
| Barra lateral expandida, recolhida e móvel, marca e topo | templates/components/navigation.html | components/_navigation.scss e components/_mobile_nav.scss | TestBrowserAcceptance |
| Botão padrão, primário e discreto | button.button ou a.button | components/_button.scss | TestLayoutContracts |
| E-mail, senha, OTP, aviso e confirmação | templates/components/fields.html | components/_forms.scss | TestLayoutContracts e TestFactors |
| Painel, estado vazio e indicadores | templates/pages/agenda.html | components/_panel.scss e components/_metric.scss | TestDashboardWithoutDemoData e TestDemo |
| Horários e selo de situação | templates/components/schedule.html | components/_schedule.scss e components/_badge.scss | TestDemo |

O painel autenticado usa o creme e o carvão do Hanal como referência para os tokens neutros. O cabeçalho e a navegação ficam visíveis enquanto a área de trabalho rola. A margem interna é de 24 px e passa a 16 px em telas estreitas. Em telas compactas sem JavaScript, a navegação fica disponível na faixa horizontal e o documento volta a rolar.

No tema claro, a barra lateral usa uma superfície branca. O fundo cinza cria um vão entre a navegação e o conteúdo e forma a faixa superior, com o caminho e os controles centralizados na vertical.

Os ícones da barra lateral são estáticos. O grupo Catálogo abre os links Profissionais e Itens. No celular, o foco circula na gaveta aberta e volta à origem ao fechar.

Os diálogos nativos usam transições de entrada e saída onde há suporte a `overlay` e `transition-behavior`. O resultado da busca de clientes aparece no fluxo do formulário, com rolagem própria e sem encobrir o botão de carregar mais.

Datas, meses e horários usam `_temporal_picker.scss` e um módulo carregado no primeiro uso. Os controles originais continuam responsáveis por digitação, validação e envio HTML. Seletores de opções usam a paleta via `::picker(select)` onde disponível e mantêm o menu nativo nos demais navegadores.

Na barra recolhida, o controle de expansão fica abaixo da marca e os destinos usam alvos quadrados com cantos arredondados. Conta e saída usam ações discretas no rodapé.

## Referências externas

Códigos externos fixados por commit. A coluna React orienta a aparência e a coluna Go mostra uma implementação em templ. Ambas exigem adaptação para html/template. P1 indica o primeiro conjunto sugerido. P2 entra quando a tela precisar.

[Licença shadcn/ui](https://github.com/shadcn-ui/ui/blob/b37b8de86abf8da35698ac8a0249118959330ed6/LICENSE.md) · [Licença shadcn-templ](https://github.com/axadrn/shadcn-templ/blob/ce2644ae7642343545b66f02e4aff7bbc7283d03/LICENSE) · [Guia de adaptação](GUIA.md)

## P1 • Conteúdo e retorno ao usuário

| Componente | Contrato local | React | Go |
|---|---|---|---|
| Painel | article com título, valor e contexto. Evitar aninhar cartões. | [card.tsx](https://github.com/shadcn-ui/ui/blob/b37b8de86abf8da35698ac8a0249118959330ed6/apps/v4/registry/bases/radix/ui/card.tsx) | [card.templ](https://github.com/axadrn/shadcn-templ/blob/ce2644ae7642343545b66f02e4aff7bbc7283d03/components/card/card.templ) |
| Selo | span com estado textual. Neutro, sucesso ou atenção. | [badge.tsx](https://github.com/shadcn-ui/ui/blob/b37b8de86abf8da35698ac8a0249118959330ed6/apps/v4/registry/bases/radix/ui/badge.tsx) | [badge.templ](https://github.com/axadrn/shadcn-templ/blob/ce2644ae7642343545b66f02e4aff7bbc7283d03/components/badge/badge.templ) |
| Alerta | Aviso persistente. Reservar role=alert para erro urgente dinâmico. | [alert.tsx](https://github.com/shadcn-ui/ui/blob/b37b8de86abf8da35698ac8a0249118959330ed6/apps/v4/registry/bases/radix/ui/alert.tsx) | [alert.templ](https://github.com/axadrn/shadcn-templ/blob/ce2644ae7642343545b66f02e4aff7bbc7283d03/components/alert/alert.templ) |
| Tabela | caption, th com scope, paginação server-side e lazy seletivo conforme [TABLES.md](TABLES.md). Rolagem local no celular. | [table.tsx](https://github.com/shadcn-ui/ui/blob/b37b8de86abf8da35698ac8a0249118959330ed6/apps/v4/registry/bases/radix/ui/table.tsx) | [table.templ](https://github.com/axadrn/shadcn-templ/blob/ce2644ae7642343545b66f02e4aff7bbc7283d03/components/table/table.templ) |
| Estado vazio | Distinguir lista inicial de filtro sem resultado. Oferecer ação. | [empty.tsx](https://github.com/shadcn-ui/ui/blob/b37b8de86abf8da35698ac8a0249118959330ed6/apps/v4/registry/bases/radix/ui/empty.tsx) | [empty.templ](https://github.com/axadrn/shadcn-templ/blob/ce2644ae7642343545b66f02e4aff7bbc7283d03/components/empty/empty.templ) |
| Carregamento | hx-indicator e texto em região de status. Evitar saltos. | [spinner.tsx](https://github.com/shadcn-ui/ui/blob/b37b8de86abf8da35698ac8a0249118959330ed6/apps/v4/registry/bases/radix/ui/spinner.tsx) | [spinner.templ](https://github.com/axadrn/shadcn-templ/blob/ce2644ae7642343545b66f02e4aff7bbc7283d03/components/spinner/spinner.templ) |
| Divisor | hr quando separar assuntos. Borda CSS para decoração. | [separator.tsx](https://github.com/shadcn-ui/ui/blob/b37b8de86abf8da35698ac8a0249118959330ed6/apps/v4/registry/bases/radix/ui/separator.tsx) | [separator.templ](https://github.com/axadrn/shadcn-templ/blob/ce2644ae7642343545b66f02e4aff7bbc7283d03/components/separator/separator.templ) |
| Avatar | Iniciais quando não houver foto. Evitar repetir nome no leitor de tela. | [avatar.tsx](https://github.com/shadcn-ui/ui/blob/b37b8de86abf8da35698ac8a0249118959330ed6/apps/v4/registry/bases/radix/ui/avatar.tsx) | [avatar.templ](https://github.com/axadrn/shadcn-templ/blob/ce2644ae7642343545b66f02e4aff7bbc7283d03/components/avatar/avatar.templ) |

## P1 • Ações e navegação

| Componente | Contrato local | React | Go |
|---|---|---|---|
| Botão | button com type explícito. Primário, secundário, discreto ou destrutivo. | [button.tsx](https://github.com/shadcn-ui/ui/blob/b37b8de86abf8da35698ac8a0249118959330ed6/apps/v4/registry/bases/radix/ui/button.tsx) | [button.templ](https://github.com/axadrn/shadcn-templ/blob/ce2644ae7642343545b66f02e4aff7bbc7283d03/components/button/button.templ) |
| Barra lateral | nav com aria-current. Recolher no celular sem perder acesso. | [sidebar.tsx](https://github.com/shadcn-ui/ui/blob/b37b8de86abf8da35698ac8a0249118959330ed6/apps/v4/registry/bases/radix/ui/sidebar.tsx) | [sidebar.templ](https://github.com/axadrn/shadcn-templ/blob/ce2644ae7642343545b66f02e4aff7bbc7283d03/components/sidebar/sidebar.templ) |
| Caminho | nav nomeado com lista ordenada e página atual. | [breadcrumb.tsx](https://github.com/shadcn-ui/ui/blob/b37b8de86abf8da35698ac8a0249118959330ed6/apps/v4/registry/bases/radix/ui/breadcrumb.tsx) | [breadcrumb.templ](https://github.com/axadrn/shadcn-templ/blob/ce2644ae7642343545b66f02e4aff7bbc7283d03/components/breadcrumb/breadcrumb.templ) |
| Paginação | Anterior/próximo por cursor, filtros preservados, 25/50/100 linhas. Não exigir contagem total. [Contrato](TABLES.md). | [pagination.tsx](https://github.com/shadcn-ui/ui/blob/b37b8de86abf8da35698ac8a0249118959330ed6/apps/v4/registry/bases/radix/ui/pagination.tsx) | [pagination.templ](https://github.com/axadrn/shadcn-templ/blob/ce2644ae7642343545b66f02e4aff7bbc7283d03/components/pagination/pagination.templ) |
| Modal | dialog com título, foco inicial, Escape e retorno de foco. | [dialog.tsx](https://github.com/shadcn-ui/ui/blob/b37b8de86abf8da35698ac8a0249118959330ed6/apps/v4/registry/bases/radix/ui/dialog.tsx) | [dialog.templ](https://github.com/axadrn/shadcn-templ/blob/ce2644ae7642343545b66f02e4aff7bbc7283d03/components/dialog/dialog.templ) |
| Confirmação | Exibir impacto e nome da ação. Foco inicial em cancelar. | [alert-dialog.tsx](https://github.com/shadcn-ui/ui/blob/b37b8de86abf8da35698ac8a0249118959330ed6/apps/v4/registry/bases/radix/ui/alert-dialog.tsx) | [alertdialog.templ](https://github.com/axadrn/shadcn-templ/blob/ce2644ae7642343545b66f02e4aff7bbc7283d03/components/alertdialog/alertdialog.templ) |
| Painel lateral | dialog alinhado à borda para ficha rápida. Acesso por página também. | [sheet.tsx](https://github.com/shadcn-ui/ui/blob/b37b8de86abf8da35698ac8a0249118959330ed6/apps/v4/registry/bases/radix/ui/sheet.tsx) | [sheet.templ](https://github.com/axadrn/shadcn-templ/blob/ce2644ae7642343545b66f02e4aff7bbc7283d03/components/sheet/sheet.templ) |
| Abas | Links com aria-current para subpáginas. Se forem abas reais, implementar setas e foco. | [tabs.tsx](https://github.com/shadcn-ui/ui/blob/b37b8de86abf8da35698ac8a0249118959330ed6/apps/v4/registry/bases/radix/ui/tabs.tsx) | [tabs.templ](https://github.com/axadrn/shadcn-templ/blob/ce2644ae7642343545b66f02e4aff7bbc7283d03/components/tabs/tabs.templ) |

## P1 • Formulários

| Componente | Contrato local | React | Go |
|---|---|---|---|
| Campo | Agrupar rótulo, dica e erro. Usar aria-describedby. | [field.tsx](https://github.com/shadcn-ui/ui/blob/b37b8de86abf8da35698ac8a0249118959330ed6/apps/v4/registry/bases/radix/ui/field.tsx) | [field.templ](https://github.com/axadrn/shadcn-templ/blob/ce2644ae7642343545b66f02e4aff7bbc7283d03/components/field/field.templ) |
| Rótulo | for ligado ao id único do controle. | [label.tsx](https://github.com/shadcn-ui/ui/blob/b37b8de86abf8da35698ac8a0249118959330ed6/apps/v4/registry/bases/radix/ui/label.tsx) | [label.templ](https://github.com/axadrn/shadcn-templ/blob/ce2644ae7642343545b66f02e4aff7bbc7283d03/components/label/label.templ) |
| Entrada | Tipo adequado, autocomplete e erro com aria-invalid. | [input.tsx](https://github.com/shadcn-ui/ui/blob/b37b8de86abf8da35698ac8a0249118959330ed6/apps/v4/registry/bases/radix/ui/input.tsx) | [input.templ](https://github.com/axadrn/shadcn-templ/blob/ce2644ae7642343545b66f02e4aff7bbc7283d03/components/input/input.templ) |
| Texto longo | Modelo de mensagem com limite e prévia. | [textarea.tsx](https://github.com/shadcn-ui/ui/blob/b37b8de86abf8da35698ac8a0249118959330ed6/apps/v4/registry/bases/radix/ui/textarea.tsx) | [textarea.templ](https://github.com/axadrn/shadcn-templ/blob/ce2644ae7642343545b66f02e4aff7bbc7283d03/components/textarea/textarea.templ) |
| Seleção | select nativo para filtros de poucas opções. | [native-select.tsx](https://github.com/shadcn-ui/ui/blob/b37b8de86abf8da35698ac8a0249118959330ed6/apps/v4/registry/bases/radix/ui/native-select.tsx) | [nativeselect.templ](https://github.com/axadrn/shadcn-templ/blob/ce2644ae7642343545b66f02e4aff7bbc7283d03/components/nativeselect/nativeselect.templ) |
| Caixa de seleção | Permitir múltiplas escolhas e explicitar desmarcação. | [checkbox.tsx](https://github.com/shadcn-ui/ui/blob/b37b8de86abf8da35698ac8a0249118959330ed6/apps/v4/registry/bases/radix/ui/checkbox.tsx) | [checkbox.templ](https://github.com/axadrn/shadcn-templ/blob/ce2644ae7642343545b66f02e4aff7bbc7283d03/components/checkbox/checkbox.templ) |
| Escolha única | fieldset e legend com radios do mesmo name. | [radio-group.tsx](https://github.com/shadcn-ui/ui/blob/b37b8de86abf8da35698ac8a0249118959330ed6/apps/v4/registry/bases/radix/ui/radio-group.tsx) | [radiogroup.templ](https://github.com/axadrn/shadcn-templ/blob/ce2644ae7642343545b66f02e4aff7bbc7283d03/components/radiogroup/radiogroup.templ) |

## P2 • Extensões sob demanda

| Componente | Contrato local | React | Go |
|---|---|---|---|
| Seções | details e summary para histórico extenso. | [accordion.tsx](https://github.com/shadcn-ui/ui/blob/b37b8de86abf8da35698ac8a0249118959330ed6/apps/v4/registry/bases/radix/ui/accordion.tsx) | [accordion.templ](https://github.com/axadrn/shadcn-templ/blob/ce2644ae7642343545b66f02e4aff7bbc7283d03/components/accordion/accordion.templ) |
| Ações extras | Preferir lista de links em details. Não usar role=menu sem teclado completo. | [dropdown-menu.tsx](https://github.com/shadcn-ui/ui/blob/b37b8de86abf8da35698ac8a0249118959330ed6/apps/v4/registry/bases/radix/ui/dropdown-menu.tsx) | [dropdownmenu.templ](https://github.com/axadrn/shadcn-templ/blob/ce2644ae7642343545b66f02e4aff7bbc7283d03/components/dropdownmenu/dropdownmenu.templ) |
| Calendário | Começar por input date. Agenda completa é composição do domínio. | [calendar.tsx](https://github.com/shadcn-ui/ui/blob/b37b8de86abf8da35698ac8a0249118959330ed6/apps/v4/registry/bases/radix/ui/calendar.tsx) | [calendar.templ](https://github.com/axadrn/shadcn-templ/blob/ce2644ae7642343545b66f02e4aff7bbc7283d03/components/calendar/calendar.templ) |
| Busca assistida | Busca de clientes com setas, Enter, Escape e anúncio de resultados. | [combobox.tsx](https://github.com/shadcn-ui/ui/blob/b37b8de86abf8da35698ac8a0249118959330ed6/apps/v4/registry/bases/radix/ui/combobox.tsx) | [combobox.templ](https://github.com/axadrn/shadcn-templ/blob/ce2644ae7642343545b66f02e4aff7bbc7283d03/components/combobox/combobox.templ) |
| Progresso | progress com rótulo e valor real da tarefa. | [progress.tsx](https://github.com/shadcn-ui/ui/blob/b37b8de86abf8da35698ac8a0249118959330ed6/apps/v4/registry/bases/radix/ui/progress.tsx) | [progress.templ](https://github.com/axadrn/shadcn-templ/blob/ce2644ae7642343545b66f02e4aff7bbc7283d03/components/progress/progress.templ) |
| Esqueleto | Reservar espaço, ocultar decoração de leitores e reduzir movimento. | [skeleton.tsx](https://github.com/shadcn-ui/ui/blob/b37b8de86abf8da35698ac8a0249118959330ed6/apps/v4/registry/bases/radix/ui/skeleton.tsx) | [skeleton.templ](https://github.com/axadrn/shadcn-templ/blob/ce2644ae7642343545b66f02e4aff7bbc7283d03/components/skeleton/skeleton.templ) |
| Interruptor | Checkbox rotulado para ativar campanha. Confirmar a persistência. | [switch.tsx](https://github.com/shadcn-ui/ui/blob/b37b8de86abf8da35698ac8a0249118959330ed6/apps/v4/registry/bases/radix/ui/switch.tsx) | [switch.templ](https://github.com/axadrn/shadcn-templ/blob/ce2644ae7642343545b66f02e4aff7bbc7283d03/components/switch/switch.templ) |
| Dica | Acessível por teclado e dispensável com Escape. Nenhuma informação essencial exclusiva. | [tooltip.tsx](https://github.com/shadcn-ui/ui/blob/b37b8de86abf8da35698ac8a0249118959330ed6/apps/v4/registry/bases/radix/ui/tooltip.tsx) | [tooltip.templ](https://github.com/axadrn/shadcn-templ/blob/ce2644ae7642343545b66f02e4aff7bbc7283d03/components/tooltip/tooltip.templ) |
| Grupo de botões | Agrupar período diário, semanal e mensal com nome acessível. | [button-group.tsx](https://github.com/shadcn-ui/ui/blob/b37b8de86abf8da35698ac8a0249118959330ed6/apps/v4/registry/bases/radix/ui/button-group.tsx) | [buttongroup.templ](https://github.com/axadrn/shadcn-templ/blob/ce2644ae7642343545b66f02e4aff7bbc7283d03/components/buttongroup/buttongroup.templ) |
| Item de lista | li para alerta com título, prazo e ação. | [item.tsx](https://github.com/shadcn-ui/ui/blob/b37b8de86abf8da35698ac8a0249118959330ed6/apps/v4/registry/bases/radix/ui/item.tsx) | [item.templ](https://github.com/axadrn/shadcn-templ/blob/ce2644ae7642343545b66f02e4aff7bbc7283d03/components/item/item.templ) |
| Gaveta | Só se sheet não bastar. Oferecer botão de fechamento além do gesto. | [drawer.tsx](https://github.com/shadcn-ui/ui/blob/b37b8de86abf8da35698ac8a0249118959330ed6/apps/v4/registry/bases/radix/ui/drawer.tsx) | [drawer.templ](https://github.com/axadrn/shadcn-templ/blob/ce2644ae7642343545b66f02e4aff7bbc7283d03/components/drawer/drawer.templ) |

## Composições do produto

| Tela | Composição |
|---|---|
| Dashboard e Administração global | Shell (navegação por escopo), cards/metric, filtros de período, tabela paginada, alertas de freshness e estado vazio; [contrato](DASHBOARDS.md) |
| Clientes | Filtros, cartões paginados, ficha lateral e ações visíveis de cadastro. `_client_cards.scss` organiza o resumo e os detalhes expansíveis. `templates/components/client_actions.html` oferece edição, confirmação de arquivamento e restauração em diálogo ou página. Cobertura em `TestClientActionsAreDiscoverable` e `TestClientsPaginationSearchLazyAndAuthzHTTP`. |
| Catálogo | Listas de profissionais e itens com filtro Ativos/Arquivados e ações de edição, exclusão por arquivamento e restauração. `templates/components/catalog_actions.html` compartilha as ações de linha e os formulários em diálogo ou página. Cobertura em `TestCatalogAuthorizationAndIsolationHTTP` e `TestBrowserAcceptance`. |
| Regras de notificação | Edição em diálogo ou página e desativação e reativação pela linha. A edição preserva o evento e a situação da regra. Cobertura em `TestAlertsNotificationsOutboxAndMetricsHTTP` e `TestBrowserAcceptance`. |
| Agenda | Seletor de dia, listas por horário, badge textual e formulário de reserva. A ação Editar agendamento fica na linha e no cartão do dia no celular. `templates/pages/appointment_edit.html` compartilha o formulário em diálogo e página. Cobertura em `TestAppointmentsHTTPFlowsAndIsolation` e `TestBrowserAcceptance`. |
| Campanhas | Tabela com edição e confirmação de descarte para rascunhos, indicadores e prévia de WhatsApp. Os formulários de `templates/components/campaign_actions.html` também funcionam sem JavaScript. |
| Faturamento | Cartões de vendas, recebidos e saldo, tabela de parcelas e confirmação de baixa |
| Alertas | Lista por prazo, aviso persistente e mensagem transitória com role=status |

Ao implementar, acrescentar caminho local, variantes e teste à linha correspondente. Manter apenas uma implementação para contratos equivalentes.
