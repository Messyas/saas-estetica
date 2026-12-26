# Backlog de Evolução do Estúdio

Backlog priorizado para complementar o [roadmap técnico](ROADMAP.md) e a [especificação de atendimento](ATENDIMENTO.md), preservando a arquitetura de **monólito modular Go + HTMX + SCSS + PostgreSQL** e os guardrails de `TestDependencyBoundaries` e isolamento LGPD.

> **Base já entregue na `main`:**
> - Núcleo comercial (`identity`, `catalog`, `clients`, `appointments`, `billing`, `campaigns`, `messaging`, `alerts`, `dashboard`).
> - Pagamentos online v1 (`internal/payments` + `internal/platform/paygateway/{infinitepay,fake}`): Pix e Cartão via InfinitePay Checkout Integrado, credenciais cifradas com `PAYMENTS_KEY` (AES-256-GCM), cobrança por parcela e sinal de agendamento, webhook com dupla verificação em `/payment_check`, worker de reconciliação, modal `/settings/payments` e botão **Copiar link** em 1 clique.
> - Base clínica local (`internal/care`): casos, visitas, questionários versionados, rascunhos privados, galeria antes/depois (AVIF) e assinatura presencial isolada em `/signing`.

---

## Épico 1 (Prioridade Máxima) · Anamnese Profissional & Prontuário Estético

Módulo principal afetado: `internal/care` (sem vazar dados clínicos para `clients`, `campaigns`, `billing` ou `dashboard`).

| ID | Entrega | Critério de aceite / encaixe no monólito | Status |
|---|---|---|---|
| **BL-01** | **Permissão clínica real por membro** | Substituir `CARE_LOCAL_MEMBERS` por permissão explícita na associação da clínica (`role_clinical` na migração `0022_clinical_access.sql`), sem conceder leitura de prontuário automaticamente para `owner` comercial. Manter acesso restrito por atribuição de caso (`R02.5`). | `[x]` |
| **BL-02** | **Biblioteca de fichas prontas + Editor visual** | Modelos iniciais de mercado (Facial, Corporal, Depilação a Laser, Injetáveis/HOF, Sobrancelha/Cílios, Pós-operatório) e interface `/care/questionnaires` para criar/editar revisões imutáveis em `care_questionnaires` (sem migração SQL). | `[x]` |
| **BL-03** | **Motor de Red Flags / Contraindicações** | Perguntas marcadas com `severity` (`warning`/`blocker`) e `alert_values`. Exibe selos fixos no topo do atendimento autorizado — nunca em listas comerciais ou campanhas. | `[x]` |
| **BL-04** | **Link remoto pré-consulta (`/intake/{token}`)** | Link opaco de uso único (`0023_remote_intake_invites.sql`) para a cliente preencher anamnese e assinar no celular sem expor histórico ou PII. Grava evidência SHA-256 canônica imutável (UTC, IP, User-Agent, assinatura) e destaca red flags dentro de `/clients/{id}/care`. | `[x]` |
| **BL-05** | **Mapeamento Facial e Corporal interativo** | SVG leve (rosto/frente/verso) em `care.js` com marcadores numerados, rótulo e observação salvos append-only em `care_body_maps` (`0024_care_body_maps.sql`). | `[x]` |
| **BL-06** | **Exportação de PDF assinado** | PDF A4 em Go puro (`github.com/go-pdf/fpdf`, MIT) contendo ficha, red flags, termo, imagem PNG da assinatura e SHA-256 canônico em `GET /clients/{id}/care/invites/{invite_id}/pdf` (auditado). | `[x]` |
| **BL-07** | **Revalidação periódica + Comparador Antes/Depois** | Aviso automático após 180 dias desde a última anamnese/questionário e comparador fotográfico com modo deslizante acessível (`<input type="range">`). | `[x]` |

---

## Épico 2 · Pagamentos Online v2

Módulos afetados: `internal/payments`, `internal/platform/paygateway`, `internal/billing`.

| ID | Entrega | Critério de aceite / encaixe no monólito | Status |
|---|---|---|---|
| **BL-08** | **Pix estático direto na tela (sem PSP)** | Payload EMV BRCode + CRC16-CCITT puro em `internal/payments/brcode.go`, QR Code PNG via `github.com/skip2/go-qrcode` (MIT), rota `/payments/charges/{id}/qr.png` e botão Copia e Cola na parcela, sinal e tela pública (baixa manual). | `[x]` |
| **BL-09** | **Abatimento automático de sinal na venda** | Ao abrir `/sales/new?appointment_id=...`, soma sinais pagos via `payments.SumPaidDepositsByAppointment` e pré-preenche o abatimento com aviso claro no formulário de venda. | `[x]` |
| **BL-10** | **Segundo adaptador PSP opcional** | Adaptador **Asaas REST v3** (`internal/platform/paygateway/asaas`) com suporte a Produção e Sandbox atrás da mesma interface `payments.Gateway`, sem nenhuma alteração em `internal/billing`. | `[x]` |

---

## Épico 3 · Autoagendamento & Experiência da Cliente

Módulos afetados: `internal/appointments`, `internal/payments`, `internal/messaging`.

| ID | Entrega | Critério de aceite / encaixe no monólito | Status |
|---|---|---|---|
| **BL-11** | **Portal público `/book/{clinic_slug}`** | Configuração por clínica (`/settings/booking`, modal na Agenda), cálculo real de horários livres (`AvailableSlots`), reserva pública idempotente com proteção contra conflito simultâneo e geração automática de sinal Pix/checkout quando exigido. | `[x]` |
| **BL-12** | **Pós-procedimento e retorno automático** | Ao concluir (`completed`), agenda tarefas de cuidados pós-procedimento e retorno (`post_procedure_tasks`, `0026_public_booking_and_postcare.sql`), atualiza `clients.return_due_on` e dispara triggers atrasados no `email_outbox` (`post_procedure_care`, `return_reminder`). | `[x]` |

---

## Épico 4 · Gestão Comercial Avançada

Módulos afetados: `internal/billing`, `internal/catalog`, `internal/alerts`.

| ID | Entrega | Critério de aceite / encaixe no monólito | Status |
|---|---|---|---|
| **BL-13** | **Orçamentos / Planos de Tratamento comerciais** | Montar proposta com opções de procedimentos/pacotes, enviar link para aprovação da cliente e converter em venda + cobrança online em 1 clique. | `[x]` |
| **BL-14** | **Comissionamento da equipe** | Regras por profissional e item do catálogo (% ou fixo, por competência ou caixa recebido) com fechamento mensal auditável e sem duplicação em devoluções/estornos. | `[x]` |
| **BL-15** | **Estoque de insumos, lote e validade** | Controle de insumos descartáveis/injetáveis com baixa vinculada à execução do procedimento, rastreio estruturado de lote/validade e alertas de estoque mínimo via `internal/alerts`. | `[x]` |

---

## Ordem recomendada de execução

1. **BL-01 → BL-02 → BL-03** (fundação da Anamnese Profissional editável e segura com Red Flags)
2. **BL-04** (link remoto `/intake/{token}` — maior ganho de tempo real para a esteticista e a cliente)
3. **BL-05 → BL-06 → BL-07** (mapa facial/corporal, PDF assinado LGPD e revalidação)
4. **BL-09** (abatimento automático do sinal na venda final)
5. Demais itens conforme demanda de uso real da clínica.

