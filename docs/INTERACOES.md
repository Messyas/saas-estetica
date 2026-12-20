# Interações fluidas com Go, HTMX e JavaScript

Leia [Correções críticas](CORRECOES_CRITICAS.md) antes de implementar. O registro explica as decisões posteriores a 4f7cb86 e os testes que precisam continuar passando. Trate os itens anteriores já corrigidos como regressões a verificar.

Decisão do produto · JavaScript local é bem-vindo. Queremos a continuidade de uma SPA ao abrir fichas, cadastrar, pesquisar e voltar. Go entrega HTML e decide permissões, regras e persistência. HTMX troca regiões. JS controla interações no navegador. SCSS por componente controla apresentação. Evite runtime pesado, roteador e cópia global dos dados do servidor.

Este guia descreve trabalho a executar sobre a revisão de `61cab86`. **Trechos são exemplos de integração**, com rotas e campos novos indicados como propostas. Confira a versão atual antes de editar. Consulte [design](DESIGN_SYSTEM.md), [código e licenças](COMPONENTES.md), [referências](UI_ENGINEERING.md), [tabelas](TABLES.md) e [testes](TESTING.md).

## 1. Como decidir onde implementar

| Caso | Responsável | Critério observável |
|---|---|---|
| Abrir menu, teclado, tema, máscara, foco, transição | JS + HTML nativo | Sem ida ao servidor para mudar estado visual local |
| Buscar, filtrar, paginar, abrir detalhes | HTMX ou fetch local quando precisar controlar concorrência | Uma requisição por intenção, só o trecho afetado muda |
| Salvar, conciliar, autorizar, invalidar projeção | Go + PostgreSQL | Só anunciar sucesso após confirmação |
| Recarregar ou compartilhar uma tela | Rota HTML completa | URL recupera contexto permitido, efeito Voltar previsível |

- Reutilize `internal/platform/web/assets/ui.js` como ponto de entrada ou separe módulos locais de diálogo, busca e atualização. Confira embed, MIME, CSP e entrega pelo servidor. Registre listeners delegados uma única vez fora de `#shell`. Para estado por instância use `WeakMap`. Em `htmx:beforeCleanupElement` encerre timers, observers e fetches do nó removido e de seus filhos. Teste entrar e sair dez vezes e contar uma ação por clique.
- Uma única implementação controla cada requisição. Evite combinar `hx-post` e `fetch` para a mesma ação. Scripts locais, sem handlers inline. Traduza textos da interface pelo mecanismo do projeto. Código, diagnósticos e identificadores em inglês.
- Até 30 KiB gzip de JS inicial somando todos os scripts e imports iniciais, incluindo HTMX. CSS até 20 KiB gzip. Registre bytes por rota com cache frio. Módulos opcionais sob demanda têm custo separado. Uma dependência pequena exige motivo, licença, tamanho e benefício demonstrado. Sem migração de stack, deploy ou CI/CD nesta etapa.

## 2. Tela de referência e comparação de comportamento

Comece por Equipe. Compare o [case da Otther](https://otther.co/works/abacate-pay) para composição, [shadcn](https://github.com/shadcn-ui/ui/tree/main/apps/v4/registry) para anatomia e [Radix](https://github.com/radix-ui/primitives/tree/main/packages/react) para foco e teclado. Observe o exemplo funcional, registre o que acontece em cada interação e crie teste equivalente. Registre URL, revisão, licença e adaptação se reutilizar código. Preserve a identidade do Estúdio.

| Jornada | Critério de conclusão |
|---|---|
| Equipe | Adicionar e editar em modal. Manter filtro, página, posição e foco. Ações por linha acessíveis pelo teclado |
| Clientes | Cadastrar em modal, ficha em gaveta. Voltar preserva busca e mês. Cliente criado fora do filtro recebe confirmação clara |
| Agenda | Clicar num horário abre gaveta com profissional, data e hora. Conflito preserva os campos e permite escolher outro horário |
| Financeiro | Venda em gaveta ou página para fluxo longo. Pagamento atualiza parcela, saldo e resumo afetado após confirmação |
| Campanhas e alertas | Prévia limitada com total real, tarefas paginadas. Abrir WhatsApp não comprova envio. Atualizar contador ao confirmar leitura |
| Painéis da clínica e admin | Revalidar projeção pendente sem trocar navegação. Separar escopos, inclusive nas rotas de fragmentos |

**Composição** — Sidebar inset, superfície sólida, título e uma ação principal por contexto. Crimson sólido para destaque, sem roxo. Use tokens existentes. Reduza bordas aninhadas. Valores monetários alinhados com `font-variant-numeric: tabular-nums`. Na lista densa, priorize nome, estado e próxima ação. No celular, mostre campos essenciais e uma ação acessível sem hover. Gaveta longa pode ocupar a tela. Teste teclado virtual, rolagem interna e rodapé sem ocultar o campo ativo. Respeite `prefers-reduced-motion`.

## 3. Modal, validação e preservação de contexto

Ponto de partida em `templates/pages/team.html`, `templates/fragments/team_fragments.html`, `team.go` e `assets/ui.js`. Reutilize os diálogos existentes em `templates/layout.html`. Nenhum modal por linha.

```html
<a href="/team/new" hx-get="/team/new"
   hx-target="#modal-dialog [data-dialog-body]"
   hx-swap="innerHTML">Add member</a>
```

Exemplo abreviado de resposta de sucesso em Go. Serializar o evento com o helper já existente. O alvo normal do POST é `#team-table` com `outerHTML`.

```go
// After commit, rebuild the list using the validated active filters.
w.Header().Set("HX-Trigger-After-Swap", `{"closeOverlay":{},"showToast":{"message":"Member added","kind":"success"}}`)
renderFragment(w, http.StatusOK, "team-table-oob", v)
```

1. Capture o acionador no clique antes da requisição. Guarde uma chave estável se o botão puder ser substituído. Nunca sobrescreva a origem durante a validação. Chame `showModal()` após inserir conteúdo, nomeie o diálogo e foque o campo inicial.
2. Envie o contexto ativo junto ao POST, por exemplo com `hx-include="#team-filters"` após atribuir esse ID ao formulário. Separe filtros de campos editáveis com nomes distintos. Para busca sensível use POST e corpo, sem histórico de PII. Revalide cursor, filtro e papel no servidor. Extraia uma função comum a `team` e `teamRenderTableSuccess`. Hoje o segundo recarrega todos os membros. Diferencie total e quantidade filtrada. Se a última linha desaparecer, retorne à página válida anterior.
3. Erro de campo 400/422 devolve o formulário com valores seguros, `HX-Retarget: #modal-dialog [data-dialog-body]` e `HX-Reswap: innerHTML`. Limite a liberação de swap em `htmx:beforeSwap` aos fragmentos conhecidos. Mostre erro junto ao campo com `aria-invalid` e `aria-describedby`. Foque o primeiro inválido, limpe segredos. Conflito 409 recebe mensagem específica. Nunca injete uma página inteira de erro no modal.
4. Sucesso devolve tabela e contador `hx-swap-oob`. Emita o evento de sucesso uma vez. Feche, restaure foco no botão atual ou no título da lista quando a linha sumir. Se usar `HX-Trigger-After-Swap`, teste que o emissor permanece no DOM até o evento. Preserve a posição sem saltos.
5. Escape, fechar e backdrop passam pela mesma política de descarte. Com alterações pendentes, intercepte `cancel` e peça confirmação. Falha de rede preserva dados e libera nova tentativa. Se a gravação foi confirmada e a atualização da lista falhou, informe isso e ofereça recarregar somente a lista.
6. Com JS indisponível, use página com formulário HTML, validação e POST seguido de 303 no sucesso. Autocomplete, atalhos e animações podem depender de JS.

## 4. Filtragem e histórico

Exemplo proposto para período público à sessão. O servidor entrega página completa com `#agenda-results`. Para retornar só o fragmento, mantenha o mesmo elemento raiz e configure a variação de resposta e privacidade segundo o projeto.

```html
<form action="/appointments" method="get" hx-get="/appointments"
      hx-trigger="change, submit" hx-sync="this:replace"
      hx-target="#agenda-results" hx-select="#agenda-results"
      hx-swap="outerHTML" hx-replace-url="true">
  <label for="day">Date</label>
  <input id="day" name="date" type="date">
  <button type="submit">Apply</button>
</form>
```

Confirme os nomes de parâmetros do handler. Trocar filtro invalida cursor. Use `replace` para mudanças transitórias, `push` para navegação deliberada. Teste Voltar/Avançar, reload, título e item ativo. Mantenha `hx-history="false"` para dados sensíveis. Busca de pessoa vai no corpo. Para digitação use debounce de 250–300 ms e cancelamento da leitura anterior. Nunca aplique `replace` como estratégia de segurança para escritas.

## 5. Combobox com respostas fora de ordem

Em `templates/components/combobox.html`, use um select funcional por padrão, com opção inicial vazia e busca paginada no servidor para chegar além dos 25 primeiros. O JS ativa a busca avançada após instalar os eventos. Haverá exatamente um campo habilitado chamado `client_id`. Esconder com CSS não exclui um campo do POST.

```html
<label data-fallback>Client
  <select name="client_id" required>
    <option value="">Select a client</option>
    {{range .AgendaClients}}<option value="{{.ID}}">{{.Name}}</option>{{end}}
  </select>
</label>
<div data-enhanced hidden>
  <label for="sale-client">Client</label>
  <input id="sale-client" role="combobox" aria-autocomplete="list"
         aria-controls="sale-options" aria-expanded="false" disabled>
  <input type="hidden" name="client_id" disabled>
  <div id="sale-options" role="listbox" hidden></div>
</div>
```

Use IDs únicos por instância. Prepare o componente antes de desabilitar a alternativa. Se houver seleção prévia, copie ID e rótulo. Exemplo de controle de concorrência dentro de uma instância, com `lookup` retornando os resultados, `render` atualizando as opções, `closeList` limpando a seleção visual e `showError` anunciando falhas. Integre ao código existente em vez de registrar duas buscas.

```js
function bindSearch(input, selected, lookup, render, closeList, showError) {
  let revision = 0, timer, request;
  function invalidate() {
    revision += 1;
    clearTimeout(timer);
    request?.abort();
    closeList();
  }
  function onInput() {
    invalidate();
    selected.value = "";
    input.setCustomValidity("Select a client from the list.");
    const current = revision;
    const query = input.value.trim();
    timer = setTimeout(async () => {
      const controller = new AbortController();
      request = controller;
      try {
        const data = await lookup(query, controller.signal);
        if (current === revision && input.isConnected) render(data);
      } catch (error) {
        if (error.name !== "AbortError" && current === revision) showError();
      }
    }, 300);
  }
  input.addEventListener("input", onInput);
  return {
    select(id, label) {
      invalidate();
      input.value = label;
      selected.value = String(id);
      input.setCustomValidity("");
    },
    dismiss: invalidate,
    destroy() {
      invalidate();
      input.removeEventListener("input", onInput);
    }
  };
}
```

- `lookup` usa POST local em `/clients/lookup`, verifica status, aplica as proteções da aplicação e limita cada página. Em erro de sessão trate autenticação. Ao paginar, valide revisão e cursor, bloqueie clique repetido e descarte resultados da busca anterior.
- Ao abrir, sincronize `aria-expanded`, `hidden` e `aria-controls`. Foco permanece no input. Setas movem `aria-activedescendant` e `aria-selected`. Enter confirma. Escape fecha primeiro a lista e só depois o diálogo. Separe “carregar mais” das opções do listbox. Anuncie quantidade e erro. Limpe a validade customizada também ao resetar o formulário.
- No servidor, recuse ID vazio, ambíguo, inválido ou de outra clínica. Teste digitar A, depois B, devolver B antes de A e confirmar B. Edite o texto após selecionar e exija nova seleção. Repita com dois componentes na página.

## 6. Dashboard que deixa de consultar quando fica pronto

Em `templates/pages/dashboard.html`, `dashboard.go` e equivalentes de admin, renderize um fragmento que substitui a si próprio. Exemplo com novos campos propostos no view model. `RefreshURL` é gerada no servidor para o período e escopo autorizados. `Poll` só é verdadeiro enquanto pendente e dentro do limite de tentativas.

```html
<section id="summary" aria-live="polite"
  {{if .Poll}}hx-get="{{.RefreshURL}}" hx-trigger="load delay:5s"
  hx-target="this" hx-swap="outerHTML" hx-sync="this:drop"{{end}}>
  {{if .Pending}}<p>Updating summary…</p>{{else}}
    {{template "ready-summary" .}}
  {{end}}
</section>
```

Cada resposta pendente agenda só a próxima leitura. Pronto remove o gatilho. Inclua tentativa limitada na URL ou controle local, com recuo e botão manual ao atingir o limite. Falha HTTP sem swap também precisa liberar nova tentativa manual. Suspenda em aba oculta, retome ao voltar e invalide respostas de outro mês. Nunca recalcule o histórico no GET. Mostre horário da última atualização e atraso. Teste pendente → pronto, pendente → timeout, erro e troca de mês em voo. Conte requisições após ficar pronto.

## 7. Integridade financeira e processamento assíncrono

Em `internal/platform/web/billing.go` e `internal/billing/store.go`, cubra criação de venda, pagamento, devolução e uso de pacote. Rejeite chave ausente ou inválida no HTTP antes da escrita. Use o formato já emitido de 32 dígitos hexadecimais. Uma tentativa com resultado desconhecido deve repetir a mesma intenção e chave. Uma nova operação recebe nova chave. Desabilitar o botão ajuda a UX.

**Exemplo transacional para pagamento integral**, em pseudocódigo. Respeite a ordem de bloqueios do domínio.

```text
authorize actor and clinic
validate key and canonical payload
begin transaction
  lock installment and sale within clinic
  read payment by clinic and key again after lock
  if found with matching hash -> return original result
  if found with different hash -> return IDEMPOTENCY_CONFLICT
  validate current balance
  update installment and insert payment with unique key
commit
```

Garanta rollback em toda saída antecipada. Em corrida entre recursos distintos com a mesma chave, reverta a transação que perdeu, confirme qual restrição falhou e releia o vencedor fora da transação abortada. Compare o hash antes de devolver o resultado. Não converta todo erro de unicidade em sucesso. Teste duas conexões sincronizadas, duas respostas compatíveis, um pagamento e saldo correto. Repita com payload divergente e valide 409 sem segunda gravação.

Em `internal/campaigns/store.go` e `cmd/web/worker.go`, simule interrupção após lote confirmado. Se o ciclo de 20 s impedir progresso, grave o último ID por ocorrência junto com o lote na mesma transação. Use ordem estável, inserção em conjunto e unicidade existente. Marque `materialized_at` apenas na conclusão, inclusive com zero elegíveis. Teste 501 e 10 mil clientes, retomada e outra clínica aguardando. Meça antes de adicionar infraestrutura.

## 8. Evidência necessária para aceite

No `tests/browser/e2e.py`, use Playwright com servidor real e banco descartável. Exemplo após envio válido com e-mail único e lista sem filtro. `opener` é um Locator reavaliável. Prepare dados antes da jornada.

```python
from playwright.sync_api import expect

expect(page.locator("#modal-dialog")).to_be_hidden()
table = page.locator("#team-table")
expect(table.get_by_text(email, exact=True)).to_have_count(1)
expect(page.locator("#team-count")).to_have_text(str(before + 1))
expect(opener).to_be_focused()
page.reload()
expect(table.get_by_text(email, exact=True)).to_have_count(1)
```

| Cenário | Prova mínima |
|---|---|
| Modal inválido | Erro associado, foco correto, e-mail preservado, senha limpa, contador intacto |
| Filtro ativo | Editar linha que deixa de atender ao filtro. Linha some, filtro e URL continuam coerentes |
| Sem JS | Concluir agendamento e venda, verificar ID e persistência. GET 200 sozinho só prova abertura |
| Rede instável | Atrasar resposta, simular 500 e repetir. Nenhum falso sucesso ou duplicação |
| Visual | Dados fictícios em banco isolado. Vazio, cheio, nomes longos, dinheiro, erros e modal aberto. Capturas antes/depois em 320, 390, 768 e 1440 px, claro/escuro, teclado e zoom 200% |
| Desempenho | Separar leitura SQL, HTTP autenticado e intervalo escrita → projeção visível. Seguir [DASHBOARDS.md](DASHBOARDS.md) para carga e metas |

Comece pelo teste que falha. Registre RED, GREEN, refatoração, commit testado, comandos e limites do ambiente. Evite sleeps fixos e asserções sobre o HTML inteiro. Faça revisão humana das capturas. Atualize os relatórios apenas com medições reproduzidas e identifique explicitamente o que continua pendente.
