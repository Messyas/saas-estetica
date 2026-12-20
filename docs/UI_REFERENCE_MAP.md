# UI Reference Map & Behavioral Reverse-Engineering (`Estúdio`)

Este documento consolida a engenharia reversa visual, estrutural e comportamental das referências públicas analisadas para o redesign profissional do **Estúdio**, respeitando licenças e preservando identidade original em crimson + neutros com arquitetura leve (`Go + html/template + HTMX 2.0.8 + ES Modules + SCSS`).

Nenhuma marca proprietária, layout protegido ou runtime React/Tailwind é copiado. As referências orientam anatomia semântica, microinterações, acessibilidade (WAI-ARIA APG / WCAG 2.2 AA), densidade operacional e ergonomia para clínicas de estética.

---

## Matriz Completa de Referências

### 1. App Shell, Inset Sidebar & Workspace Elevado
1. **Referências estudadas:** [Otther / AbacatePay](https://otther.co/works/abacate-pay), [Linear UI Refresh](https://linear.app/changelog/2026-03-12-ui-refresh), [shadcn/ui SidebarInset](https://ui.shadcn.com/docs/components/radix/sidebar), [Vercel Geist](https://vercel.com/geist).
2. **Código público:** `https://github.com/shadcn-ui/ui/blob/b37b8de86abf8da35698ac8a0249118959330ed6/apps/v4/registry/bases/radix/ui/sidebar.tsx`
3. **Versão/Commit:** `shadcn/ui` `b37b8de8` · Linear `2026-03-12` UI refresh · Geist `2025/2026`.
4. **Licença:** MIT (`shadcn/ui`); estudo conceitual público (Otther, Linear, Vercel).
5. **Estrutura visual:** Canvas neutro suave abrigando sidebar discreta (menor contraste que o conteúdo principal) + superfície principal elevada com raio consistente (`12–14px`), borda hairline/shadow-border única e topbar contextual compacta (`56px`).
6. **Comportamentos:** Recolher sidebar em modo ícones no desktop com estado persistido; tooltips no modo recolhido; preservar `#shell` em swaps parciais; drawer lateral + bottom nav com safe-area no mobile.
7. **Estados:** `expanded`, `collapsed`, `active` (`aria-current="page"`), `hover`, `focus-visible`, `mobile-drawer-open`, `light`/`dark`.
8. **Teclado:** `Tab`/`Shift+Tab` linear, `Escape` fecha drawer mobile e devolve foco, atalho global `Ctrl+K` / `Cmd+K` abre Command Palette sem interceptar digitação em inputs.
9. **Mobile:** Bottom navigation com 4 destinos essenciais + botão `Mais` abrindo drawer lateral; topbar compacta; zero scroll horizontal em `320px`.
10. **Adaptação Estúdio:** CSS Grid `.shell` + `.workspace` + `.sidebar` + `.mobile-nav` em SCSS modular; `ui.js` persiste recolhimento em `localStorage`; `hx-boost` na navegação com `#shell` preservado.
11. **Implementação local:** `templates/layout.html`, `templates/components/navigation.html`, `scss/layout/_shell.scss`, `scss/components/_navigation.scss`, `scss/components/_mobile_nav.scss`, `assets/ui.js`.
12. **Testes:** `TestLayoutContracts`, `TestBrowserAcceptance` (`320–1920px`, `zoom 200%`, claro/escuro).

---

### 2. Agenda Visual Profissional (Timeline por Profissional & Modos)
1. **Referências estudadas:** [Mangomint](https://www.mangomint.com), [Fresha](https://www.fresha.com), [Square Appointments](https://squareup.com), [Cal.com](https://github.com/calcom/cal.com), [FullCalendar Resource TimeGrid](https://github.com/fullcalendar/fullcalendar).
2. **Código público:** `https://github.com/fullcalendar/fullcalendar` (`@fullcalendar/timegrid`) e `https://github.com/calcom/cal.com`.
3. **Versão/Commit:** FullCalendar `v6` · Cal.com `main` (2025/2026).
4. **Licença:** MIT (`@fullcalendar/core`, `@fullcalendar/timegrid`); AGPLv3 (`cal.com` — **apenas referência conceitual, zero código copiado**).
5. **Estrutura visual:** Régua vertical de horários à esquerda (30 min / 60 min) + colunas fixas por profissional (`sticky` header com avatar/iniciais e contagem do dia) + blocos proporcionais à duração (`top = minutesFromStart * ppm`, `height = duration * ppm`) + linha indicadora de hora atual + slots vazios clicáveis.
6. **Comportamentos:** Alternância `Dia (Grade)` / `Semana` / `Lista` (alternativa acessível completa); clique em slot vazio abre modal de criação pré-preenchido com data, hora e profissional; clique em bloco abre sheet de detalhes com ações de ciclo de vida (`Confirmar`, `Chegada`, `Iniciar`, `Finalizar`, `Reagendar`, `Cancelar`, `Falta`); cálculo de sobreposição visual sem alterar duração real.
7. **Estados:** `scheduled`, `confirmed`, `waiting`, `in_progress`, `completed`, `cancelled`, `no_show`, `rescheduled`, `slot-hover`, `current-time`, `out-of-hours`, `loading`.
8. **Teclado:** Todos os blocos e slots são `<button>`/`<a>` focáveis por `Tab`; `Enter`/`Space` abre detalhes ou criação contextual; modo `Lista` oferece navegação tabular sem depender de posicionamento espacial ou drag-and-drop.
9. **Mobile:** Um dia por vez, filtro rápido por profissional (chips/select), timeline vertical compacta ou alternância instantânea para lista + sheet inferior/tela inteira. Nunca esmaga 7 colunas.
10. **Adaptação Estúdio:** Go calcula coordenadas seguras no fuso da clínica (`topPct` / `topPx`, `heightPx`, faixas de sobreposição `laneIndex`/`laneCount`) no servidor e entrega HTML semântico; módulo JS sob demanda (`assets/js/agenda.js`) atualiza a linha de horário atual, gerencia clique em slot vazio, auto-scroll para o horário comercial/atual e atalhos sem inflar o bundle inicial.
11. **Implementação local:** `internal/platform/web/appointments.go`, `templates/pages/agenda.html`, `templates/fragments/agenda_fragments.html`, `scss/components/_calendar.scss`, `assets/js/agenda.js`.
12. **Testes:** `TestAgendaVisualTimelineAndOverlapLayout`, `TestStageDModalSheetAndOOBInteractions`, `TestBrowserAcceptance` (desktop + mobile + no-JS + conflito `409`).

---

### 3. Dialog, AlertDialog & Sheet / BottomSheet
1. **Referências estudadas:** [Radix Dialog](https://www.radix-ui.com/primitives/docs/components/dialog), [Radix AlertDialog](https://www.radix-ui.com/primitives/docs/components/alert-dialog), [shadcn/ui Sheet](https://ui.shadcn.com/docs/components/radix/sheet), [Vaul](https://github.com/emilkowalski/vaul), [Vercel Geist Sheet](https://vercel.com/geist/sheet), [WAI-ARIA APG Dialog](https://www.w3.org/WAI/ARIA/apg/patterns/dialog-modal/).
2. **Código público:** `https://github.com/radix-ui/primitives/tree/main/packages/react/dialog`, `https://github.com/emilkowalski/vaul`, `https://github.com/shadcn-ui/ui/blob/b37b8de86abf8da35698ac8a0249118959330ed6/apps/v4/registry/bases/radix/ui/sheet.tsx`.
3. **Versão/Commit:** Radix `1.x`, Vaul `1.x`, shadcn `b37b8de8`.
4. **Licença:** MIT.
5. **Estrutura visual:** Modal centralizado (`max-width: 34rem`), Sheet ancorado à borda com margem inset sutil no desktop (inspiração Geist) e bottom-sheet arredondado no topo no mobile (inspiração Vaul/Fresha), cabeçalho e rodapé sticky com scroll apenas no corpo.
6. **Comportamentos:** `<dialog>.showModal()` nativo (focus trap + top-layer + backdrop inert); captura de acionador antes do `htmx:beforeRequest` (`data-focus-key`); tracking dirty em `WeakSet` com descarte unificado via `#confirm-dialog`; `clearDirtyDialog` apenas em `2xx` sem `X-Error-Fragment`; fechamento apenas após confirmação (`HX-Trigger-After-Swap: closeOverlay`).
7. **Estados:** `closed`, `opening`, `open`, `dirty`, `submitting`, `validation-error`, `closing`.
8. **Teclado:** `Tab`/`Shift+Tab` preso no diálogo; `Escape` fecha lista interna (combobox) antes do diálogo, e aciona confirmação se dirty; foco inicial em `[aria-invalid="true"]` ou `[autofocus]`; retorno de foco garantido ao fechar.
9. **Mobile:** Sheet vira bottom-sheet (ou tela cheia para formulários longos) com safe-area inferior e cabeçalho sticky.
10. **Adaptação Estúdio:** 3 instâncias reutilizáveis (`#modal-dialog`, `#sheet-dialog`, `#confirm-dialog`) em `layout.html`; nenhum modal por linha; fallback HTML em página dedicada (`/team/new`, `/clients/new`, `/appointments/new`, `/sales/new`).
11. **Implementação local:** `templates/layout.html`, `scss/components/_overlay.scss`, `assets/js/dialog.js`.
12. **Testes:** `TestTeamReferenceScreenFlows`, `TestStageDModalSheetAndOOBInteractions`, `TestBrowserAcceptance` (`10×` ciclos, dirty Escape, foco inicial e retorno).

---

### 4. Async Combobox & Command Palette
1. **Referências estudadas:** [cmdk](https://github.com/pacocoursey/cmdk), [Raycast](https://www.raycast.com), [Linear ⌘K](https://linear.app), [Base UI Combobox](https://github.com/mui/base-ui), [React Aria ComboBox](https://github.com/adobe/react-spectrum), [WAI-ARIA APG Combobox](https://www.w3.org/WAI/ARIA/apg/patterns/combobox/).
2. **Código público:** `https://github.com/pacocoursey/cmdk`, `https://github.com/mui/base-ui`, `https://github.com/adobe/react-spectrum`.
3. **Versão/Commit:** `cmdk 1.x`, `base-ui 1.x`, `react-spectrum 3.x`.
4. **Licença:** MIT (`cmdk`, `base-ui`), Apache-2.0 (`react-spectrum`).
5. **Estrutura visual:** Input com popup listado flutuante, indicador de busca, opção ativa destacada sem sair do input, botão externo `Carregar mais` fora do `role="listbox"`; Command Palette em diálogo compacto com busca instantânea por atalhos e páginas permitidas.
6. **Comportamentos:** Debounce `300ms`, `AbortController` + contador `revision` descartando respostas fora de ordem; `setCustomValidity` ao editar após seleção; paginação opaca por cursor (25/página); Command Palette (`Ctrl+K`/`Cmd+K`) lista apenas destinos autorizados já presentes na navegação renderizada pelo servidor (zero vazamento de permissão).
7. **Estados:** `closed`, `open`, `loading`, `results`, `empty`, `error`, `selected`, `invalid`.
8. **Teclado:** `ArrowDown`/`ArrowUp` movem `aria-activedescendant` e `aria-selected`; `Enter` seleciona; `Escape` fecha lista antes de fechar modal (`stopPropagation`); `Ctrl+K` / `Cmd+K` abre Command Palette.
9. **Mobile:** Alvos `>= 44px`, teclado virtual preservado, alternativa HTML paginada sem JS (`POST /appointments/new`, `POST /sales/new`).
10. **Adaptação Estúdio:** `client-combobox` com `[data-fallback]` + `[data-enhanced]` garantindo exatamente um `client_id` submetido; Command Palette leve em `assets/js/command.js` alimentado pelos links reais de `#side`.
11. **Implementação local:** `templates/components/combobox.html`, `templates/fragments/combobox_options.html`, `scss/components/_combobox.scss`, `assets/js/combobox.js`, `assets/js/command.js`.
12. **Testes:** `TestClientComboboxLookup2000ClientsAndCrossClinicGuard`, `TestBrowserAcceptance` (corrida fora de ordem `A`/`B`, validade customizada, `ArrowDown+Enter`, `Escape`, 2 instâncias).

---

### 5. DataTable, Toolbar, Filtros & Paginação por Cursor
1. **Referências estudadas:** [TanStack Table](https://github.com/TanStack/table), [Stripe Dashboard](https://stripe.com), [AbacatePay](https://otther.co/works/abacate-pay), [shadcn/ui Table](https://ui.shadcn.com/docs/components/radix/table).
2. **Código público:** `https://github.com/TanStack/table`, `https://github.com/shadcn-ui/ui/blob/b37b8de86abf8da35698ac8a0249118959330ed6/apps/v4/registry/bases/radix/ui/table.tsx`.
3. **Versão/Commit:** TanStack Table `v8`, shadcn `b37b8de8`.
4. **Licença:** MIT.
5. **Estrutura visual:** Cabeçalho sticky discreto, densidade confortável com nome em destaque + metadado secundário empilhado (evitando 9 colunas apertadas e telefones quebrados), colunas monetárias alinhadas à direita com `tabular-nums`, chips de filtros ativos removíveis, paginação keyset limpa no rodapé.
6. **Comportamentos:** Busca sem PII em URL (`POST /clients/search`, `POST /team/search`), `hx-sync="this:replace"`, atualização OOB de cabeçalhos e avisos (`#clients-header`, `#clients-period-notice`, `#billing-header`), preservação de filtros após edição.
7. **Estados:** `default`, `sorted`, `filtered` (com chips), `empty-initial`, `empty-filtered`, `loading`, `mobile-cards`.
8. **Teclado:** Links/botões por linha acessíveis por `Tab`, dropdown com setas e `Escape`, cabeçalhos semânticos `th[scope="col"]` + `caption`.
9. **Mobile:** Transformação responsiva em cartões rotulados (`data-label`) com ação principal acessível sem hover; zero overflow em `320px`.
10. **Adaptação Estúdio:** Componente `.data-table` consolidado + subtexto estruturado (`.data-table__stack`, `.data-table__nowrap`) para telefone/nome sem quebra feia.
11. **Implementação local:** `scss/components/_table.scss`, `templates/components/pagination.html`, `templates/fragments/{client,team,billing}_fragments.html`.
12. **Testes:** `TestLayoutContracts`, `TestStageDModalSheetAndOOBInteractions`, `TestBrowserAcceptance`.

---

### 6. Toast, DropdownMenu, Tooltip & SegmentedControl
1. **Referências estudadas:** [Sonner](https://github.com/emilkowalski/sonner), [Radix DropdownMenu](https://www.radix-ui.com/primitives/docs/components/dropdown-menu), [Floating UI](https://github.com/floating-ui/floating-ui), [Lucide Icons](https://github.com/lucide-icons/lucide).
2. **Código público:** `https://github.com/emilkowalski/sonner`, `https://github.com/floating-ui/floating-ui`, `https://github.com/lucide-icons/lucide`.
3. **Versão/Commit:** Sonner `2.x`, Floating UI `1.x`, Lucide `0.x`.
4. **Licença:** MIT (Sonner, Floating UI), ISC (Lucide).
5. **Estrutura visual:** Toasts empilhados discretos no canto inferior com ícone semântico SVG + botão fechar; dropdown com posicionamento seguro (evitando recorte por overflow); ícones SVG stroke uniforme `1.75` (`24×24 viewBox`, inspiração Lucide — sem emojis como ícones).
6. **Comportamentos:** Toasts disparados por `HX-Trigger-After-Swap` ou falha de rede (`role="status"` / `role="alert"`); dropdown abre com clique/`Enter`/`Space`, navega por `ArrowUp`/`ArrowDown`, fecha com `Escape` ou clique fora e devolve foco ao gatilho; segmented control para alternância de modos (`Dia / Semana / Lista`).
7. **Estados:** `default`, `hover`, `focus-visible`, `open`, `active`, `danger`, `dismissing`.
8. **Teclado:** Conforme WAI-ARIA APG Menu Button (`Enter`/`Space`, `ArrowDown`/`ArrowUp`, `Escape`).
9. **Mobile:** Toasts posicionados acima da bottom-nav; menus respeitam borda do viewport.
10. **Adaptação Estúdio:** Implementação nativa enxuta em `assets/js/dialog.js` e `assets/ui.js` sem dependências externas em produção.
11. **Implementação local:** `scss/components/_toast.scss`, `scss/components/_dropdown.scss`, `scss/components/_button.scss`, `assets/js/dialog.js`, `assets/ui.js`.
12. **Testes:** `TestTeamReferenceScreenFlows`, `TestBrowserAcceptance`.

---

### 7. Dashboard Financeiro & Operacional (Hierarquia + Self-Polling)
1. **Referências estudadas:** [Stripe Dashboard](https://stripe.com), [Otther / AbacatePay](https://otther.co/works/abacate-pay), [Mangomint](https://www.mangomint.com), [Vercel Geist](https://vercel.com/geist).
2. **Código público:** Conceitos públicos de arquitetura visual e hierarquia; sem código externo copiado.
3. **Versão/Commit:** Referências públicas `2025/2026`.
4. **Licença:** Referência conceitual (sem cópia).
5. **Estrutura visual:** Separação clara entre faixa financeira principal (faturamento, recebido, a receber com barra proporcional de realização + destaque de vencido) e faixa operacional/relacionamento (agenda de hoje, comparecimento/faltas, próximos atendimentos e alertas/campanhas), sem 8 cards idênticos.
6. **Comportamentos:** Self-polling via `GET /dashboard/summary` e `GET /admin/dashboard/summary` apenas enquanto pendente (`unavailable`/`updating`, máx. 12 tentativas), pausando em aba oculta (`visibilitychange`), parando imediatamente ao ficar `ready` (`0` requests extras), com retry manual em erro ou timeout.
7. **Estados:** `fresh`, `updating`, `stale`, `unavailable`, `timed-out`, `error`, `finance-authorized` vs `finance-restricted`.
8. **Teclado:** Seletor de mês, retry manual e links de ação 100% operáveis por teclado; `aria-live="polite"` no resumo.
9. **Mobile:** Faixa financeira compacta no topo (grid 2 colunas para números-chave) evitando ocupar 100% da primeira dobra com cards empilhados gigantes.
10. **Adaptação Estúdio:** Read models existentes (`<= 5 SELECTs`, zero recomputação em GET); indicadores derivados apenas de dados reais já retornados pela projeção (ex.: proporção recebido vs faturado em barra SVG/CSS acessível com resumo textual, sem tendências inventadas).
11. **Implementação local:** `internal/platform/web/dashboard.go`, `admin.go`, `templates/pages/dashboard.html`, `admin.html`, `templates/fragments/dashboard_fragments.html`, `scss/components/_metric.scss`, `assets/js/dashboard.js`.
12. **Testes:** `TestDashboardSelfPollingStopsOnReadyAndTimeoutAndEnforcesScope`, `TestScaleHTTPAndProjectionBenchmarks`, `TestBrowserAcceptance`.
