# Mapa do projeto

> Atualização pós-refatoração (rodadas 1 e 2): migrações `0008_financial_idempotency_and_worker.sql`, `0009_campaign_materialization.sql`, `0010_performance_indexes.sql` e `0011_campaign_resume_cursor.sql`; módulos ES locais em `internal/platform/web/assets/ui.js` e `assets/js/{dialog,combobox,dashboard}.js`; parciais SCSS `_table.scss`, `_overlay.scss`, `_dropdown.scss`, `_combobox.scss`, `_toast.scss`, `_skeleton.scss` e `_mobile_nav.scss`; fragmentos em `internal/platform/web/templates/fragments/{team,client,agenda,billing,dashboard}_fragments.html` e `combobox_options.html`; suíte Playwright em `tests/browser/e2e.py`; capturas fictícias em `docs/screenshots/{before,after}/`; e relatórios `docs/{REFACTORING_STATUS,UI_ENGINEERING,PERFORMANCE_REPORT,TEST_REPORT,ARCHITECTURE_DECISIONS}.md`.

O projeto tem um executável web. Go renderiza HTML no servidor, Sass compila o estilo e HTMX melhora a navegação entre agenda e conta. Todos os caminhos deste mapa partem da raiz do repositório.

## Pastas

| Caminho | O que fica aqui |
|---|---|
| [cmd/](../cmd/) | Pontos de entrada dos executáveis. |
| [cmd/web/](../cmd/web/) | Inicialização HTTP, TLS, worker integrado (`worker.go`), conexão com PostgreSQL, CLI (`create-user`, `add-member`, `grant-admin`, `grant-admin-finance`, `revoke-admin`) e testes de TLS, worker e CLI. |
| [internal/](../internal/) | Código Go de uso interno. Inclui o guardrail arquitetural em `architecture_test.go`. |
| [internal/appointments/](../internal/appointments/) | Agendamentos (`AG-01`/`AG-02`), máquina de estados, bloqueio concorrente por profissional, reagendamento transacional e histórico append-only. |
| [internal/alerts/](../internal/alerts/) | Central de alertas (`AL-01`), deduplicação por regra/ocorrência, agrupamento mensal, adiamento e resolução automática. |
| [internal/billing/](../internal/billing/) | Vendas, parcelas, baixas, devoluções, estornos, pacotes/créditos e indicadores financeiros exatos em centavos (`FIN-01`/`FIN-02`/`FIN-03`). |
| [internal/payments/](../internal/payments/) | Provedores de pagamento por clínica com credenciais cifradas (AES-256-GCM), links de checkout para parcelas e sinais de agendamento, verificação de webhook e conciliação idempotente. Sem dependência HTTP. |
| [internal/platform/paygateway/](../internal/platform/paygateway/) | Adaptadores de gateway para `internal/payments`: `infinitepay/` (Checkout Integrado Pix + Cartão) e `fake/` (simulador local para desenvolvimento e testes). |
| [internal/campaigns/](../internal/campaigns/) | Planejamento anual, recorrência determinística, elegibilidade, tarefas únicas e atribuição de campanhas (`CA-01`/`CA-02`/`CA-03`). |
| [internal/catalog/](../internal/catalog/) | Profissionais, serviços, produtos, pacotes, conversão BRL em centavos inteiros (`int64`) e persistência escopada por clínica. |
| [internal/clients/](../internal/clients/) | Cadastro/ficha de clientes, acompanhamento mensal (`CL-02`), normalização de telefone internacional, detecção de duplicidade, paginação por cursor e detalhe sob demanda. |
| [internal/dashboard/](../internal/dashboard/) | Fila transacional `dashboard_dirty`, worker incremental com proteção de geração/lease, read models de clínica/admin (`DASH-01`/`ADM-01`/`PERF-01`), reconciliação e benchmark com `EXPLAIN`. |
| [internal/identity/](../internal/identity/) | Política de senha, criação de conta, clínicas, membros (`owner`, `operator`, `finance`), papéis globais (`platform_roles`), auditoria, Store/Tx e consultas tipadas de autenticação, MFA, OAuth e e-mail. Sem dependência HTTP/UI. |
| [internal/messaging/](../internal/messaging/) | Modelos em texto simples, validação estrita de variáveis, builder de URL manual `wa.me`, fila persistente de e-mail (`email_outbox`) com claim/lease/backoff/estado `unknown` e registro de contatos (`MSG-01`/`MSG-02`/`MSG-03`). |
| [internal/platform/](../internal/platform/) | Infraestrutura compartilhada: database, pagination, web e fault. |
| [internal/platform/database/](../internal/platform/database/) | Runner de migrations, ledger e arquivos SQL em migrations/, incluindo `0001_auth.sql`, `0002_tenancy_and_roles.sql`, `0003_catalog_and_clients.sql`, `0004_appointments_and_projections.sql`, `0005_billing_and_packages.sql`, `0006_campaigns_and_messaging.sql` e `0007_outbox_and_alerts.sql`. |
| [internal/platform/pagination/](../internal/platform/pagination/) | Contratos de paginação keyset/cursor assinado com HMAC, validação de escopo/expiração e hash determinístico de filtros. |
| [internal/platform/fault/](../internal/platform/fault/) | Códigos de erro tipados, contexto de operação e registro seguro de causas. Veja [ERROR_HANDLING.md](ERROR_HANDLING.md). |
| [internal/platform/web/](../internal/platform/web/) | Rotas e composição em app.go, render/fragmentos/geração de CSS em render.go, proteção HTTP em middleware.go, métricas em metrics.go, guards em authz.go; handlers auth, panel, dashboard, appointments, billing, campaigns, alerts, team, catalog, clients, admin, security, google e mail. Sem SQL direto. |
| [templates/](../internal/platform/web/templates/) | Documento HTML único em layout.html. Seleciona a tela, mantém #shell e carrega os arquivos estáticos. |
| [templates/components/](../internal/platform/web/templates/components/) | Partes nomeadas de HTML. Reutilize navigation, admin-navigation, topbar, pagination, credentials, otp, password-pair, schedule e badge. |
| [templates/pages/](../internal/platform/web/templates/pages/) | Composição das telas. `agenda.html` e `appointment_detail.html` entregam a agenda real e detalhe/reagendamento, `billing.html` e `sale_detail.html` entregam vendas/parcelas/baixas/ajustes/pacotes, `catalog.html` lista/gerencia profissionais e itens, `clients.html` e `client_detail.html` entregam listagem paginada e ficha sob demanda, `account.html` reúne ajustes e troca de clínica, `team.html` gerencia membros/papéis, `admin.html` exibe o escopo global da plataforma e `access.html` cobre entrada, recuperação e fatores de acesso. |
| [scss/](../internal/platform/web/scss/) | Fontes dos estilos. ui.scss organiza os módulos com @use e controla sua ordem. |
| [scss/base/](../internal/platform/web/scss/base/) | Variáveis de tema, espaçamentos, pontos de quebra, tipografia e padrões globais. |
| [scss/layout/](../internal/platform/web/scss/layout/) | Grade geral, área de conteúdo e classes de alinhamento .stack e .cluster. |
| [scss/components/](../internal/platform/web/scss/components/) | Estilos separados por componente, incluindo botões, campos, cartões, métricas, navegação, selos e tabela de horários. |
| [assets/](../internal/platform/web/assets/) | Arquivos servidos pelo Go. ui.css é gerado, theme.js controla as interações locais e htmx.min.js é a biblioteca vendorizada. |
| [docs/](./) | [Plano de execução](IMPLEMENTATION.md), [MVP](MVP.md), [testes](TESTING.md), [design system](DESIGN_SYSTEM.md), [dashboards](DASHBOARDS.md), [tabelas e paginação](TABLES.md), [arquitetura](ARCHITECTURE.md), [Guia visual](GUIA.md), [catálogo](COMPONENTES.md), [autenticação](AUTENTICACAO.md), [amostra](amostra.html) e [deploy futuro](DEPLOY.md). |
| [ops/](../ops/) | Exemplo opcional para coleta local de métricas pelo Prometheus. |

Na raiz, README.md explica como rodar o sistema, AGENTS.md orienta contribuições, go.mod e go.sum fixam dependências Go. Dockerfile e compose.yaml permitem desenvolvimento local. Copie apenas os nomes de configuração de .env.example. Mantenha valores privados fora do Git.

## Wireframe de uma tela

| Região | Contrato |
|---|---|
| Estrutura | Um #shell envolve menu e área principal. HTMX substitui o conjunto ao trocar de rota. |
| Cabeçalho | O componente topbar apresenta a clínica, o contexto e o tema. As páginas de acesso usam a marca no lugar do menu. |
| Conteúdo | Um h1 por tela. Use .stack para grupos verticais e .cluster para alinhar o título e o controle de uma seção. |
| Painéis | .panel define o contorno. .metrics organiza dois indicadores. .empty explica o próximo passo quando não há registros. |
| Responsividade | Até 54rem a navegação vai para o topo. Até 40rem a grade de indicadores vira uma coluna e os horários se empilham. |
| Interação | Botões de tema e filtros aparecem quando o JS está disponível. Links, formulários e details funcionam com HTML nativo. |

Exemplo de composição para uma seção futura. O handler fornece os dados já filtrados e autorizados.

```html
{{define "clients-list"}}
<section class="panel stack" aria-labelledby="clients-heading">
  <div class="cluster">
    <h2 id="clients-heading">Clientes</h2>
    <button type="submit" class="button button--primary" form="filters">Filtrar</button>
  </div>
  <form id="filters" class="form" method="get">
    <label class="field">Mês<input type="month" name="month"></label>
  </form>
</section>
{{end}}
```

## Como mudar a interface

1. Comece por um teste de renderização em ui_test.go. Descreva a saída esperada para o estado vazio, preenchido ou inválido.
2. Procure o componente em templates/components e o estilo em scss/components. Nomeie blocos, partes e variantes como .button, .schedule__time e .button--primary. Evite depender da ordem das colunas ou de seletores globais.
3. Para uma tela nova, crie um template nomeado em templates/pages e inclua a chamada no layout. As duas pastas de HTML são lidas na inicialização. Se introduzir outro nível de pastas, ajuste ParseFS em render.go.
4. Para um componente visual novo, crie um parcial como _example.scss e declare @use "components/example" em ui.scss. Mantenha as variáveis de tema em _tokens.scss. Atualize o catálogo com os caminhos correspondentes.
5. Gere o CSS e a amostra conforme abaixo. Revise a tela com teclado, nos dois temas e em larguras de celular e desktop.

## Compilar e conferir

O arquivo assets/ui.css é versionado. Para rodar Go ou Docker com os arquivos atuais, o compilador Sass é dispensável. Para editar estilos, use [Dart Sass](https://sass-lang.com/install/) no PATH. Versão usada nesta revisão, 2.2.0. Na raiz do projeto execute os comandos abaixo.

```bash
sass --version
go generate ./internal/platform/web
go test -count=1 ./internal/platform/web -run 'TestLayoutContracts|TestDemo|TestDashboardWithoutDemoData'
```

Para acompanhar mudanças de SCSS durante a edição, execute em outro terminal o comando abaixo.

```bash
sass --watch --style=compressed --no-source-map internal/platform/web/scss/ui.scss:internal/platform/web/assets/ui.css
```

O binário incorpora os assets e o HTML com go:embed. Reinicie go run ./cmd/web ou reconstrua o serviço web do Compose para enxergar alterações. Para atualizar a demonstração local em Bash, execute `EXPORT_DEMO=1 go test -count=1 ./internal/platform/web -run '^TestDemo$'`. No PowerShell, defina `$env:EXPORT_DEMO='1'`, execute o teste e remova a variável com `Remove-Item Env:EXPORT_DEMO`.

Inclua fontes, CSS compilado e amostra no mesmo commit. Consulte o README para executar a suíte completa com PostgreSQL descartável.
