# Test report

## Critical fixes after 4f7cb86

[Reproduction commands and rationale](CORRECOES_CRITICAS.md) · [Corrected benchmark](PERFORMANCE_REPORT.md)

- Linux, Go 1.27.5, PostgreSQL 17.10. Build, vet and race-enabled shuffled tests passed across 15 packages. Coverage percentages below belong to an earlier run.
- TestBrowserAcceptance passed in 52.09 s with Python Playwright 1.62.0 and Chromium 143. The isolated fixture verified the private team search, invalid role state, agenda context, billing month, future month notice, modal and payment journeys, and the worker-backed transition from pending to BRL 150.00. No additional summary requests occurred over six seconds after readiness.
- With scripting disabled, the browser paged, searched for client 0140 and submitted both operations. PostgreSQL confirmed the annotated booking, two sales (one per path) and one payment for that client.
- TestScaleHTTPAndProjectionBenchmarks passed in 106.15 s. No production endpoints, external providers or commercial deployment were used. The 720 px viewport check covers layout reflow only. Real browser zoom, assistive technology and visual regression baseline approval remain open.

## Historical round 2 evidence

Executed against real disposable **PostgreSQL 17** (`postgres:17-alpine`) and real headless **Chromium** via Playwright `1.58.0` (dev/test only; zero Node runtime in production).

## 1. Automated Go Test Suite (`-race -count=1 -shuffle=on -coverpkg=./...`)

| Package | Result | Coverage (statements) |
| --- | --- | ---: |
| `estetica/cmd/web` | PASS | `48.3%` |
| `estetica/internal` | PASS | architectural guardrails |
| `estetica/internal/alerts` | PASS | `70.5%` |
| `estetica/internal/appointments` | PASS | `62.2%` |
| `estetica/internal/billing` | PASS | `70.0%` |
| `estetica/internal/campaigns` | PASS | `65.6%` |
| `estetica/internal/catalog` | PASS | `82.8%` |
| `estetica/internal/clients` | PASS | `78.0%` |
| `estetica/internal/dashboard` | PASS | `67.5%` |
| `estetica/internal/identity` | PASS | `61.2%` |
| `estetica/internal/messaging` | PASS | `37.9%` |
| `estetica/internal/platform/database` | PASS | `72.4%` |
| `estetica/internal/platform/fault` | PASS | `100.0%` |
| `estetica/internal/platform/pagination` | PASS | `89.5%` |
| `estetica/internal/platform/web` | PASS | `62.9%` |
| **Total (`go tool cover -func=coverage.out`)** | **PASS** | **`63.9%`** |

## 2. Concurrency Stress (`-race -count=10`)
- `internal/billing` (`TestConcurrent*`): **PASS** (`10/10` runs in `22.125s`).
  - **RED → GREEN evidence:** `TestConcurrentFullPaymentReplaySameKey` failed **9/10 runs** with `PAYMENT_EXCEEDS_BALANCE` before moving idempotency re-read post-`FOR UPDATE` lock; passed **10/10 runs** after the fix (Stage B `37b9876`).

## 3. Round 2 Key Tests & Guardrails
- `TestCampaignResumableMaterializationAfterInterruptionAnd10k` (`internal/campaigns`): verifies mid-run pause/resume via `last_client_id` (`0011`), `materialized_at` set only on completion (including `0` eligible), and `10,000` eligible clients.
- `TestTeamReferenceScreenFlows` (`internal/platform/web`): verifies `HX-Trigger-After-Swap`, `X-Error-Fragment: 1`, `aria-invalid="true"`, email preservation without echoing password, active filter preservation after role edit (`#team-filtered-count`), and last-owner protection (`409`).
- `TestClientComboboxLookup2000ClientsAndCrossClinicGuard` (`internal/platform/web`): verifies unique per-instance IDs (`appt-client-input`, `sale-client-input`), `data-fallback` vs `data-enhanced`, `data-lookup-meta`, lookup positions `1, 25, 100, 101, 500, 2000`, and cross-clinic guard (`409`).
- `TestStageDModalSheetAndOOBInteractions` (`internal/platform/web`): verifies role guards (`403`) on `/clients/new`, `/appointments/new`, `/sales/new`; out-of-filter client creation toast; client sheet edit + OOB `#clients-results`; agenda `data-duration` + `409` conflict preserving all fields + sheet transition OOB; billing sale modal + sheet partial payment issuing fresh 32-hex keys + OOB `#billing-summary`/`#sales-results`; alerts resolve updating `#nav-alert-badge` OOB.
- `TestDashboardSelfPollingStopsOnReadyAndTimeoutAndEnforcesScope` (`internal/platform/web`): verifies pending emits `hx-get` with `attempt+1` & `load delay:5s`; ready omits `hx-get`/`hx-trigger`/`data-poll`; `attempt=12` stops polling & reveals `Atualizar agora`; unauthenticated (`401`), non-admin (`403`), and admin without MFA (`403`) denied on summary endpoints.
- `TestFinancialFormsRequireIdempotencyKey` (`internal/architecture_test.go`): walks every HTML file under `platform/web/templates/` and ensures every financial POST form (`/sales`, `/payments`, `/adjustments`, `/consume`) includes `name="idempotency_key"`.

## 4. Real Browser Acceptance Suite — Playwright (`tests/browser/e2e.py`)
The original Docker SQL fixture has been retired. Use TestBrowserAcceptance above. Historical result follows.

Result: **PASS** (exit `0`, disposable DB `studio_e2e_accept`, `152` fictitious clients incl. `Cliente 0140` and long name)
- **Bug caught & fixed by Playwright:** After saving a form inside `#sheet-dialog` (client edit or billing payment), `dirtyDialogs` was not cleared so pressing `Escape` showed a spurious discard-changes prompt. Fixed via `clearDirtyDialog(dialog)` in `assets/js/dialog.js` and `assets/ui.js` (cleared only on `2xx` responses without `X-Error-Fragment: 1`). Re-run passed cleanly without workarounds.
- **Journeys verified with `expect(...)`:**
  - **Team:** 10× modal open/close cycles → `1` POST `/team` request; dirty `Escape` → `#confirm-dialog` cancel keeps open; invalid submit → `aria-invalid` focused, email preserved, password cleared, `#team-count` unchanged; valid create → modal hidden, exact count `1`, `#team-count +1`, opener refocused, persists after reload; active filter + role edit drops row coherently keeping total count.
  - **Combobox:** out-of-order delay (`A` slower than `B` → `B` wins); `ArrowDown+Enter` selects `Cliente 0140`; edit after selection fails `checkValidity()`; `Escape` closes listbox without closing modal; two independent comboboxes on `/_dev/components`.
  - **Clients & Agenda:** modal create while filter active shows out-of-filter toast; sheet edit updates & closes cleanly; `409` conflict keeps modal open preserving `notes`, `start_time`, and selected client.
  - **Billing unstable network:** simulated `500` on `POST /installments/*/payments` preserves the exact 32-hex `idempotency_key`; retry succeeds with zero duplicates, updated balance, and sheet closes cleanly on `Escape`.
  - **Dashboard polling:** pending `/dashboard` polls `/dashboard/summary`; once ready in DB, polling stops with **0** extra requests over the next `6s`.
  - **No-JS (`java_script_enabled=False`):** **completed** appointment booking via `/appointments/new` (`303` persisted) AND **completed** sale via `/sales/new` (`303` to `/sales/{id}` persisted).
  - **Responsive, theme & zoom:** zero horizontal overflow at `320×800`, `390×844`, `768×1024`, `1440×900`, dark mode persistence, and **720px reflow**.
- **Screenshots (fictitious data only):** `docs/screenshots/before/` and `docs/screenshots/after/`.

## 5. Static Checks, Build & Asset Budgets
- `go mod verify`: **PASS** (`all modules verified`)
- `go generate ./internal/platform/web`: **PASS**
- `go vet ./...`: **PASS**
- `go build -o NUL ./cmd/web`: **PASS**
- `ui.css` gzip: **`5,500 B` (`5.37 KiB`)** — budget `<= 20 KiB`
- Initial JS gzip total (`htmx.min.js`, `theme.js`, `ui.js`, `js/dialog.js`, `js/combobox.js`, `js/dashboard.js`): **`25,310 B` (`24.72 KiB`)** — budget `<= 30 KiB`
- `git diff --check`: **PASS**

## 6. Known Limitations / Out-of-Scope Items
- Real TLS certs, ARM64 VPS load testing, real Google OIDC callback, and real external SMTP/WhatsApp delivery are intentionally outside local scope.
- `internal/messaging` coverage (`37.9%`) omits real external SMTP failure modes beyond the loopback test.
- Screen-reader walkthrough (NVDA/VoiceOver) has not been executed manually yet.

## R01.1

[Implementação afeea3f](https://github.com/Messyas/saas-estetica/commit/afeea3fddc10958bcee76420a0f7441d06a4728c) · aceite local da visão geral. O escopo clínico usa a lista de acesso de demonstração. Não inclui perfis clínicos de produção.

- RED em TestClientsMonthlyTrackingHTTPAndRoleGating. Primeiro faltou o estado sem visita. Depois, o formulário de agendamento respondeu 200 sem a cliente selecionada.
- GREEN com PostgreSQL descartável. A primeira de 12 visitas futuras aparece mesmo fora das dez linhas de histórico. Há verificação de retorno pendente, visibilidade de parcela por papel, revogação, cadastro arquivado, outra clínica, HTML completo e fragmento. Nenhuma queixa é renderizada no resumo.
- TestCareBrowser passou em Chromium com Playwright e axe na ficha e no atendimento. Sem JS, a jornada abre a ficha em 390 px e segue para atendimento sem expor o relato no resumo.
- Comandos executados com sucesso no ambiente local, com TEST_DATABASE_URL e dependências de navegador configuradas.

```sh
go vet ./...
go test -tags nodynamic -race -count=1 -shuffle=on ./...
RUN_BROWSER=1 go test -tags nodynamic -count=1 -v -run 'TestCareBrowser|TestClientsMonthlyTrackingHTTPAndRoleGating' ./internal/platform/web
CGO_ENABLED=0 go build -tags nodynamic -o /tmp/profweb ./cmd/web
```

A consulta da próxima visita é independente do histórico. A consulta financeira só roda para perfis autorizados e aponta a primeira parcela vencida com saldo. Medir planos e consultas do conjunto ao separar as seções em R01.2. Os campos de perfil comercial continuam em especificação.

## R01.2

[Implementação 2aab07e](https://github.com/Messyas/saas-estetica/commit/2aab07e60e44f21f2272b95ad6d78a62acf8f6da) · [Mapa da ficha](MVP.md#central-da-cliente) · [Navegação por caso](CARE_LOCAL.md#navegação-por-caso)

- RED em TestClientsMonthlyTrackingHTTPAndRoleGating e TestCareJourney. O resumo incluía vendas e a anamnese incluía evoluções de outra seção.
- GREEN com PostgreSQL descartável. Testes de página e fragmento verificaram que o resumo exclui observações e edição, que o cadastro continua a exibi-las e que as seções financeiras recusam acesso sem permissão. TestLayoutContracts passou a montar explicitamente o cadastro. TestCareJourney verifica acesso por caso, leitura restrita de documentos e fotos e URL salva após revogação.
- Playwright e Chromium passaram em TestBrowserAcceptance e TestCareBrowser. Exercitados edição em gaveta, cancelamento da troca com texto pendente, teclado, recarga, voltar, celular, HTML sem JS, galeria e assinatura de demonstração. Verificações automáticas com axe nos estados capturados. Sem validação manual em tablet físico ou leitor de tela.
- CSS inicial 9.542 bytes e JS inicial 28.852 bytes, gzip Go em nível máximo por arquivo, inventário do teste de escala. Não foi repetido o benchmark de latência. Histórico de agendamentos, vendas e pacotes limitado aos dez registros recentes em cada seção. Linha do tempo unificada ainda pendente.

Comandos aprovados com o ambiente de testes configurado e bancos descartáveis separados para suites simultâneas.

```sh
go vet ./...
go test -tags nodynamic -race -count=1 -shuffle=on ./...
RUN_BROWSER=1 go test -tags nodynamic -count=1 -timeout=5m -v ./internal/platform/web -run '^(TestBrowserAcceptance|TestCareBrowser)$'
CGO_ENABLED=0 go build -tags nodynamic -o /tmp/secweb ./cmd/web
```

## R01.3

[Implementação 409df67](https://github.com/Messyas/saas-estetica/commit/409df67cfed11c04c96ec16de40d3741e14b6c39) · [Resultados de desempenho](PERFORMANCE_REPORT.md#r013).

- RED em TestClientTimeline. A rota rejeitou a seção desconhecida com 400. Na primeira implementação, filtrar uma única origem gerou 503 pelo uso duplicado de ORDER BY e LIMIT. O ramo único agora usa a própria ordenação.
- GREEN com TestClientTimeline e TestTimelineScale. Cobertura de empates, autoria ausente, fuso, visita, venda, baixa, devolução, reembolso e consumo. Testadas páginas de ida e volta, escopo de conta e cliente, troca de direção e filtro, outra clínica, retirada do papel financeiro e tamanho do HTML. Os testes excluem notas e motivos privados.
- TestBrowserAcceptance verificou a gaveta com filtro de clientes preservado, cadastro criado, filtro vazio e retorno à edição. TestCareBrowser verificou navegação, voltar, captura com axe e paginação em 390 px sem JS. Sem teste manual em dispositivo físico.
- Passaram os comandos abaixo com PostgreSQL descartável, Playwright, Chromium, axe e Sass configurados. Testes dependentes de infraestrutura usam as variáveis documentadas no projeto. O ensaio de escala específico da linha do tempo está incluído na suíte local.

```sh
go generate ./internal/platform/web
go vet ./...
go test -tags nodynamic -race -count=1 -shuffle=on ./...
go test -tags nodynamic -count=1 -v -run '^TestTimelineScale$' ./internal/clients
RUN_BROWSER=1 go test -tags nodynamic -count=1 -timeout=5m -v ./internal/platform/web -run '^(TestBrowserAcceptance|TestCareBrowser)$'
CGO_ENABLED=0 go build -tags nodynamic -trimpath -o /tmp/tlweb ./cmd/web
```

## Visitas e saldos

20/12/2026 · [Código e testes](https://github.com/Messyas/saas-estetica/commit/4b57e8068bdfac683ee02ca470986df90be54005) · Go 1.27.5, PostgreSQL 17 descartável, Chromium e dados fictícios.

| ID | Resultado local | Evidência e limites |
|---|---|---|
| R01.4 | PASS | TestClientsMonthlyTrackingHTTPAndRoleGating, TestOverviewLocalMonthAndReturn e TestBillingHTTPFlowsRoleAndClinicIsolation. O resumo autorizado usa uma consulta financeira. Cobre troca de mês em Manaus, devolução com reembolso, vencido, saldo zero, revogação e resposta HTMX para operação sem permissão financeira. |
| R02.3 e R03.1 | PASS | TestCaseVisitProgress exercita abertura contextual, vínculo, reenvio e recusa de outra cliente, reserva cancelada ou anterior à chegada. Também valida lote, validade e referência à visita na evolução. Ver [roteiro](CARE_LOCAL.md). |
| R02.4 | PASS | TestCareJourney disputa a versão do plano. TestCaseVisitProgress verifica proposta preservada no 409, bloqueio de UPDATE, motivo obrigatório e repetição sem duplicação. TestCareBrowser registra adendo em largura de 390 px. A evolução é final ao salvar. Rascunhos não fazem parte deste resultado. |
| R02.6 | PASS | TestCaseVisitProgress verifica a mudança de uma para duas visitas concluídas, meta de três e satisfação sem exibir o texto da nota na anamnese. TestCareBrowser salva frequência e data previstas. Não cria agenda automática. |
| R03.3 | PARTIAL | TestPackageVisitGuard reproduziu dois débitos simultâneos com chaves distintas e vínculos inválidos. Após a correção apenas um débito passa. Falta a escolha integrada de encerramento e a prova de concorrência entre alternativas. |
| R03.4 | PASS | TestMandatoryPackageAccountingExample valida venda de R$ 600, entradas de R$ 200 em cada mês e consumo em abril. A ficha mostra quatro sessões, R$ 200 em aberto e zero em compras de abril até a venda de R$ 50. |

O teste de volume gerou 5.000 vendas antigas e uma atual. Média local de 5,60 ms em 20 chamadas de Overview após aquecimento, sem detector de corrida. É uma medição da consulta com leitura do resultado. Não mede latência HTTP, percentis de produção ou carga simultânea.

A suíte com detector de corrida passou nos 16 pacotes. Os dois testes de navegador passaram, com 18 verificações automatizadas do axe nos estados percorridos. A cobertura inclui caminhos HTML sem JavaScript, plano, histórico, adendo e assinatura simulada. A bateria automatizada não substitui uma auditoria manual de acessibilidade. Nenhum deploy ou envio externo foi executado.

```sh
go vet ./...
go test -tags nodynamic -race -count=1 -shuffle=on ./...
go test -tags nodynamic -count=1 -v -run 'TestOverviewLocalMonthAndReturn|TestClientsMonthlyTrackingHTTPAndRoleGating' ./internal/billing ./internal/platform/web
RUN_BROWSER=1 go test -tags nodynamic -count=1 -timeout=6m -v ./internal/platform/web -run '^(TestBrowserAcceptance|TestCareBrowser)$'
CGO_ENABLED=0 go build -tags nodynamic -trimpath -o /tmp/studio ./cmd/web
```

## R02.1

20/12/2026 · [Código e testes](https://github.com/Messyas/saas-estetica/commit/c3d92f66da6911544b91ba824b9d65b0d183edd6) · Go 1.27.5, PostgreSQL 17 descartável, dados sintéticos.

- Antes da implementação, a rota de questionários retornou 422. Depois, TestQuestionnaireVersions confirmou duas versões no mesmo caso, alteração de nome no catálogo, escape do relato, restrição por cliente, reserva sem vínculo, detalhe obrigatório, campo inativo e opção extra. A tentativa de apagar respostas ou alterar uma versão gravada falhou no banco.
- Dois envios concorrentes com chaves distintas resultaram em um 303 e um 409. Repetir a chave com o mesmo conteúdo manteve o resultado original. A leitura de seis respostas retornou cinco na primeira página e uma na segunda. O cursor foi rejeitado no prontuário. A revogação de acesso bloqueou o histórico. TestCareJourney cobriu outra clínica, caso sem atribuição e escrita por pessoa com leitura.
- A navegação pelo navegador reproduziu perda dos parâmetros da reserva ao entrar na seção por link. Os parâmetros de leitura e reserva agora são renderizados separadamente. TestQuestionnaireVersions verifica o endereço e a reapresentação do formulário 422. TestCareBrowser cobre o caminho real pela interface.
- O baseline e a suíte com detector de corrida passaram nos 16 pacotes. A análise estática e a compilação sem CGO passaram. A implantação e o tratamento de dados reais continuam fora desta etapa. A seleção por procedimento usa versões provisionadas no banco. A versão inicial é comum aos serviços sem variante.

```sh
go test -tags nodynamic -count=1 ./...
go vet ./...
go test -tags nodynamic -race -count=1 -shuffle=on ./...
CGO_ENABLED=0 go build -tags nodynamic -trimpath -o /tmp/studio ./cmd/web
RUN_BROWSER=1 go test -tags nodynamic -count=1 -timeout=6m -v ./internal/platform/web -run '^(TestBrowserAcceptance|TestCareBrowser)$'
```

TestBrowserAcceptance e TestCareBrowser passaram em Chromium, com 19 verificações do axe. A 390 px a jornada de questionários funcionou com JavaScript e em HTML puro. O contador caiu de seis para cinco ao apagar um detalhe obrigatório. O teste com JavaScript também cobriu a reativação do detalhe anterior. Verificações automáticas cobrem apenas os estados percorridos.

## R02.2

20/12/2026 · [Código, migração e testes](https://github.com/Messyas/saas-estetica/commit/aba8c3bc4bdba2e534ae3219f3e93532e3fb5133) · Go 1.27.5, PostgreSQL 17.12 descartável e Chromium. Apenas dados fictícios.

- TestPrivateIntakeDraft confirmou duas queixas e dois tratamentos, isolamento por clínica e autora, nova sessão, modo de leitura, falha de finalização sem perder a versão salva, ausência de casos antes da conclusão e reenvio sem duplicação. Duas escritas concorrentes produziram um 303 e um 409. A revisão mostra o envio recusado e os dados atuais. Dor zero permaneceu diferente de ausência.
- TestDraftVisitLifecycle confirmou isolamento entre atendimento avulso e duas reservas, recusa de data impossível, reserva cancelada e cliente divergente, descarte com repetição, revisão antiga após recriação, arquivamento e revogação.
- TestCareBrowser detectou campos duplicados durante a integração da alternativa HTML. A correção evita elementos noscript aninhados. O teste final verificou retomada após recarregar com duas queixas e tratamentos, precisão aproximada, dor zero, salvamento incompleto sem JavaScript a 390 px e conclusão posterior.
- Baseline e suíte com detector de corrida passaram nos 16 pacotes. Análise estática e compilação sem CGO passaram. TestBrowserAcceptance e TestCareBrowser passaram com 20 verificações do axe nos estados percorridos. Sem validação de produção, operação offline ou expurgo por prazo. Consulte [o roteiro e as limitações](CARE_LOCAL.md).

```sh
go test -tags nodynamic -count=1 ./...
go vet ./...
go test -tags nodynamic -race -count=1 -shuffle=on ./...
CGO_ENABLED=0 go build -tags nodynamic -trimpath -o /tmp/studio ./cmd/web
RUN_BROWSER=1 go test -tags nodynamic -count=1 -timeout=6m -v ./internal/platform/web -run '^(TestBrowserAcceptance|TestCareBrowser)$'
```

## Estrutura visual do painel

21/12/2026 · Base `0677abc`. Go 1.27.5, Dart Sass 2.2.0, Chromium e PostgreSQL 17 descartável, com dados sintéticos.

- No RED, `TestWorkspaceShell` falhou nos painéis da clínica e da plataforma pela ausência da área de rolagem focável e dos contornos SVG normalizados. O teste passou após a alteração do layout.
- `TestBrowserAcceptance` verificou rolagem interna com cabeçalho fixo a 360, 768 e 1440 px, animação no hover e no foco, movimento reduzido, menu recolhido após Voltar e F5, navegação HTMX no celular e rolagem do documento no modo HTML. `TestDenseCalendar` e `TestCareBrowser` também passaram. A rodada com detector de corrida executou 24 verificações do axe nos estados percorridos.
- A suíte normal e a suíte com detector de corrida passaram nos 16 pacotes. Os dois benchmarks de escala passaram na rodada normal e ficaram desativados na rodada com detector de corrida. O benchmark HTTP mediu 9,79 KiB de CSS e 28,53 KiB de JavaScript inicial em gzip. `go vet ./...`, `go mod verify` e `go build ./...` passaram.

## Atualização parcial e estado da interface

21/12/2026 · No teste de navegador, a alteração do mês em Clientes reescrevia atributos da barra lateral e do tema sem mudança de estado. A verificação falhou antes da correção e passou após limitar a sincronização da barra à substituição do shell e evitar a reaplicação do tema. A execução corrigida incluiu desaceleração de CPU de 4× durante essa interação. A jornada completa, a suíte Go com detector de corrida e `go vet ./...` passaram. A verificação conta mutações observadas e não mede o tempo de layout ou LCP.

## Ações de cadastro em Clientes e na Agenda

- CL-01 e LAZY-01. O teste `TestClientActionsAreDiscoverable` detectou a falta de ações diretas na lista, na ficha e no detalhe do horário. `TestClientsPaginationSearchLazyAndAuthzHTTP` detectou eventos de auditoria duplicados no reenvio de arquivamento. As ações agora carregam os dados de edição sob demanda, exigem confirmação para arquivar e registram cada mudança de situação uma vez.
- O percurso focado em Chromium verificou 360, 768 e 1440 px, foco e Escape, dados inválidos preservados, edição na lista da Agenda, arquivamento e restauração na semana, F5, Voltar e gravações com JavaScript desligado. As reservas de teste ficaram acessíveis após arquivar. O filtro de situação foi movido para a barra principal para facilitar a restauração.
- `TestBrowserAcceptance`, `go test -race -count=1 -shuffle=on ./...` com PostgreSQL descartável, `go vet ./...` e `git diff --check` passaram.
- Sem migrações ou novas dependências. A edição de cadastro usa o mesmo conjunto de campos da criação.

## Navegação, diálogos e busca assistida

- No Chromium, a verificação inicial identificou saída abrupta da gaveta, foco fora do menu ao usar Shift+Tab e resultados da busca sobre outros controles. O percurso corrigido verificou toque e teclado, retorno de foco, hover, movimento reduzido e formulários sem rolagem horizontal em 360, 768 e 1440 px.
- A busca de clientes permanece paginada no servidor. Os resultados aparecem abaixo do campo e o Escape invalida a requisição em andamento para evitar reabertura da lista.
- Os assets iniciais da Agenda pesaram 10,25 KiB de CSS e 28,86 KiB de JavaScript em gzip, dentro dos limites de 20 e 30 KiB. A medição comprime cada arquivo separadamente. Sem novas dependências.

## Paleta verde-lima

- O teste de navegador detectou a cor primária vermelha antes da troca. A verificação final confirmou a cor e os pares de contraste de texto, controles, foco e estados nos temas claro e escuro.
- O login, a Agenda e o diálogo de agendamento foram verificados em Chromium a 360, 768 e 1440 px. O dashboard foi conferido no Chrome com a paleta nova aplicada.

## Revisão do painel com Impeccable

- Varredura renderizada no painel da clínica em desktop claro e celular escuro. As correções incluem contornos de calendário e tabelas, hierarquia dos indicadores, contraste dos textos de busca e navegação por subseções. O aviso sobre a grade da Agenda corresponde às linhas usadas para ler os horários.
- Verificação de mês, data, horário e navegação do Catálogo em Chromium a 360, 768 e 1440 px. Os seletores de data e horário mantêm os campos HTML como alternativa e o menu de opções conserva o comportamento nativo fora de navegadores com `::picker(select)`.
- Medição gzip da Agenda com 11,19 KiB de CSS e 29,37 KiB de JavaScript inicial. O seletor temporal adiciona cerca de 2,31 KiB no primeiro uso.

## Edição e arquivamento do Catálogo

- CAT-01. O teste HTTP falhou inicialmente com 404 no formulário de edição. Com a implementação, verificou edição de profissionais e itens, erros com valores preservados, papéis, isolamento entre clínicas, arquivamento repetido com um evento de auditoria por mudança e restauração.
- A jornada Chromium confirmou edição, cancelamento, exclusão da lista de ativos e restauração nas duas listas a 360 px. A conferência final verificou os botões a 360, 768 e 1440 px, a confirmação também sem JavaScript e o alinhamento da faixa cinza no desktop.
- `TestBrowserAcceptance`, `go test -race -count=1 -shuffle=on ./...` em banco descartável, `go vet ./...` e `git diff --check` passaram. Sem migrações ou dependências novas.

## Cartões de Clientes e seletores

- O teste de listagem falhou com a tabela antiga. Os cartões mantêm 25 registros na primeira página e deixam as ações fora dos detalhes expansíveis.
- O teste em Chromium abriu o seletor pelo próprio campo de mês em Clientes, Financeiro e Dashboard, e pelo de data na Agenda. Verificou teclado e largura em 360, 768 e 1440 px, além dos cartões e do campo nativo sem JavaScript.

## Regras de notificação

- O teste HTTP detectou a rota de edição ausente. Com a implementação, verificou preenchimento, salvamento sem JavaScript, dados inválidos, bloqueio entre clínicas, bloqueio para o papel financeiro e desativação repetida. Editar uma regra inativa preserva esse estado.
- A jornada Chromium a 360 px confirmou edição, desativação e reativação direto na lista. Desativar uma regra preserva a fila já existente.

## Ações na lista de Campanhas

- O teste HTTP falhou inicialmente porque o formulário de edição retornava 405. A cobertura verifica a edição, o retorno ao ano selecionado, o recálculo das ocorrências de um rascunho, a confirmação de descarte, a repetição do envio, o isolamento entre clínicas e a recusa de descarte para uma campanha ativa.

## Edição de agendamentos

- AG-01 e AG-02. O teste HTTP detectou o 404 do editor ausente. A cobertura verifica a ação na lista, pré-preenchimento, troca de serviço e observação, duração reservada, erro com observação preservada, retorno aos filtros, bloqueio entre clínicas e para o papel financeiro, bloqueio após finalização e um único registro de auditoria por alteração repetida.
- Chromium confirmou abertura por teclado, retorno de foco e reflow a 360, 768 e 1440 px. No cartão diário a 360 px, confirmou edição, persistência após recarregar e retorno com Voltar. O formulário em página inteira também salvou sem JavaScript.
- `go test -race -count=1 -shuffle=on ./...` em banco descartável, `go vet ./...` e `git diff --check` passaram. CSS inicial de 11,55 KiB em gzip. Sem migrações ou dependências novas.
