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
| **BL-01** | **Permissão clínica real por membro** | Substituir `CARE_LOCAL_MEMBERS` por permissão explícita na associação da clínica (ex.: `clinical_access`), sem conceder leitura de prontuário automaticamente para `owner` comercial. Manter acesso restrito por atribuição de caso (`R02.5`). | `[ ]` |
| **BL-02** | **Biblioteca de fichas prontas + Editor visual** | Entregar modelos iniciais de mercado (Facial, Corporal, Depilação a Laser, Injetáveis/HOF, Sobrancelha/Cílios, Pós-operatório) e interface para a clínica criar/duplicar/editar revisões imutáveis em `care_questionnaires` (sem migração SQL). Suportar lógica condicional (`when`). | `[ ]` |
| **BL-03** | **Motor de Red Flags / Contraindicações** | Permitir marcar perguntas com alerta (`severity_flag`: atenção/bloqueio, ex.: gestante, alergia a anestésico, isotretinoína, quelóide, marca-passo). Exibir selos fixos no topo do atendimento autorizado — nunca em listas comerciais ou campanhas. | `[ ]` |
| **BL-04** | **Link remoto pré-consulta (`/intake/{token}`)** | Gerar link opaco de uso único/curto prazo para a cliente preencher anamnese e assinar TCLE no celular antes da consulta, sem expor histórico prévio. Gravar trilha de evidência (UTC, IP, User-Agent, SHA-256 canônico do conteúdo) e disparar alerta interno na clínica ao finalizar. | `[ ]` |
| **BL-05** | **Mapeamento Facial e Corporal interativo** | SVG leve (frente/verso/rosto) em JS vanilla carregado apenas nas rotas clínicas (`care.js`), salvando marcações (pontos, regiões, medidas, técnica) como JSON estruturado vinculado à evolução (`care_body_maps`). | `[ ]` |
| **BL-06** | **Exportação de PDF assinado** | Gerar PDF em Go puro (`maroto` v2 ou `gpdf`, após revisão de licença/dependências) sob demanda contendo ficha, respostas versionadas, plano e evidência da assinatura para entregar cópia à titular (LGPD / `CARE-09`). | `[ ]` |
| **BL-07** | **Revalidação periódica + Comparador Antes/Depois** | Avisar quando a anamnese tiver mais de X meses (ex.: 6 meses) oferecendo confirmação em 1 clique que gera nova revisão sem sobrescrever a antiga. Evoluir comparador fotográfico com slider acessível (`R02.7`). | `[ ]` |

---

## Épico 2 · Pagamentos Online v2

Módulos afetados: `internal/payments`, `internal/platform/paygateway`, `internal/billing`.

| ID | Entrega | Critério de aceite / encaixe no monólito | Status |
|---|---|---|---|
| **BL-08** | **Pix estático direto na tela (sem PSP)** | Cadastrar chave Pix da clínica e gerar QR Code + Copia e Cola EMV (`fonini/go-pix` + `skip2/go-qrcode`, licença MIT) para quem ainda não usa InfinitePay/PSP, mantendo baixa manual. | `[ ]` |
| **BL-09** | **Abatimento automático de sinal na venda** | Ao registrar venda vinculada a um agendamento que possui sinal pago em `payment_charges`, oferecer abater o valor do sinal automaticamente no saldo/parcelas com rastreabilidade em `payments`. | `[ ]` |
| **BL-10** | **Segundo adaptador PSP opcional** | Implementar adaptador Asaas ou Efí Bank atrás da mesma interface `payments.Gateway` em `internal/platform/paygateway/`, com zero mudança em `internal/billing`. | `[ ]` |

---

## Épico 3 · Autoagendamento & Experiência da Cliente

Módulos afetados: `internal/appointments`, `internal/payments`, `internal/messaging`.

| ID | Entrega | Critério de aceite / encaixe no monólito | Status |
|---|---|---|---|
| **BL-11** | **Portal público `/book/{clinic_slug}`** | Página pública responsiva para a cliente escolher serviço, profissional e horário livre real do `appointments.Store`, com opção de exigir sinal via Pix/Cartão antes de confirmar a reserva. | `[ ]` |
| **BL-12** | **Pós-procedimento e retorno automático** | Ao finalizar atendimento (`completed`), agendar envio de cuidados pós-procedimento (via `email_outbox` / tarefa de WhatsApp manual) e lembrete de retorno clínico após X dias. | `[ ]` |

---

## Épico 4 · Gestão Comercial Avançada

Módulos afetados: `internal/billing`, `internal/catalog`, `internal/alerts`.

| ID | Entrega | Critério de aceite / encaixe no monólito | Status |
|---|---|---|---|
| **BL-13** | **Orçamentos / Planos de Tratamento comerciais** | Montar proposta com opções de procedimentos/pacotes, enviar link para aprovação da cliente e converter em venda + cobrança online em 1 clique. | `[ ]` |
| **BL-14** | **Comissionamento da equipe** | Regras por profissional e item do catálogo (% ou fixo, por competência ou caixa recebido) com fechamento mensal auditável e sem duplicação em devoluções/estornos. | `[ ]` |
| **BL-15** | **Estoque de insumos, lote e validade** | Controle de insumos descartáveis/injetáveis com baixa vinculada à execução do procedimento, rastreio estruturado de lote/validade e alertas de estoque mínimo via `internal/alerts`. | `[ ]` |

---

## Ordem recomendada de execução

1. **BL-01 → BL-02 → BL-03** (fundação da Anamnese Profissional editável e segura com Red Flags)
2. **BL-04** (link remoto `/intake/{token}` — maior ganho de tempo real para a esteticista e a cliente)
3. **BL-05 → BL-06 → BL-07** (mapa facial/corporal, PDF assinado LGPD e revalidação)
4. **BL-09** (abatimento automático do sinal na venda final)
5. Demais itens conforme demanda de uso real da clínica.

