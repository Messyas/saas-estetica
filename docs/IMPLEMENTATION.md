# Handoff de engenharia: como concluir o Estúdio

Este é o ponto de entrada para a IA que assumir o projeto. Leia [AGENTS.md](../AGENTS.md), [arquitetura](ARCHITECTURE.md), [MVP](MVP.md), [testes](TESTING.md), [design system](DESIGN_SYSTEM.md), [dashboards e performance](DASHBOARDS.md) e [tabelas e carregamento sob demanda](TABLES.md). **Objetivo: produto funcional local, não protótipo e não deploy.** Não declare funcionalidades concluídas sem código, teste e evidência. Os nomes de módulos, papéis, rotas e escolhas de negócio introduzidos nestes documentos são propostas iniciais para preencher lacunas; preserve a intenção, registre alterações de contrato e peça decisão se houver impacto financeiro, de privacidade ou de segurança.

## 1. Inventário no início da delegação

**Inventário histórico.** Para saber o que existe hoje e escolher o próximo trabalho, consulte o [checklist R01–R13](ROADMAP.md). A tabela abaixo descreve a base inicial e não deve orientar a recriação de módulos existentes.

Base de referência no GitHub: [3289d0a](https://github.com/Messyas/saas-estetica/commit/3289d0a76887cfa76ea5664ff43491b06b104d7c). Consulte a HEAD real antes de editar.

| Área | Situação observada na base | Para terminar |
|---|---|---|
| Stack | Go 1.27.5 em go.mod, net/http, html/template, PostgreSQL, HTMX 2.0.8 local, Sass com CSS gerado, Compose local | Preservar ferramentas e versões fixadas; validar instalação na máquina alvo |
| Login | Argon2id, sessões com hash, rate limiting, logout, proteção entre origens | Revisar todas as rotas e concorrência; isolamento de clínica/membro e autorização não existem completos |
| MFA e recuperação | TOTP, códigos de reserva, confirmação e-mail, troca/redefinição, Mailpit local, opção Google com PKCE/OIDC, TLS híbrido testado | Provedor real e Google externo não validados; revisão de política, abusos, verificação e onboarding |
| Banco | Baseline versionada em internal/platform/database/migrations/0001_auth.sql, tabelas accounts/sessions/attempts/mail_codes/recovery/oauth_flow e ledger; clínica textual | Evoluir migrations e modelo de negócio; não há dados de agenda, clientes ou vendas |
| UI | Agenda vazia, tela de conta/login, navegação e temas, amostra HTML fictícia, estilos Sass modularizados | Todas as telas de negócio e estados reais; componentes do catálogo faltantes sob demanda |
| Agenda, clientes, campanhas e alertas | Documentação e estados de demo | Persistência, transições, filtros, regras, tarefas e interface reais |
| Dashboards | Painel inicial da agenda vazio, sem dashboards consolidados | /dashboard e /admin/dashboard, autorização global independente e read models incrementais; ver DASHBOARDS.md |
| Financeiro | Somente definição de indicadores | Vendas, parcelas, baixas, devoluções, saldos, atribuição e indicadores calculados |
| Comunicação | SMTP local apenas para autenticação; sem fila de negócio | Modelos, links manuais, fila persistente, alertas, e-mails locais e adapter futuro |
| Telemetria | /health/ready, /metrics em porta privada, logs JSON com request_id, fault tipado | Métricas por módulo, worker, monitor de atraso e falha, saúde, auditoria, teste de privacidade |
| Testes | TestLogin, TestFactors, TestHybridTLS, TestErrorContracts, TestRejectionContracts, TestUnexpectedPanicIsHandled, TestSessionExpiredHTMX, TestPrivateMetrics, TestLayoutContracts, TestDashboardWithoutDemoData, TestDemo, TestErrorPreservesCauseWithoutDisclosingIt | Matriz completa TESTING.md. Última execução anterior: web 71,4%, fault 100%, cmd/web 1,2%. Não é garantia de cobertura dos módulos futuros. |
| Deploy | Roteiro manual em DEPLOY.md | Não provisionar, automatizar CI/CD, publicar ou adicionar Rust. |

## 2. Arquitetura mínima e mapa a evoluir

Aplicar [ARCHITECTURE.md](ARCHITECTURE.md). Monólito modular com um binário Go, camada de domínio com regras independentes de HTTP, persistência via database/sql/PostgreSQL e renderização no servidor. Separar por responsabilidade quando o comportamento concreto surgir; não criar dezenas de pacotes vazios, abstração de repositório genérica, microserviços, Redis, front Next ou fila externa. Injetar dependências (DB, clock, sender) no ponto de composição. Context com prazo para I/O; transação envolve invariantes do caso de uso. Funções puras para cálculo e elegibilidade; fake para bordas externas; SQL real para restrições. Nenhum DTO bind automático à entidade inteira.

| Caminho proposto | Responsabilidade |
|---|---|
| cmd/web | startup, configuração, lifecycle, worker e shutdown |
| internal/platform/web | HTTP, middleware, formulários, view models, templates e Sass existentes; dividir handlers por domínio conforme crescem |
| internal/platform/fault | códigos, operações, status e diagnósticos estruturados |
| internal/platform/database (existente) | Aplicação de migrations versionadas; infraestrutura de conexão quando necessária |
| internal/identity (existente) | Store/Tx de autenticação e política de senha; evoluir clínicas, membros, permissões e extrair services dos fluxos HTTP conforme necessário |
| internal/clients, internal/catalog | cadastro, contato e catálogo |
| internal/appointments | agenda, presença e transições |
| internal/billing | vendas, parcelas, journal de ajustes, pacote e indicadores |
| internal/campaigns | configuração, ocorrências, seleção e atribuição |
| internal/messaging | modelos, links, outbox, envio local e adapter |
| internal/platform/pagination (quando houver reuso concreto) | Contratos de paginação, cursor e validação; queries SQL e autorização ficam no domínio. Ver TABLES.md. |
| internal/dashboard | Query objects, view models, projeções e consolidação incremental, com consultas separadas por escopo; ver DASHBOARDS.md |
| internal/alerts | regras derivadas, resolução e adiamento |
| internal/platform/database/migrations (existente) | SQL versionado, explícito e testado, sem DDL destrutivo automático |

Não mover tudo por estilo. Atualizar [ESTRUTURA.md](ESTRUTURA.md) a cada módulo criado. Seguir [ERROR_HANDLING.md](ERROR_HANDLING.md): nomes, rotas, comentários, logs, testes e diagnósticos em inglês; pt-BR de UI separado; erros tipados com causa e operação; nunca logar PII ou ignorar falha. Status coerentes: 400 entrada inválida, 401 sessão/credencial, 403 permissão/CSRF, 404 não encontrado (inclusive ID de outra clínica), 409 conflito (agenda, duplicidade, versão), 429 limite, 503 dependência, 500 inesperado. Para formulários HTML, conservar contrato do GUIA: se usar status 4xx com HTMX, configure swap explícito apenas para erros de formulário esperados e teste; não converter falha de autorização em sucesso. Manter X-Error-Code e request correlation.

## 3. Modelo lógico inicial (não SQL pronto)

| Entidades | Campos/relacionamento e restrições essenciais |
|---|---|
| clinics, accounts, memberships | ID, nome, timezone, currency; membership unique(clinic_id, account_id), roles e active; sessão seleciona clínica validada |
| professionals, services, products, packages | clinic_id, active, nome, duração/preço/quantidade quando aplicável; links a membros opcionais |
| clients, contact_preferences | clinic_id, nome, telefone normalizado, e-mail, responsável, preferências, timestamps, active |
| appointments, appointment_events | clinic_id, client_id, professional_id, service_id, start_at/end_at, status, source_campaign_id, previous_id, came_at; eventos autor/data; unicidade de chave idempotente; restrição de conflito concorrente |
| sales, sale_items, installments | clinic_id, client_id, professional_id, appointment_id e source_campaign_id opcionais, confirmed_at, estado, cents, due_on, currency; snapshots de itens; montantes e FK |
| payments, financial_adjustments, package_entitlements, package_uses | eventos imutáveis com referências, data efetiva, centavos/sessões, autor e chave idempotente; controlar saldo em transação |
| campaigns, campaign_occurrences, campaign_tasks | clínica, público/condição, janela, responsável, canal, estado, recurrence, chave única por ocorrência; unique(clinic_id, occurrence_id, client_id, channel) |
| message_templates, contacts, email_outbox | versão, corpo, destino autorizado, chave idempotente, evento/versão, estado, tentativa, next_attempt_at, lease_until, resultado seguro |
| platform_roles | Grant/revogação de papéis globais auditados, independentes de memberships; MFA obrigatório para admin |
| dashboard_clinic_daily, dashboard_clinic_monthly, dashboard_clinic_current, dashboard_admin_period, dashboard_dirty, dashboard_refresh_state | Read models persistentes e fila de invalidação transacional; contratos em DASHBOARDS.md |
| alerts, audit_events | clinic_id, rule_key, occurrence_key, entity_id, responsável, prazo, estado; dedup; audit com ator, ação, recurso, instante, sem payload sensível |

Usar FK que inclua clinic_id nas referências entre entidades de negócio (unique(clinic_id,id) no destino), NOT NULL/constraints e índices por clínica/período. Toda query por ID leva a clínica autenticada; toda soma e join também. SQL parametrizado; nunca interpolar input em ORDER BY ou filtros, usar allowlist. Teste com duas clínicas de MESMO nome e IDs diferentes. Nas escritas críticas usar locks/constraints que funcionem com concorrência; não confiar apenas em SELECT prévio. Para agenda, opção de exclusion constraint com ranges e btree_gist se disponível, ou transação com lock por profissional e reconsulta; validar sob concorrência real. Para finanças, idempotency key ligada a clínica/ação, lock do saldo e histórico append-only. IDs UUID ou bigint consistentes, nunca assumir que são autorização.

Migrações: baseline 0001_auth.sql já versionada e testada com esquema novo/legado; para cada evolução, executar em banco descartável novo e em fixture que represente a versão antiga. Uma migração deve falhar de modo controlado em estado inesperado; não marcar aplicada antes de commit. Locks de migração, status explícito e reversão segura (rollback transacional ou correção forward). CLI create-user e testes devem funcionar no novo esquema. Não agrupar contas existentes por nome textual nem apagar tabelas para corrigir um teste.

## 4. Processamento em segundo plano

Usar worker integrado ao mesmo processo, ciclo com intervalo configurável, contexto de shutdown, lote limitado e clock controlável em testes. DB é a fonte de verdade. A rotina materializa ocorrências programadas, tarefas, alertas e e-mail com chave determinística e única. Batches repetidos e reinícios não recriam tarefa/alerta. Processar jobs com claim/lease transacional (por exemplo, FOR UPDATE SKIP LOCKED), validar elegibilidade e versão imediatamente antes do envio, atualizar resultado e reagendar falha transitória com backoff limitado. Envio de rede fora da transação longa; timeout e limite de tentativas. Falha permanente gera alerta.

**Garantia honesta:** deduplicar intenção e enfileiramento; SMTP sozinho não garante exactly-once após resposta perdida ou crash entre aceite e persistência. Se o resultado for ambíguo, marcar unknown, bloquear retry cego e oferecer revisão manual. Se o futuro provedor suportar idempotency key, testá-la. Pausa/reagendamento invalida pendência; um envio já em trânsito não é reversível. Nenhum teste acessa destinatário real, WhatsApp ou provedor pago.

## 5. Contrato de navegação proposto

Manter rotas já existentes em inglês (/login, /logout, /account, /second-factor, /security/…, /recover, /email/…, /google/callback). Novas rotas abaixo são mapa inicial para evitar inconsistências, não endpoints já implementados. POST para mutação, inclusive abertura registrada do WhatsApp. Cada entidade tem operação por ID e checagem de pertença/permissão.

| Tela | GET principal | Escritas (exemplos) |
|---|---|---|
| Dashboard da clínica | /dashboard | Nenhuma mutação por GET; filtros autorizados |
| Administração do SaaS | /admin/dashboard, /admin/clinics | Sem escrita global no MVP por padrão; provisionamento local auditado |
| Agenda | /, /appointments?date=…; /appointments/new; /appointments/{id} | POST /appointments, /appointments/{id}/transition, /appointments/{id}/reschedule |
| Clientes | /clients?month=…; /clients/new; /clients/{id} | POST /clients/search (PII), /clients, /clients/{id}/edit, /clients/{id}/archive |
| Catálogo/equipe | /catalog, /team | POST /catalog/{kind}, /team/{id}/roles, /team/{id}/disable |
| Campanhas | /campaigns?year=…; /campaigns/{id} | POST /campaigns, /campaigns/{id}/edit, /campaigns/{id}/transition, /campaigns/{id}/duplicate |
| Modelos e contato | /templates, /campaigns/{id}/tasks | POST /templates, /templates/{id}/edit, /contacts/{id}/open-whatsapp, /contacts/{id}/mark-sent |
| Alertas | /alerts | POST /alerts/{id}/snooze, /alerts/{id}/resolve |
| Financeiro | /billing?month=…; /sales/{id} | POST /sales, /sales/{id}/confirm, /installments/{id}/payments, /sales/{id}/adjustments |
| Minha conta | /account | Rotas de autenticação existentes; preferências de comunicação e clínica autorizadas |

GET seguros não mudam estado; filtros não sensíveis podem usar query string. Link normal e formulário sem JS, POST + 303 após sucesso. HTMX seleciona fragmentos explicitamente permitidos, preserva foco e estado; no histórico restaurado entregar documento completo. Ver GUIA seção 3. Proteger cache, CSRF, tamanho do corpo e validação; sessão pendente não é sessão autenticada.

## 6. Ordem de trabalho (fatias verticais)

A ordem de construção original abaixo serve para conferir dependências e regressões. Revalidar a fase 0 e os pré-requisitos da entrega escolhida no [checklist](ROADMAP.md). Para cada fase, completar regra + dados + HTTP/UI + testes + docs. Cada commit deve deixar o projeto executável e preservar fases anteriores. Não iniciar uma segunda fase sem evidência da anterior, salvo dependência explícita. Implementar o menor contrato suficiente.

| Fase | Escopo e portão de saída |
|---|---|
| 0 — baseline | Rodar suíte atual com PostgreSQL descartável, Go/Sass, verificar UI login/agenda/conta e logs. Registrar resultados reais. Nenhum novo framework. |
| 1 — identidade e migrações | IAM-01/02, pré-requisito de ADM-01 (role global independente, MFA, guard /admin), dados legados e banco novo, duas clínicas, roles, proteção das rotas. Bloqueia toda escrita de negócio. |
| 2 — cadastros e UI | CAT-01, CL-01 e base TABLE-01/PAGE-01/LAZY-01: formulário/tabela/ficha, busca, paginação por cursor, detalhes sob demanda, arquivamento, autorização; testar vazio/erro/sucesso. Estender o contrato a todas as listas das fases posteriores. |
| 3 — agenda | AG-01/02, conflito, histórico, filtros dia/semana, presença, reagendamento, UI real em substituição ao vazio atual. Implementar a base de projeção e invalidação de PERF-01 já nesta fase; estender em cada módulo. |
| 4 — faturamento | FIN-01/02/03, vendas e recebíveis, exemplos contábeis do MVP, packages, concorrência e idempotência. |
| 5 — acompanhamento | CL-02, histórico e filtros cruzados presença/compra/contato; validar indicadores com vendas e agenda da fase anterior. |
| 6 — campanhas e modelos | CA-01/02/03, MSG-01/02, calendário anual, fila manual, origem e resultados; link sem envio automático. |
| 7 — e-mail e alertas | MSG-03 e AL-01, worker/outbox e Mailpit/fake, persistência, retry, pausa/resolução, métricas e configurações; nenhum envio externo. |
| 8 — dashboards | DASH-01, ADM-01 e PERF-01; integrar projeções de cada fase, consolidação global, segurança e benchmark nos dois painéis com critério de freshness. |
| 9 — endurecimento local | Executar matriz completa, jornada ponta a ponta, dois temas, responsivo, teclado, no JS, review de segurança e desempenho; fechar TODOs bloqueantes e registrar pendências externas. |

## 7. Telemetria, qualidade e limites de entrega

- Manter stdout JSON, request_id, code/operation/status e causas allowlist. Auditoria de negócio separada de log operacional: alterações de sessão, permissões, estados, finanças, contatos, autoria e timestamp; não guardar senhas, corpos de mensagem, e-mails/telefones ou tokens em log.
- Métricas de volume/latência/5xx, rejeições, conflitos, fila pendente, job mais antigo, retries, falhas, estado/tempo do último ciclo. Somente labels de baixa cardinalidade (módulo, operação, resultado), sem IDs ou PII. Readiness banco; worker atrasado observável; métricas de idade das projeções, invalidations e query count conforme DASHBOARDS.md; liveness processo. Métricas privadas em 9091. Sistema pode ser diagnosticado com logs locais, métricas e histórico. Testar falha, reinício, shutdown e ausência de segredo.
- Dependências verificadas e justificadas; ao incorporar componentes de referência, registrar licença e origem, não reproduzir tela proprietária. Não instalar frontend pesado. Sem CI/CD, workflows, deploy, cloud provisioning ou cobrança nesta tarefa.
- Gate de produção separado: backup e restauração demonstrados, credenciais reais autorizadas, revisão de acesso e recuperação de conta, política de MFA de administração, lista de senhas comprometidas, teste real de Google, configuração de e-mail/cotas, retenção e privacidade, revisão de TLS em cada trecho, monitoramento independente. Revisar obrigações aplicáveis com responsável; não declarar conformidade só pelos testes. [Deploy futuro](DEPLOY.md) mantém Oracle + Cloudflare como proposta manual.

## 8. Relatório por fase

Registrar commit, IDs entregues, arquivos e novas migrations, RED observado (teste e razão), GREEN (comando e resultado), refatoração e regressão, evidência de browser/sem JS quando houver interface, segurança e limitações. Não modificar testes para aprovar regressão, não inventar logs, não marcar pulados como aprovados. Se não houver ambiente, registrar BLOCKED e motivo. O [modelo de evidência](TESTING.md#registro-de-evidências) permite retomada por outro agente.

## Extensão CARE · ordem de trabalho após a base comercial

A [primeira versão local](CARE_LOCAL.md) inclui as migrações 0012 e [0013 para a fila de fotos](CARE_MEDIA.md). Esta sequência continua sendo a meta de entrega completa. Antes de C0, ler [fluxo e componentes](ATENDIMENTO.md), [engenharia](CARE_ENGINEERING.md) e [governança](CARE_GOVERNANCE.md). Revalidar as dependências existentes na branch e rodar o baseline. A sequência não autoriza tratamento de dados reais.

| Etapa | Entrega vertical e condição de saída |
|---|---|
| C0 | Classificar perfis, modelar ameaças e decisões de tratamento. Testar limites de pacote, autorização negativa, auditoria e isolamento com dados sintéticos. |
| C1 | CARE-01 e CARE-05. Criar visita e caso, atribuir responsável e colaboradora, demonstrar leitura restrita, revogação e impossibilidade de acesso por outra clínica. |
| C2 | CARE-02 a CARE-04. Entrevista multicaso, cronologia, plano e evoluções. Demonstrar conflito e adendo. Manter pendente toda finalização que exija assinatura não disponível. |
| C3 | CARE-07 e parte documental de CARE-10. Modelos, pacote congelado, recusa parcial, assinatura presencial, cópia, retorno seguro e subscrição profissional conforme perfil. |
| C4 | CARE-06 e CARE-09. Galeria, comparação, retenção, cópia, restauração e incidente simulado. Controles de acesso e confidencialidade valem desde C0. |
| C5 | CARE-08 e CARE-10. Preferências independentes, bloqueio de inferências e conciliação comercial. Executar testes de vazamento e fluxo completo com cliente fictícia. |
| C6 | Revisão de piloto por perfil, responsáveis e controles. Convite por e-mail e adaptador fiscal são projetos posteriores e independentes. |

Não marcar uma fase como concluída sem evidências por requisito. Desativar uma funcionalidade interrompe novas coletas e mantém a via autorizada de custódia e acesso aos documentos existentes.
