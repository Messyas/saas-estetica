# Auditoria Visual — Baseline e Propostas de Redesign

**Data do baseline:** 2026-12-20  
**Commit de referência:** `dd84a6367632e5dbd74a3127d8ae2f828cb947e2`  
**Banco descartável de auditoria:** `studio_redesign_audit` (5 profissionais, 30 serviços, 15 produtos, 4 pacotes, 150 clientes, 12 agendamentos simultâneos no dia + histórico semanal/mensal, vendas parceladas, parciais e vencidas, campanha ativa, alertas abertos, nomes extensos, telefones internacionais e valores elevados).  
**Capturas anteriores:** `docs/screenshots/redesign/before/` (21 telas entre 1440×900 light/dark, 390×844, 320×800 e zoom CSS 200%).

---

## 1. Métricas Estruturais do Baseline

Todas as 25 medições automatizadas (`tests/browser/visual_audit.py --mode audit`) registraram:
- **Overflow horizontal:** `0 px` em 1440px, 390px, 320px e zoom 200%.
- **Landmarks:** exatamente 1 `<h1>` e 1 `<main>` por tela.
- **IDs duplicados:** `0` em todas as telas.
- **Peso inicial de assets (gzip):** `ui.css` `5.37 KiB` (orçamento `<= 20 KiB`), JS inicial total `24.72 KiB` (orçamento `<= 30 KiB`).

Apesar da boa fundação técnica e estrutural, a inspeção visual real das capturas revelou lacunas claras de hierarquia, ergonomia, densidade e acabamento comercial.

---

## 2. Problemas Visuais e Comportamentais Identificados

### 2.1 Agenda limitada a tabela administrativa (`agenda_1440_light.png`, `agenda_390.png`)
- **Problema:** A tela principal da clínica exibe uma tabela simples (`HORÁRIO | CLIENTE | SERVIÇO | PROFISSIONAL | SITUAÇÃO | AÇÃO`), indistinguível de um relatório genérico.
- **Impacto:** Impossível enxergar horários livres, lacunas por profissional, atendimentos simultâneos lado a lado ou clicar diretamente em um horário vago para agendar.
- **Mobile (`agenda_390.png`):** Os 2 cards de resumo + caixa de filtros consomem ~75% da primeira dobra; além disso, nos cards responsivos o rótulo `td::before` quebra palavras (`Client` / `e`) por falta de `flex-shrink: 0; white-space: nowrap`.

### 2.2 Espaçamento quebrado em listas de badges e botões (`team_1440_light.png`, `playground_1440_light.png`)
- **Problema:** A utilidade `.row` aplica `justify-content: space-between` globalmente, espalhando os papéis (`Proprietária` — vazio enorme — `Operação` — vazio enorme — `Financeiro`) na tabela de equipe e esticando botões/badges no playground.
- **Solução:** Criar grupos semânticos com `justify-content: flex-start` e `gap` consistente (`.cluster`, `.badge-group`, `.btn-group`), reservando `space-between` apenas para cabeçalhos e toolbars.

### 2.3 Quebra ilegível de telefones e colunas na tabela de clientes (`clients_1440_light.png`)
- **Problema:** Com 9 colunas paralelas, telefones internacionais (`+559298100013` / `9`), e-mails (`cli133@audit.loc`), nomes (`Cliente` / `0140`) e status mensais quebram em duas linhas no desktop 1440px.
- **Solução:** Consolidar Identidade (avatar de iniciais + nome + contato secundário com `white-space: nowrap`), reduzir colunas para as realmente decisivas (Cliente, Última visita, Próximo horário, Situação mensal, Financeiro autorizado, Ações), adicionar chips removíveis para filtros ativos e organizar a ficha lateral por seções claras.

### 2.4 Financeiro mobile bloqueado por KPIs empilhados (`billing_320.png`, `billing_1440_light.png`)
- **Problema:** Em 320px/390px, 4 cards verticais de KPI ocupam 100% da primeira dobra, escondendo totalmente a tabela/lista de vendas. No desktop, os 4 cards 2×2 desperdiçam grande área vazia à direita e a tabela possui apenas 4 colunas muito espaçadas.
- **Solução:** Adotar faixa financeira unificada/compacta (grade 2×2 densa no mobile e faixa horizontal com separadores finos no desktop), mantendo a listagem de vendas e o CTA `Registrar venda` acessíveis já na primeira dobra.

### 2.5 Dashboard com baixa hierarquia e sem leitura visual (`dashboard_1440_light.png`, `dashboard_1440_dark.png`)
- **Problema:** Seis cards com bordas idênticas (2 grandes + 4 médios) competem igualmente pela atenção, com excesso de espaço morto dentro dos cartões e ausência de visualização proporcional real (por exemplo, taxa de recebimento sobre faturamento).
- **Solução:** Diferenciar claramente a região financeira (destaque de faturamento/recebido com barra proporcional real baseada nos números do snapshot, a receber e vencido em alerta), região operacional (agenda do dia + próximos horários) e região de relacionamento/pendências.

### 2.6 Poluição tipográfica, ícones mistos e superfícies no Dark Mode
- **Eyebrows repetitivos:** Todo `<h1>` é precedido por `<small>` (`Visão operacional · 2026-12`, `Visão geral`, `Gestão · Configuração`), duplicando o breadcrumb já exibido na topbar.
- **Ícones inconsistentes:** A marca (`*`), o botão de tema (`☾ Escuro`, `☀ Claro`) e o menu (`☰`) usam caracteres Unicode, enquanto a sidebar usa SVG stroke `1.75`. No dark mode (`dashboard_1440_dark.png`), o botão `☀ Claro` fica destacado em rosa/crimson competindo com o CTA principal.
- **Superfícies empilhadas:** Cards com borda visível dentro de painéis com borda dentro do shell elevado geram excesso de linhas cinzas; no dark mode, o contraste entre canvas, main sheet e cards precisa de degraus calibrados sem aspecto chapado.
- **Descoberta de ações no Catálogo (`catalog_1440_light.png`):** Formulários de criação escondidos dentro de `<details>` (`▸ Adicionar profissional`) abaixo das tabelas reduzem a descoberta.
- **Playground (`playground_1440_light.png`):** Ainda básico, sem navegação por categorias, sem busca, sem demonstração de estados (loading, erro, desabilitado, vazio, textos longos) nem exemplos de código, além de destacar incorretamente o item `Agenda` na sidebar.

---

## 3. Critérios de Avaliação das Três Propostas (Fase 3)

As três propostas locais (`/_dev/proposals/a`, `/_dev/proposals/b`, `/_dev/proposals/c`, restritas a `APP_ENV=local`) foram renderizadas com o mesmo conjunto de dados e capturadas em `docs/screenshots/redesign/proposals/` (`1440px` light/dark e `390px` mobile).

### Matriz Comparativa

| Critério | Proposta A (AbacatePay + Geist) | Proposta B (Linear Compacto) | Proposta C (Mangomint Editorial) |
| --- | --- | --- | --- |
| **Legibilidade e escaneabilidade** | **Excelente** — faixa unificada com divisórias finas, sem competição de bordas | Muito boa — compacta, rótulos micro em caixa alta | Boa — mais espaçosa, porém menos densidade por dobra |
| **Acessibilidade (WCAG 2.2 AA)** | **Excelente** — contraste limpo em light e dark sem gradientes de fundo | Excelente — alto contraste neutro | Boa — gradiente rosado exige cuidado extra em dark mode |
| **Densidade operacional** | **Ótima** — 4 KPIs + clientes + agenda visíveis na 1ª dobra (1440px) | Alta — ideal para listas e navegação por teclado | Média — 2 cards grandes consomem mais altura vertical |
| **Hierarquia financeira vs. operacional** | **Clara** — faturamento, caixa com barra real, a receber e agenda lado a lado | Boa, porém menos destaque visual para valores financeiros | Forte no financeiro, mas comprime detalhes de vencidos |
| **Manutenção SCSS/HTMX & Performance** | **Excelente** — apenas tokens e divisórias CSS, zero overhead | Excelente — simples e modular | Boa — requer regras extras de gradiente por tema |
| **Adequação a clínicas de estética** | Muito boa — transmite precisão, confiança e leveza | Técnica demais isoladamente | **Excelente** — avatares, acolhimento e foco na agenda |

### Achados de Refinamento Detectados nas Capturas das Propostas
1. **Truncamento de contato em painéis divididos (`proposal_a_1440_light.png`):** em tabelas dentro de colunas divididas, `.person__sub` precisa de `overflow: hidden; text-overflow: ellipsis` para nunca comprimir a coluna monetária à direita.
2. **Quebra de `R$` no mobile 2×2 (`proposal_a_390_light.png`):** valores monetários em grade 2×2 mobile devem usar `font-size: clamp(1rem, 4.2vw, 1.55rem); white-space: nowrap` para manter `R$ 15.850,00` sempre em uma única linha.

### Decisão Fundamentada (Síntese Escolhida)
**Base Proposta A (AbacatePay + Vercel Geist)** combinada com:
- **Ergonomia operacional da Proposta B (Linear):** paleta de comandos `⌘K` / `Ctrl+K`, pontos semânticos de status, botões secundários com hover neutro e toolbars compactas.
- **Calor de clínica da Proposta C (Mangomint):** avatares de iniciais, agenda visual por colunas de profissionais, blocos proporcionais por duração e ficha lateral confortável.

Esta combinação preserva identidade própria do **Estúdio** (crimson como cor de marca sem roxo/neon/gradientes decorativos), garante contraste calibrado em light e dark e mantém o orçamento de assets folgado (`ui.css <= 20 KiB` gzip).

