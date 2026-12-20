# Registro de manutenção após 4f7cb86

20 de dezembro de 2026 · Leia antes de alterar filtros, formulários ou testes. Compare o comportamento atual com esta matriz e reproduza a falha antes de reabrir um item. As capturas de before/after da rodada anterior são históricas.

## Decisões e riscos de regressão

| Local | Por que mudou | Como conferir |
|---|---|---|
| Equipe · team.go e team_fragments.html | O checkbox fixo de operação reativava acesso depois de um erro. Somente o GET inicial sugere operação. Nos erros de criação e edição, devolver os papéis submetidos, inclusive a seleção vazia. O servidor continua decidindo se são válidos. Nunca repopular senha. | Desmarcar tudo e salvar. Depois enviar e-mail inválido com financeiro como único papel. Conferir o estado dos três campos e a ausência da senha. |
| Equipe · POST /team/search | A busca de e-mail em GET com substituição da URL inseria dados pessoais no histórico. A busca lê o texto somente do corpo. Formulários de mutação também enviam os filtros ativos. | O endereço permanece /team. Conferir POST sem query e editar um membro que deixe de atender ao filtro. Nunca registrar corpos com dados pessoais. |
| Agenda · agenda.html | A lista mudava mas as URLs do cabeçalho continuavam no dia anterior. A troca também atualiza #agenda-header com hx-select-oob. O link HTML e o HTMX carregam data, profissional e modo. | Filtrar sem navegar, abrir criação e verificar campos reais, inclusive filter_view=week. Testar anterior, próximo e voltar. |
| Financeiro · billing_fragments.html | O botão de venda fica fora do bloco da tabela. Incluir #billing-header na mesma resposta evita perder mês e profissional ao salvar. O mês do filtro não define a data contábil da venda. | Mudar mês, abrir venda e conferir filter_month. |
| Clientes · clients.html | O corte mensal e o aviso futuro ficavam na tela anterior. #clients-header e #clients-period-notice acompanham os resultados. O contêiner do aviso existe mesmo vazio para permitir inclusão e remoção. | Ir para mês futuro e voltar. Conferir cabeçalho e aviso nas duas trocas. |
| Formulários em página inteira · layout.html | Havia ações HTMX mirando tabelas ausentes quando a rota era aberta diretamente. A página autônoma usa submit HTML e link de retorno. O fragmento mantém o modal e os alvos HTMX. | Abrir link diretamente, cancelar e repetir a operação a partir da lista. |

**Regra para a próxima IA** — Antes de escolher hx-target, liste tudo que depende do filtro, incluindo links de criação, paginação, resumo e mensagens condicionais. hx-select-oob precisa encontrar o elemento na resposta e no documento atual. Se passar a retornar apenas fragmentos, envie também os alvos associados. Preserve foco e valores do formulário de filtro.

## Seleção de cliente sem JavaScript

POST /appointments/new e POST /sales/new apenas pesquisam clientes ativos. O formulário de busca mantém os parâmetros de contexto da URL e envia texto e cursor no corpo. A consulta reutiliza ListPage, limita 25 registros e valida o cursor por clínica, função, busca e ordenação. Os botões de paginação repetem a última busca confirmada. Uma busca nova começa na primeira página.

A pesquisa HTML recarrega a página de criação. Escolha o cliente antes de preencher outros campos. As operações que gravam continuam em POST /appointments e POST /sales. Exija um único client_id. Mantenha o select funcional até o combobox assumir o controle. Nunca carregue o cadastro inteiro para paginar no navegador.

## Evidência e repetição

Os testes iniciais acusaram seleção indevida de operação, perda da escolha de financeiro, HTTP 404 na pesquisa de equipe e 405 nas duas rotas de pesquisa HTML. TestTeamReferenceScreenFlows e TestClientComboboxLookup2000ClientsAndCrossClinicGuard cobrem essas regressões. O segundo também verifica o cliente 2000 e isolamento entre clínicas.

Execute a partir da raiz com TEST_DATABASE_URL apontando para PostgreSQL descartável. A suíte cria e remove schemas. Nunca use uma base de produção. Para RUN_BROWSER, disponibilize python3 com Playwright e Chromium instalado. CHROMIUM_PATH permite informar um binário local. Cada teste opcional precisa ser ativado explicitamente.

```sh
go vet ./...
go build ./...
go test -race -count=1 -shuffle=on ./...
RUN_BROWSER=1 go test -v -count=1 -timeout=4m ./internal/platform/web -run '^TestBrowserAcceptance$'
RUN_SCALE_BENCH=1 go test -v -count=1 -timeout=15m ./internal/platform/web -run '^TestScaleHTTPAndProjectionBenchmarks$'
```

TestBrowserAcceptance cria uma clínica, dois profissionais, um serviço e 150 clientes fictícios. Os testes validam o cliente 0140 no navegador e consultam o PostgreSQL ao final. O controle do worker só existe no teste em loopback. A jornada verifica a transição de pendente para o faturamento correto e observa se o navegador deixa de consultar. O benchmark separado usa relógio independente. Veja [método e medições](PERFORMANCE_REPORT.md) e [resultado da suíte](TEST_REPORT.md).

## Próxima entrega

1. Revalidar teclado, leitor de tela e zoom real de 200%. A largura de 720 px prova apenas redistribuição do layout.
2. Projetar agenda visual diária/semanal mantendo lista acessível. Preservar data, profissional e modo. Só então generalizar o padrão para catálogo, campanhas e modelos.
3. Em carga prolongada, medir a fila concorrente com mensageria e campanhas e comparar custo de escrita com e sem worker. Separar tempo de HTTP, persistência da projeção e pintura no navegador. Verificar o valor exibido, nunca somente o status HTTP.

## Revisão após 02e75d7

Ao entrar pela barra lateral, os 26 links de horário da primeira coluna ocupavam uma única posição vertical. O acesso direto funcionava porque carregava o script do cabeçalho. A navegação HTMX substitui apenas o conteúdo do shell. Mantenha a inicialização da agenda na entrada compartilhada e libere o relógio ao sair. O teste deve entrar pela barra lateral sem recarregar o documento e medir as posições reais. Contar links no HTML não detecta sobreposição.

- Sem JavaScript ou antes da inicialização da grade, mostre a lista cronológica com ações. Confira com um atendimento existente. O relógio usa a data da clínica, inclusive quando o navegador está em outro fuso.
- Separe a profissional do novo atendimento do filtro da lista. Abrir uma coluna em “Todas” deve preencher o formulário e manter “Todas” como contexto de retorno.
- Use a altura mínima apenas na distribuição visual das faixas. Preserve horários reais para disponibilidade e persistência. Não ofereça inícios ocupados nem criação em colunas arquivadas. A validação do intervalo completo continua no servidor.
- Ao incluir um módulo estático, revise a lista no benchmark HTTP e o orçamento comprimido. Registre as medições da rodada sem substituir os dados históricos.
- Para reproduzir os testes e inspecionar as capturas, veja [UI_ACCEPTANCE.md](UI_ACCEPTANCE.md). A próxima rodada deve incluir sobreposição visual com vários profissionais, mudança de dia no fuso da clínica e uso por teclado com zoom.

## Revisão após 7edde34

- A grade cheia escondia praticamente todo o nome nos blocos curtos. Em faixas paralelas, separe horário e nome em duas linhas dentro dos 36 px. O detalhe continua acessível pelo teclado. No celular, reserve uma linha inteira para o nome e permita quebra.
- O menu lateral fechado aparecia sobre os indicadores durante a mudança de largura. Oculte-o de imediato, anime só a abertura e sincronize o estado com a mesma media query de 54rem usada pelo Sass. Ao fechar, remova o estado inerte do conteúdo e restaure o foco. Com JavaScript indisponível, mantenha os links na faixa horizontal.
- O dashboard usa os indicadores existentes. Não adicione consultas, séries fictícias ou percentuais estimados para preencher os cartões. As capturas do painel pronto dependem da execução do worker.
- Uma tolerância de 0,1% deixava passar o botão Fechar no desktop. Confira a regressão por imagem e a asserção específica do botão. Consulte [UI_ACCEPTANCE.md](UI_ACCEPTANCE.md) antes de atualizar as referências.
