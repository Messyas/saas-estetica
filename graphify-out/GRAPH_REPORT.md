# Graph Report - saas-estetica  (2026-12-20)

## Corpus Check
- 225 files · ~182,993 words
- Verdict: corpus is large enough that graph structure adds value.

## Summary
- 1545 nodes · 5374 edges · 88 communities (63 shown, 25 thin omitted)
- Extraction: 87% EXTRACTED · 13% INFERRED · 0% AMBIGUOUS · INFERRED: 711 edges (avg confidence: 0.85)
- Token cost: 0 input · 0 output

## Community Hubs (Navigation)
- codes.go / main.go
- app / net/http.ResponseWriter
- htmx.min.js / te()
- view / billing/model.go
- context.Context / time.Time
- testing.T / webReq()
- database/sql.DB / NewStore()
- environment / web
- Store / Roles
- Template: account / Main Region: #agenda (.works
- Codec / .TrackMonth()
- Tx / checkCode()
- Store / Store
- RenderTemplate() / Input
- ReconcileAdmin() / ReconcileClinic()
- countingConn / .ExecContext()
- Layout: Root HTML Document / internal/platform/web/templa
- docs/TESTING.md (Testing & R / README.md (Estudio Base Appl
- Template: navigation / Template: topbar
- DESIGN_SYSTEM.md — Design Sy / TABLES.md — Tables, Paginati
- .Send() / OutgoingEmail
- Store / .Get()
- ADM-01 — Global Platform Adm / Dashboard Projection Tables
- Mapa do projeto (ESTRUTURA.m / Template: campaigns
- internal/platform / internal/platform/web (Route
- Template: agenda / Template: alerts
- TestDependencyBoundaries (AS / internal/platform/web (HTTP
- docs/IMPLEMENTATION.md (Engi / Observability Endpoints (/he
- openTestSchema() / issueTestSession()
- Multi-Tenant Logical Data Mo / Dashboard Authorization & In
- AGENTS.md (Agent Instruction / MVP Execution Contract
- docs/ARCHITECTURE.md / Go Modular Monolith Architec
- PERF-01 — Read Optimization  / HTMX Navigation & Partial Sw
- architecture_test.go / TestDependencyBoundaries()
- scrape_configs / prometheus.yml
- Store / billingFixture
- IAM-01 — Identity & Authenti / Argon2id Password Hashing &
- CL-02 — Monthly Client Track / FIN-02 — Receivables, Partia
- .CreateItem() / ValidateItem()
- Inline Theme & Schedule Filt / Crimson Solid Light/Dark Pal
- theme.js / filterRows()
- SendError / SendErrorKind
- shadcn/ui & shadcn-templ Pin / P1 Core Component Contracts
- CA-02 — Campaign Execution & / CA-01 — Annual Campaign Plan
- privateDriverError / .Error()
- recorder / .Write()
- Cloudflare Tunnel & R2 Backu / Oracle Linux ARM64 & systemd
- Typed Fault Codes & Contextu / Privacy-Safe Structured JSON
- Post-Quantum Hybrid TLS 1.3
- Local Implemented Components
- DEPLOY.md — Manual Oracle AR
- WCAG 2.2 AA Accessibility &
- Single #shell Layout & Break
- ERROR_HANDLING.md — Error Ha
- English Application Routes C
- Demo HTML Generation (docs/a
- AL-01 — Alert Center & Monit
- MVP.md — Functional Specific
- estetica
- Community 59
- Community 60
- Community 61
- Community 62
- Community 63
- Community 64
- Community 65
- Community 66
- Community 68
- Community 69
- Community 70
- Community 71
- Community 72
- Community 73
- Community 74
- Community 75
- Community 77
- Community 78
- Community 79
- Community 80
- Community 81
- Community 82
- Community 83
- Community 85
- Community 86
- Community 87

## God Nodes (most connected - your core abstractions)
1. `app` - 126 edges
2. `New()` - 84 edges
3. `view` - 62 edges
4. `render()` - 36 edges
5. `renderFragment()` - 34 edges
6. `Store` - 30 edges
7. `te()` - 28 edges
8. `Container: #shell (.shell / .shell--auth)` - 28 edges
9. `Migrate()` - 28 edges
10. `Tx` - 27 edges

## Surprising Connections (you probably didn't know these)
- `Fixed MVP Stack (Go 1.27.5, PostgreSQL, HTMX 2.0.8, Sass)` --semantically_similar_to--> `MVP Stack Contract (Go net/http, html/template, HTMX 2.x, SCSS, PostgreSQL)`  [INFERRED] [semantically similar]
  docs/IMPLEMENTATION.md → AGENTS.md
- `internal/identity` --conceptually_related_to--> `Template: account`  [INFERRED]
  docs/ESTRUTURA.md → internal/platform/web/templates/pages/account.html
- `Transactional Dirty Queue & Refresh State` --semantically_similar_to--> `In-Process Background Worker & Outbox`  [INFERRED] [semantically similar]
  docs/DASHBOARDS.md → docs/IMPLEMENTATION.md
- `internal/appointments (AG-01/AG-02)` --conceptually_related_to--> `Template: agenda`  [INFERRED]
  docs/ESTRUTURA.md → internal/platform/web/templates/pages/agenda.html
- `Wireframe & #shell HTMX Navigation Contract` --conceptually_related_to--> `Layout: Root HTML Document`  [EXTRACTED]
  docs/ESTRUTURA.md → internal/platform/web/templates/layout.html

## Import Cycles
- 2-file cycle: `internal/appointments/notifications_test.go -> internal/clients/tracking_test.go -> internal/appointments/notifications_test.go`
- 2-file cycle: `internal/appointments/notifications_test.go -> internal/messaging/outbox_test.go -> internal/appointments/notifications_test.go`
- 2-file cycle: `internal/appointments/appointments_test.go -> internal/clients/tracking_test.go -> internal/appointments/appointments_test.go`
- 2-file cycle: `internal/dashboard/benchmark_test.go -> internal/dashboard/dashboard_full_test.go -> internal/dashboard/benchmark_test.go`
- 3-file cycle: `internal/appointments/appointments_test.go -> internal/clients/tracking_test.go -> internal/appointments/notifications_test.go -> internal/appointments/appointments_test.go`
- 3-file cycle: `internal/appointments/notifications_test.go -> internal/messaging/outbox_test.go -> internal/clients/tracking_test.go -> internal/appointments/notifications_test.go`
- 3-file cycle: `internal/appointments/notifications_test.go -> internal/messaging/template.go -> internal/clients/tracking_test.go -> internal/appointments/notifications_test.go`
- 4-file cycle: `internal/appointments/appointments_test.go -> internal/clients/tracking_test.go -> internal/appointments/notifications_test.go -> internal/messaging/outbox_test.go -> internal/appointments/appointments_test.go`
- 4-file cycle: `internal/alerts/alerts_test.go -> internal/clients/tracking_test.go -> internal/appointments/notifications_test.go -> internal/messaging/outbox.go -> internal/alerts/alerts_test.go`
- 4-file cycle: `internal/alerts/alerts_test.go -> internal/clients/tracking_test.go -> internal/appointments/notifications_test.go -> internal/messaging/outbox_test.go -> internal/alerts/alerts_test.go`
- 4-file cycle: `internal/appointments/notifications_test.go -> internal/messaging/outbox_test.go -> internal/messaging/template.go -> internal/clients/tracking_test.go -> internal/appointments/notifications_test.go`
- 5-file cycle: `internal/alerts/alerts_test.go -> internal/clients/tracking_test.go -> internal/appointments/notifications_test.go -> internal/messaging/outbox_test.go -> internal/messaging/outbox.go -> internal/alerts/alerts_test.go`

## Hyperedges (group relationships)
- **Authentication & Account Access Flow** — internal_platform_web_templates_pages_access_login, internal_platform_web_templates_pages_access_recover, internal_platform_web_templates_pages_access_link_google, internal_platform_web_templates_pages_access_challenge, internal_platform_web_templates_pages_access_setup, internal_platform_web_templates_pages_access_backup [EXTRACTED 1.00]
- **R01 Client Central Specification, Timeline & Evidence** — docs_mvp_clients_tracking, docs_roadmap_r01_client_central, docs_prompt_continuacao_doc, docs_tables_client_timeline, docs_test_report_r01_evidence, docs_performance_report_timeline_scale [EXTRACTED 1.00]
- **Incremental Dashboard Read-Model Pipeline** — docs_dashboards_dirty_queue, docs_dashboards_projection_tables, docs_dashboards_dash_01, docs_dashboards_adm_01, docs_dashboards_reconciliation [EXTRACTED 1.00]
- **CARE Clinical Module Specification, Implementation, Media, and Governance** — docs_atendimento_doc, docs_care_engineering_doc, docs_care_governance_doc, docs_care_local_doc, docs_care_media_doc [EXTRACTED 1.00]
- **UI Design System, Component Catalog, Structure, and HTMX Maintenance Contract** — docs_design_system_doc, docs_componentes_doc, docs_estrutura_doc, docs_correcoes_criticas_doc, docs_architecture_decisions_adr004 [EXTRACTED 1.00]
- **Clinical Care, Media Gallery & Document Signing Flow** — internal_platform_web_templates_pages_care_page, internal_platform_web_templates_fragments_care_partials, internal_platform_web_templates_concept_clinical_care_domain [EXTRACTED 1.00]
- **HTMX Modal/Sheet Detail & OOB List Refresh Pattern** — internal_platform_web_templates_htmx_modal_dialog, internal_platform_web_templates_htmx_sheet_dialog, internal_platform_web_templates_fragments_agenda_fragments_results, internal_platform_web_templates_fragments_billing_fragments_workspace, internal_platform_web_templates_fragments_client_fragments_results, internal_platform_web_templates_fragments_team_fragments_table [EXTRACTED 1.00]
- **MVP Quality, Financial Integrity & Scale Verification** — docs_mvp_doc, docs_implementation_doc, docs_testing_acceptance_matrix, docs_test_report_concurrency_stress, docs_performance_report_scale_benchmark, docs_refactoring_status_round2 [EXTRACTED 1.00]
- **Shared Auth Form Field Components** — internal_platform_web_templates_components_fields_email, internal_platform_web_templates_components_fields_credentials, internal_platform_web_templates_components_fields_otp, internal_platform_web_templates_components_fields_password_pair, internal_platform_web_templates_components_fields_feedback [EXTRACTED 1.00]
- **UI Redesign Round 3 & Fluid Interaction Architecture** — docs_interacoes_doc, docs_ui_engineering_component_library, docs_ui_reference_map_design_system, docs_ui_reference_map_visual_agenda, docs_visual_audit_proposal_synthesis, docs_ui_acceptance_dense_calendar [EXTRACTED 1.00]
- **Server-Driven Accessible UI Stack** — agents_mvp_contract, docs_guia_htmx_navigation, docs_tables_table_01, docs_tables_page_01, docs_tables_lazy_01 [INFERRED 0.85]
- **Privacy and Clinical-to-Marketing Isolation Boundary** — docs_client_profile_preferences, docs_care_governance_marketing_boundary, docs_care_governance_regulatory_map, docs_atendimento_case_collaboration [INFERRED 0.95]

## Communities (88 total, 25 thin omitted)

### Community 0 - "codes.go / main.go"
Cohesion: 0.09
Nodes (4): photoJob, eventSource, Filter, PlatformRoles

### Community 1 - "app / net/http.ResponseWriter"
Cohesion: 0.08
Nodes (103): a(), Ae(), an(), at(), B(), be(), bn(), bt() (+95 more)

### Community 2 - "htmx.min.js / te()"
Cohesion: 0.07
Nodes (38): Access, Actor, Asset, Card, Command, Decision, Document, Entry (+30 more)

### Community 3 - "view / billing/model.go"
Cohesion: 0.13
Nodes (7): AccountSummary, cursorKey(), New(), parseCampaignForm(), parsePollAttempt(), Metrics(), app

### Community 4 - "context.Context / time.Time"
Cohesion: 0.05
Nodes (49): TestStartWorkerGracefulShutdown(), TestBookValidationCollisionsAndIdempotency(), TestCanTransition(), TestConcurrentBooking(), TestTransitionsAndReschedule(), CanTransition(), openBillingFixture(), TestBillingCursorPaginationAndIsolation() (+41 more)

### Community 5 - "testing.T / webReq()"
Cohesion: 0.05
Nodes (40): condition, environment, healthcheck, image, logging, volumes, db, APP_ENV (+32 more)

### Community 6 - "database/sql.DB / NewStore()"
Cohesion: 0.07
Nodes (12): configureDashboardPoll(), freshnessLabel(), AppointmentFormView, AppointmentView, clientSection, EventRow, SaleFormView, timelineRow (+4 more)

### Community 7 - "environment / web"
Cohesion: 0.11
Nodes (9): compare(), run(), capture(), check_a11y_and_overflow(), check_axe(), main(), run_suite(), audit_page() (+1 more)

### Community 8 - "Store / Roles"
Cohesion: 0.10
Nodes (34): internal/appointments (AG-01/AG-02), Template: credentials, CSS Class: .field, CSS Class: .notice, Template: email, Template: feedback, Template: otp, Template: password-pair (+26 more)

### Community 9 - "Template: account / Main Region: #agenda (.works"
Cohesion: 0.09
Nodes (7): ClinicMembership, Member, Roles, Store, ParseRoles(), recordAudit(), TestParseRoles()

### Community 10 - "Codec / .TrackMonth()"
Cohesion: 0.16
Nodes (8): parseLocalRange(), readAgendaFilterPost(), parseClientFiltersFromPostForm(), parseClientForm(), roleScope(), publicMessage(), renderFragment(), setHXTriggerAfterSwap()

### Community 11 - "Tx / checkCode()"
Cohesion: 0.09
Nodes (25): TrackingPage, TrackingRow, loadLocation(), loadClinicLocation(), rowNames(), TestTrackMonthMatrixAndCrossFilters(), assignOverlapLanes(), buildDayTimeline() (+17 more)

### Community 12 - "Store / Store"
Cohesion: 0.13
Nodes (17): TimelineEvent, TimelinePage, TimelineRequest, AdminClinicPage, AdminClinicRow, TestTimelineScale(), timelineSQL(), ListAdminClinics() (+9 more)

### Community 13 - "RenderTemplate() / Input"
Cohesion: 0.13
Nodes (12): Campaign, EligibleClient, eligibleQuery, Occurrence, Results, Store, Task, TaskPage (+4 more)

### Community 14 - "ReconcileAdmin() / ReconcileClinic()"
Cohesion: 0.10
Nodes (17): TestValidateAndRenderTemplate(), CancelAppointmentOutboxTx(), defaultAppointmentMessage(), EnqueueAppointmentTriggerTx(), loadOutboxLocation(), RenderTemplate(), ValidateTemplate(), AppointmentNotification (+9 more)

### Community 15 - "countingConn / .ExecContext()"
Cohesion: 0.11
Nodes (24): AGENTS.md (Instruções para agentes), Production Refactoring Guardrails (AEAD cursors, idempotency_key, worker_cursors, client-combobox, asset budgets), TDD and Identity Policy (Red/Green/Refactor, go test -race -shuffle=on, TEST_DATABASE_URL), ADR-001: Opaque AES-256-GCM Pagination Cursors, ADR-002: End-to-End Financial Idempotency with request_hash, ADR-003: Fair Persistent Multi-Clinic Worker & Campaign Materialization, ADR-004: Native <dialog> Overlays + Minimal Vanilla JS (ui.js), ADR-005: Grouped CTEs for Monthly Client Tracking (TrackMonth) (+16 more)

### Community 16 - "Layout: Root HTML Document / internal/platform/web/templa"
Cohesion: 0.22
Nodes (22): apptFixture, trackingFixture, TestCLIProvisioning(), TestAlertsDedupSnoozeAutoResolveAndIsolation(), openApptFixture(), TestAppointmentNotificationHooksAndRollback(), NewStore(), NewStore() (+14 more)

### Community 17 - "docs/TESTING.md (Testing & R / README.md (Estudio Base Appl"
Cohesion: 0.09
Nodes (4): Tx, rollback(), checkCode(), vault()

### Community 18 - "Template: navigation / Template: topbar"
Cohesion: 0.11
Nodes (18): Alert, Filter, Page, UpsertInput, Appointment, BookInput, Event, Detail (+10 more)

### Community 19 - "DESIGN_SYSTEM.md — Design Sy / TABLES.md — Tables, Paginati"
Cohesion: 0.15
Nodes (8): validateTemplateInput(), NotificationRule, OutboxJob, Store, Template, TemplateInput, noopSender, unconfiguredSender

### Community 20 - ".Send() / OutgoingEmail"
Cohesion: 0.12
Nodes (24): define client-combobox / client-picker-search, define brand / navigation / mobile-nav / admin-navigation / topbar, Domain: Clinical Care, Gallery & Document Signing, define appointment-create-form / appointment-new-page (POST /appointments), define sale-create-form / sale-new-page (POST /sales), define care-media / care-team / care-documents / signing / care-gallery-page, define client-create-form / client-new-page (POST /clients), define combobox-options (+16 more)

### Community 21 - "Store / .Get()"
Cohesion: 0.17
Nodes (13): apptCounts, billingCounts, dirtyJob, Worker, TestDirtyQueueRollbackAndGeneration(), TestWorkerComputesProjectionsAndGuardsStaleGeneration(), LoadLocation(), MarkClinicAppointmentBucketsTx() (+5 more)

### Community 22 - "ADM-01 — Global Platform Adm / Dashboard Projection Tables "
Cohesion: 0.13
Nodes (6): Store, hashPackageUseRequest(), hashPaymentRequest(), hashReturnRequest(), hashSaleRequest(), isIdempotencyConstraint()

### Community 23 - "Mapa do projeto (ESTRUTURA.m / Template: campaigns"
Cohesion: 0.16
Nodes (11): Store, configuredSender(), processClinicBatch(), runWorkerTick(), startWorker(), TestConfiguredSenderLocalFallbackAndLoopback(), TestWorkerFairMultiClinicBatching500Clinics(), TestWorkerFairMultiClinicSizesAndWrap() (+3 more)

### Community 24 - "internal/platform / internal/platform/web (Route"
Cohesion: 0.17
Nodes (20): Private Before/During/After Media Gallery (CARE-06), CARE-01 to CARE-10 Clinical Record Specification, Case-Scoped Collaboration and Access Matrix (CARE-05), ATENDIMENTO.md (Atendimento, anamnese e prontuário), CARE_GOVERNANCE.md (Documentos, proteção de dados e fronteira fiscal), Future Fiscal Adapter Boundary (NFS-e / IBS / CBS, No Clinical Fields), Clinical-to-Marketing Vocabulary Separation (CARE-08), Brazilian Regulatory Applicability Map (Lei 13.643/2018, Anvisa, RDC 63/2011, LGPD, Lei 13.787/2018, Lei 14.063/2020, NFS-e) (+12 more)

### Community 25 - "Template: agenda / Template: alerts"
Cohesion: 0.32
Nodes (12): Code, Derive(), Digest(), Normalize(), ValidPassword(), New(), token(), queryFailure() (+4 more)

### Community 26 - "TestDependencyBoundaries (AS / internal/platform/web (HTTP "
Cohesion: 0.21
Nodes (17): initAllComboboxes(), initCombobox(), announce(), closeList(), getOptions(), invalidate(), onFocus(), onFormReset() (+9 more)

### Community 27 - "docs/IMPLEMENTATION.md (Engi / Observability Endpoints (/he"
Cohesion: 0.11
Nodes (19): MVP Stack Contract (Go net/http, html/template, HTMX 2.x, SCSS, PostgreSQL), appointments & appointment_events Schema, In-Process Background Worker & Outbox, Baseline Reference Commit 3289d0a, sales, installments, payments, adjustments & package_entitlements Schema, campaigns, campaign_tasks, message_templates & email_outbox Schema, clinics, accounts & memberships Schema, Dashboard Read Models & Dirty Bucket Tables (+11 more)

### Community 29 - "Multi-Tenant Logical Data Mo / Dashboard Authorization & In"
Cohesion: 0.12
Nodes (18): cmd/web HTTP Server, TLS, Worker & CLI, internal/alerts (AL-01), internal/billing (FIN-01/FIN-02/FIN-03), internal/campaigns (CA-01/CA-02/CA-03), internal/catalog, internal/clients (CL-02), internal/dashboard (DASH-01/ADM-01/PERF-01), internal/identity (+10 more)

### Community 30 - "AGENTS.md (Agent Instruction / MVP Execution Contract"
Cohesion: 0.18
Nodes (17): DriftReport, TestScaleBenchmark(), TestDashboardSyntheticScaleAndExplain(), openDashDB(), TestDashboardReadModelsFreshnessReconcileAndAdminClinics(), GetClinicDashboard(), ReconcileAdmin(), ReconcileClinic() (+9 more)

### Community 31 - "docs/ARCHITECTURE.md / Go Modular Monolith Architec"
Cohesion: 0.18
Nodes (12): Adjustment, CreateSaleInput, Entitlement, Filter, Indicators, Installment, Page, Payment (+4 more)

### Community 32 - "PERF-01 — Read Optimization  / HTMX Navigation & Partial Sw"
Cohesion: 0.19
Nodes (6): CampaignInput, Store, nullableDate(), nullableInt(), nullableInt64(), validateInput()

### Community 33 - "architecture_test.go / TestDependencyBoundaries()"
Cohesion: 0.21
Nodes (13): acceptConfirm(), bindDialogEvents(), captureOpener(), closeAllDialogs(), dirtyDialogs, focusDialogContent(), forceCloseDialog(), lastFocusMap (+5 more)

### Community 34 - "scrape_configs / prometheus.yml"
Cohesion: 0.17
Nodes (16): Template: brand, CSS Class: .button, CSS Class: .sidebar, CSS Class: .topbar, Template: navigation, Route: GET /account, Route: POST /logout, Route: GET / (+8 more)

### Community 35 - "Store / billingFixture"
Cohesion: 0.21
Nodes (16): Domain: Billing, Sales, Installments & Packages, Domain: Clients, Timeline & Campaigns, Domain: Scheduling & Appointments, define agenda-results-body / agenda-results / agenda-results-oob, define billing-summary-inner / sales-results-inner / billing-workspace / billing-summary-sales-oob, define client-results / client-results-inner / client-results-oob, define client-timeline (GET /clients/{id}/detail?section=timeline), HTMX Target: #modal-dialog [data-dialog-body] (+8 more)

### Community 36 - "IAM-01 — Identity & Authenti / Argon2id Password Hashing & "
Cohesion: 0.18
Nodes (15): AL-01 Deduplicated Alerts Center, AG-01 & AG-02 Appointments Scheduling & State Machine, FIN-01..03 Billing, Receivables & Integer-Cents Accounting, CARE-01..10 Clinical Extension, DASH-01 Clinic Dashboard, ADM-01 Global Admin & PERF-01 Projections, MVP.md — Functional Specification of Estúdio, IAM-01 & IAM-02 Identity, MFA & Multi-Clinic Isolation, PROMPT_CONTINUACAO.md — Next Implementation Prompt (R01.4) (+7 more)

### Community 38 - ".CreateItem() / ValidateItem()"
Cohesion: 0.15
Nodes (13): Input, FuzzParseMoneyBRL(), TestParseAndFormatMoneyBRL(), FormatMoneyBRL(), ParseMoneyBRL(), FuzzNormalizePhone(), TestNormalizePhone(), NormalizePhone() (+5 more)

### Community 39 - "Inline Theme & Schedule Filt / Crimson Solid Light/Dark Pal"
Cohesion: 0.14
Nodes (14): 10-Phase Vertical Delivery Plan (Phases 0-9), Local Completion Gate & Evidence Record, Cross-Cutting Authorization & Rollback Integration Tests, TESTING.md — TDD Strategy, Acceptance Matrix & Release Gate, 6 Core E2E & Accessibility Journeys, Local Completion Gate & Evidence Template, Go Fuzzing Documentation, Go testing Package Documentation (+6 more)

### Community 40 - "theme.js / filterRows()"
Cohesion: 0.18
Nodes (14): Initial Asset Budgets (30 KiB JS / 20 KiB CSS Gzip), 32-Hex Financial Idempotency & Post-Lock Replay, CL-01 & CL-02 Client Central & Monthly Tracking, PERFORMANCE_REPORT.md — Database, Scale Benchmark & Asset Budgets, 100-Clinic Scale Benchmark & Loopback HTTP TTFB, R01.3 Client Timeline Index Scale (0014_client_timeline.sql), TrackMonth Grouped CTEs & 0010 Performance Indexes (10.5x Speedup), REFACTORING_STATUS.md — Round 2 Fixes & Acceptance Status (+6 more)

### Community 41 - "SendError / SendErrorKind"
Cohesion: 0.29
Nodes (9): TestCampaignsTemplatesAndWhatsAppHTTP(), protect(), enableMFAForTest(), loginCookie(), openWebTestDB(), TestClinicSwitcherHTTP(), TestPlatformAdminSecurityMatrix(), TestTeamAuthorizationAndIsolation() (+1 more)

### Community 42 - "shadcn/ui & shadcn-templ Pin / P1 Core Component Contracts"
Cohesion: 0.19
Nodes (6): boot(), closeDrawer(), compact, isMobile(), readCollapsed(), syncShell()

### Community 44 - "privateDriverError / .Error()"
Cohesion: 0.18
Nodes (6): Item, ItemInput, Professional, Store, ValidateItem(), validKind()

### Community 45 - "recorder / .Write()"
Cohesion: 0.38
Nodes (3): isValidIdempotencyKey(), newIdempotencyKey(), readBillingFilterPost()

### Community 46 - "Cloudflare Tunnel & R2 Backu / Oracle Linux ARM64 & systemd"
Cohesion: 0.22
Nodes (11): DASHBOARDS.md — Dashboards & Read Performance, Async Combobox with Revision Counter & AbortController, INTERACOES.md — Fluid Go, HTMX & Modular JS Interactions, Modal & Sheet Validation, Focus & Context Preservation, MVP Dashboards Scope (DASH-01, ADM-01, PERF-01), MVP Lists Scope (TABLE-01, PAGE-01, LAZY-01), TABLES.md — Data Tables, Keyset Pagination & Lazy Loading, TABLE-01 & PAGE-01 Keyset Cursor Pagination Contract (+3 more)

### Community 47 - "Typed Fault Codes & Contextu / Privacy-Safe Structured JSON"
Cohesion: 0.25
Nodes (3): filterMembers(), parseFormRoles(), readTeamFilters()

### Community 48 - "Post-Quantum Hybrid TLS 1.3 "
Cohesion: 0.22
Nodes (5): add, bindGallery(), bindPrior(), form, pollGallery()

### Community 49 - "Local Implemented Components"
Cohesion: 0.39
Nodes (6): TrackingFilter, AllowedSorts(), validateTrackingFilter(), ParseRequest(), parseTrackingFilter(), Request

### Community 50 - "DEPLOY.md — Manual Oracle AR"
Cohesion: 0.33
Nodes (9): R05 Mobile & Desktop UX Checklist, Dense Calendar Fixed-Day Visual Regression (TestDenseCalendar), UI_ACCEPTANCE.md — Redesign Round 3 Acceptance Matrix, App Shell, Command Palette (Ctrl+K) & Self-Polling Dashboard UI, UI_REFERENCE_MAP.md — Behavioral Reverse-Engineering Matrix, Visual Resource TimeGrid Agenda (Day/Week/List), Baseline Visual Issues (Table Agenda, Row Gap, KPI Stacking, Dark Mode), VISUAL_AUDIT.md — Baseline Visual Audit & Redesign Proposals (+1 more)

### Community 51 - "WCAG 2.2 AA Accessibility & "
Cohesion: 0.22
Nodes (8): TestAlertsNotificationsOutboxAndMetricsHTTP(), TestAppointmentsHTTPFlowsAndIsolation(), TestBillingFormsEmitAndEnforceIdempotencyKeys(), TestBillingHTTPFlowsRoleAndClinicIsolation(), openWebTestDBWithLogs(), TestCatalogAuthorizationAndIsolationHTTP(), TestClientsPaginationSearchLazyAndAuthzHTTP(), TestEndToEndMVPJourneys()

### Community 52 - "Single #shell Layout & Break"
Cohesion: 0.42
Nodes (8): bindCommandPalette(), collectCommands(), currentItems, normalize(), openCommandPalette(), renderList(), runItem(), syncSelection()

### Community 53 - "ERROR_HANDLING.md — Error Ha"
Cohesion: 0.25
Nodes (8): AUTENTICACAO.md — Local Authentication, Platform Admin Auth & Mandatory MFA, ADM-01 — Global Platform Admin Dashboard, DASH-01 — Clinic Operational Dashboard, Transactional Dirty Queue & Refresh State, Dashboard Projection Tables (daily/monthly/current/admin_period), Backfill & Daily Reconciliation, IAM-02 — Clinic Isolation & Roles

### Community 54 - "English Application Routes C"
Cohesion: 0.36
Nodes (4): Error, renderError(), report(), respond()

### Community 56 - "AL-01 — Alert Center & Monit"
Cohesion: 0.39
Nodes (6): issueTestSession(), openTestSchema(), TestLastOwnerProtectedAndConcurrent(), TestPlatformRoleGrantAndRevoke(), TestSameNameClinicsIsolated(), TestSwitchSessionClinicAndDeactivation()

### Community 57 - "MVP.md — Functional Specific"
Cohesion: 0.29
Nodes (7): Estúdio Aurora Agenda Demo UI, amostra.html — Generated Visual Sample, Demo Schedule Table & State Badges, Appointment State Machine (UI Proposal), AG-01 — Appointment Booking & Collision Prevention, AG-02 — Attendance Transitions & History, CAT-01 — Catalog (Professionals, Services, Products, Packages)

### Community 58 - "estetica"
Cohesion: 0.29
Nodes (6): global, scrape_interval, scrape_configs, job_name, static_configs, targets

### Community 59 - "Community 59"
Cohesion: 0.33
Nodes (5): PERF-01 — Read Optimization & Query Budget, HTMX Navigation & Partial Swap Contract, LAZY-01 — Selective HTMX Lazy Loading, PAGE-01 — Keyset/Cursor Pagination Contract, TABLE-01 — Server-Side Responsive Data Table

### Community 60 - "Community 60"
Cohesion: 0.40
Nodes (5): Wireframe & #shell HTMX Navigation Contract, HTMX Boost Navigation, Asset: /assets/htmx.min.js, Asset: /assets/ui.css, Layout: Root HTML Document

### Community 61 - "Community 61"
Cohesion: 0.47
Nodes (3): careFailure(), number(), parseCare()

### Community 62 - "Community 62"
Cohesion: 0.60
Nodes (3): PlannedOccurrence, daysInMonth(), GenerateOccurrences()

### Community 63 - "Community 63"
Cohesion: 0.40
Nodes (5): Argon2id Password Hashing & Policy, Google OpenID Connect with PKCE, Mailpit Local Email Verification & Recovery, TOTP 2FA & Backup Codes (AES-256-GCM), IAM-01 — Identity & Authentication

### Community 64 - "Community 64"
Cohesion: 0.40
Nodes (5): CL-01 — Client Registration & Profile, CL-02 — Monthly Client Tracking, FIN-01 — Sales & Package Consumption, FIN-02 — Receivables, Partial Payments & Refunds, FIN-03 — Billing Indicators (Accrual vs Cash vs Balance)

### Community 66 - "Community 66"
Cohesion: 0.50
Nodes (3): openCatalogTestDB(), TestCatalogItemsValidationIsolationAndArchive(), TestProfessionalsIsolationAndArchive()

### Community 70 - "Community 70"
Cohesion: 0.67
Nodes (3): CA-01 — Annual Campaign Planning, CA-02 — Campaign Execution & Eligibility Queue, CA-03 — Campaign Results & Attribution

## Knowledge Gaps
- **108 isolated node(s):** `Go Fuzzing Documentation`, `Go testing Package Documentation`, `Asset: /assets/ui.css`, `Local Completion Gate & Evidence Record`, `Cross-Cutting Authorization & Rollback Integration Tests` (+103 more)
  These have ≤1 connection - possible missing edges or undocumented components. (Counts symbols only; 297 node(s) total have ≤1 connection when file, concept and rationale nodes are included.)
- **25 thin communities (<3 nodes) omitted from report** — run `graphify query` to explore isolated nodes.

## Suggested Questions
_Questions this graph is uniquely positioned to answer:_

- **Why does `app` connect `view / billing/model.go` to `codes.go / main.go`, `htmx.min.js / te()`, `database/sql.DB / NewStore()`, `Codec / .TrackMonth()`, `Store / Store`, `RenderTemplate() / Input`, `Layout: Root HTML Document / internal/platform/web/templa`, `ADM-01 — Global Platform Adm / Dashboard Projection Tables `, `Mapa do projeto (ESTRUTURA.m / Template: campaigns`, `Template: agenda / Template: alerts`, `PERF-01 — Read Optimization  / HTMX Navigation & Partial Sw`, `CL-02 — Monthly Client Track / FIN-02 — Receivables, Partia`, `CA-02 — Campaign Execution & / CA-01 — Annual Campaign Plan`, `recorder / .Write()`, `Typed Fault Codes & Contextu / Privacy-Safe Structured JSON`, `Local Implemented Components`, `Community 61`, `Community 65`, `Community 69`?**
  _High betweenness centrality (0.035) - this node is a cross-community bridge._
- **What connects `Go Fuzzing Documentation`, `Go testing Package Documentation`, `Asset: /assets/ui.css` to the rest of the system?**
  _108 weakly-connected nodes found - possible documentation gaps or missing edges._
- **Should `codes.go / main.go` be split into smaller, more focused modules?**
  _Cohesion score 0.09458128078817735 - nodes in this community are weakly interconnected._
- **Why does `New()` connect `view / billing/model.go` to `codes.go / main.go`, `htmx.min.js / te()`, `context.Context / time.Time`, `Codec / .TrackMonth()`, `Layout: Root HTML Document / internal/platform/web/templa`, `Mapa do projeto (ESTRUTURA.m / Template: campaigns`, `AGENTS.md (Agent Instruction / MVP Execution Contract`, `SendError / SendErrorKind`, `CA-02 — Campaign Execution & / CA-01 — Annual Campaign Plan`, `recorder / .Write()`, `Typed Fault Codes & Contextu / Privacy-Safe Structured JSON`, `Local Implemented Components`, `WCAG 2.2 AA Accessibility & `, `Community 61`?**
  _High betweenness centrality (0.023) - this node is a cross-community bridge._
- **Should `app / net/http.ResponseWriter` be split into smaller, more focused modules?**
  _Cohesion score 0.07690925426774484 - nodes in this community are weakly interconnected._
- **Why does `view` connect `database/sql.DB / NewStore()` to `codes.go / main.go`, `htmx.min.js / te()`, `Codec / .TrackMonth()`, `Tx / checkCode()`, `Store / Store`, `RenderTemplate() / Input`, `Template: navigation / Template: topbar`, `CA-02 — Campaign Execution & / CA-01 — Annual Campaign Plan`, `recorder / .Write()`, `Typed Fault Codes & Contextu / Privacy-Safe Structured JSON`, `Local Implemented Components`, `English Application Routes C`?**
  _High betweenness centrality (0.017) - this node is a cross-community bridge._
- **Should `htmx.min.js / te()` be split into smaller, more focused modules?**
  _Cohesion score 0.06734867860187553 - nodes in this community are weakly interconnected._