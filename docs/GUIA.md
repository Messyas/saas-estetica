# Engenharia de interface do CRM

Proposta inicial • 19/12/2026 • O [contrato consolidado](DESIGN_SYSTEM.md) e os [requisitos do MVP](MVP.md) esclarecem a implementação futura. • Consulte [o catálogo](COMPONENTES.md) e abra [a amostra visual](amostra.html) no navegador.

## 1. O que aproveitar do material de referência

| Decisão | Aplicação |
|---|---|
| Adotar | Go em monólito modular, ServeMux, templates no módulo, arquivos embutidos, injeção no main e páginas renderizadas no servidor. |
| Adaptar | Passar ao template uma estrutura pequena com campos de apresentação. Impede que o HTML dependa de toda a entidade do banco. |
| Adaptar | Usar HTMX em filtros e edições. Ativar hx-boost apenas nos links testados. Formulários continuam com action e method. |
| Adiar | templ se erros de refatoração de templates se tornarem recorrentes. SSE se a agenda realmente exigir atualização simultânea. Drag and drop só com alternativa por teclado. |
| Evitar | Duplicar o frontend em outro servidor, executar build de JS para cada tela ou introduzir estado global no navegador. |

A versão do Go está em go.mod. O [mapa de pastas](ESTRUTURA.md) descreve o código atual. Go incorpora templates e assets, renderiza em buffer e aplica escape contextual. O layout central chama componentes e telas nomeadas. O SCSS é compilado antes do build Go e apenas o CSS resultante é servido. Essa decisão mantém o mesmo ambiente de execução.

## 2. Como estudar e adaptar um componente

1. Começar pela tarefa real. Para a lista de clientes, identificar cabeçalho, busca, tabela, estado de compra e ação de abrir ficha.
2. Abrir os dois códigos no catálogo. Extrair anatomia, variantes, estados, semântica e teclado. Identificar o que React, Radix ou scripts auxiliares fazem implicitamente.
3. Escolher uma primitiva HTML. Transferir a hierarquia visual para CSS local. JSX, atributos de templ, classes Tailwind e chamadas a utilitários externos não funcionam diretamente em html/template.
4. Implementar o menor contrato útil. Usar valores fechados para variantes. Separar estrutura visual compartilhada de textos e decisões de domínio.
5. Comparar nos mesmos tamanhos de tela. Conferir conteúdo longo, zoom a 200%, teclado e falhas da rede. Registrar caminho local e testes no catálogo assim que existir implementação.
6. Se incorporar código ou partes substanciais, guardar licença e copyright em THIRD_PARTY_NOTICES, com repositório, SHA, caminho, adaptação e destino. Conferir separadamente ícones, fontes e dependências. Não copiar marcas, dados de clientes ou telas proprietárias.

### Exemplo de tradução para html/template

O componente de status recebe um texto e o exibe com escape contextual. A regra visual fica em scss/components/_badge.scss.

```html
{{define "badge"}}
<span class="badge" data-state="{{.}}">{{stateLabel .}}</span>
{{end}}
```

Estados desconhecidos ficam neutros. Mantenha o texto visível em todos os temas.

## 3. Contrato de navegação

| Situação | Resposta e teste |
|---|---|
| GET /clients direto, F5 ou restauração de histórico | Documento completo com título e main. Se HX-History-Restore-Request for true, priorizar documento completo. |
| GET /clients com HX-Request e alvo client-results | Apenas miolo da lista para innerHTML. Manter o campo de busca fora do alvo. Alvo imprevisto não escolhe template arbitrário. |
| Filtros | Usar formulário com botão, hx-trigger="input changed delay:300ms, submit" e hx-sync="this:replace". Testar resultados fora de ordem. Só persistir filtros não sensíveis na URL. Busca pessoal deve usar formulário POST protegido sem histórico de URL. |
| Editar cliente | Link para página completa. Com JS, carregar formulário em diálogo nativo e chamar showModal() após inserção. Erro mantém valores e foco. Escape fecha e devolve foco à origem. |
| POST válido | Gravar em transação. Sem HTMX, redirecionar com 303. Com HTMX, atualizar o alvo e usar hx-swap-oob para contagem e aviso se necessário. Fechar diálogo só após sucesso. |
| Validação inválida | Convenção HTML do MVP, retornar 200 com formulário e erros associados. Se o projeto usar 422, configurar e testar o swap explicitamente no HTMX 2. |
| Sessão expirada ou falha | Redirecionar a janela para login com HX-Redirect em resposta sem 3xx quando aplicável. Exibir falha de rede e permitir nova tentativa sem duplicar a operação. |

Para HTML autenticado usar Cache-Control private, no-store e hx-history="false" no documento. Desabilitar historyRestoreAsHxRequest quando a rota usa HX-Request para separar representações. Variar por HX-Request, HX-Target e HX-History-Restore-Request quando a representação depender deles. Não armazenar HTML privado no CDN. Aplicar proteção CSRF às escritas e testar requisições entre origens. Consultar [HTMX](https://htmx.org/docs/) e [diálogos acessíveis](https://www.w3.org/WAI/ARIA/apg/patterns/dialog-modal/).

## 4. Design System • Superfície, interação e inclusão

A tarefa principal é encontrar uma pessoa, entender a situação dela e agir com segurança. A interface deve manter a lista e seus filtros enquanto a profissional consulta a ficha. A mesma informação precisa ser compreensível no balcão, no celular e com ampliação de texto.

### Referências e decisões

| Evidência pública | O que aproveitar |
|---|---|
| [AbacatePay • tela de clientes](https://www.abacatepay.com/blog/Q2W526) | Lista com detalhes da pessoa selecionada. Preservar posição, busca e seleção ao fechar. |
| [Linear • atualização da interface](https://linear.app/changelog/2026-03-12-ui-refresh) | Reduzir a ênfase da navegação para destacar o trabalho atual. Preservar contraste dos rótulos. |
| [shadcn/ui • SidebarInset](https://ui.shadcn.com/docs/components/base/sidebar) | Navegação no fundo neutro e conteúdo em uma superfície interna. |
| [Vercel Geist • Sheet](https://vercel.com/geist/sheet) | Painel de detalhes com margens e cantos discretos, ancorado à borda. |

São exemplos de soluções publicadas. A seleção não mede participação de mercado. Os valores abaixo são escolhas do CRM, salvo os critérios identificados da WCAG.

### Anatomia da tela

1. **Estrutura externa.** Fundo gelo, navegação lateral de 14rem com ícone e texto. No modo recolhido, manter nome acessível e dica visível ao foco e ao passar o ponteiro. O botão de recolher expõe aria-expanded. Reservar um único main por documento.
2. **Superfície de trabalho.** Fundo sólido, margem de 12–16 px, raio de 12–16 px, borda decorativa de 1 px e sombra difusa. Usar min-inline-size: 0 no filho do grid. Evitar caixas empilhadas dentro de caixas. Reduzir margens no celular.
3. **Cabeçalho interno.** Altura mínima de 3.5rem (56 px em tamanho padrão). Caminho e h1 no início, busca visível e uma ação principal no fim. Permitir quebra. Fixar com sticky apenas quando houver espaço vertical. Usar scroll-padding e verificar o foco ao navegar em ambas as direções.
4. **Corpo.** Uma rolagem vertical principal. Largura útil de até 80rem para o painel e 42rem para formulário simples. Espaçamento lateral fluido entre 1rem e 2rem. Não comprimir tabelas ou formulários para comportar uma barra lateral.

### Tokens e uso de cor

A proporção 90/8/2 é uma orientação visual aproximada. Predominam neutros, com verde-lima sólido para a ação ou seleção e cores semânticas pontuais para estados. Evitar medir porcentagens de pixels. A acessibilidade tem prioridade.

A fonte de verdade para cores, espaçamentos e pontos de quebra é [o módulo de tokens](../internal/platform/web/scss/base/_tokens.scss). Use --primary para a ação principal, --accent para links e foco, --surface para leitura e --canvas para o fundo geral. O tema inicial segue prefers-color-scheme e o botão guarda a escolha localmente. Diferencie ações destrutivas com rótulos explícitos. Evite gradientes.

Fonte do sistema. Corpo 1rem, legendas 0.875rem, título 1.75rem, altura de linha 1.5. Escala de espaços em rem equivalente a 4, 8, 12, 16, 24 e 32 px. Controles com raio de 8 px e alvo preferencial de 44 × 44 px.

### Comportamento por contexto

| Tarefa | Desktop | Celular |
|---|---|---|
| Navegar | Sidebar retrátil e busca visível. Ctrl+K ou Cmd+K opcional, sem interceptar digitação. | Quatro destinos propostos, Agenda, Clientes, Caixa e Início. Menu para campanhas, alertas e ajustes. Reservar safe-area-inset-bottom. Se o texto não couber, trocar a barra por menu com rótulos completos. |
| Consultar ficha | Painel no fim do eixo horizontal, em torno de 40–60% da largura, com limite confortável. | Painel inferior para consulta curta, página inteira com Voltar para edição longa. Fechar por botão e Escape. Nenhuma ação depende de arrastar. |
| Encontrar cliente | Cabeçalho fixo quando couber, busca com espera de 300 ms, filtros removíveis com nome e ação por linha. | Uma ficha por linha, com nome, presença, compra e valor. Ação Ver ficha. Manter relações entre rótulos e valores no leitor de tela. |
| Ler indicadores | Um a três indicadores com período e unidade. Minigráfico opcional com resumo textual. | Empilhar em ordem de importância. Não esconder totais essenciais em carrossel. |
| Entender retorno | Esqueleto do tamanho do conteúdo em esperas perceptíveis. Mensagem breve em role=status. | Evitar sobrepor teclado, barra inferior e botão Salvar. Erro persistente perto do campo e nova tentativa. |

Distinguir “Nenhum cliente cadastrado” com ação “Cadastrar cliente” de “Nenhum resultado” com ação “Limpar filtros”. Durante envio, mostrar “Salvando…”, impedir repetição e restaurar o botão após erro. Proteger a operação também no servidor. Uma confirmação financeira precisa continuar consultável após o aviso desaparecer.

### Critérios de acessibilidade e localização

Meta de [WCAG 2.2 AA](https://www.w3.org/TR/WCAG22/). Estes testes cobrem parte dos critérios e não constituem certificação.

- **1.4.3 e 1.4.11.** Contraste de texto comum de pelo menos 4,5:1 e texto grande de 3:1. Para informação visual necessária à identificação de controles, estados e gráficos, 3:1 contra cores adjacentes. Bordas puramente decorativas têm outra função.
- **2.4.7, 2.4.11 e 2.5.8.** Foco visível e nunca totalmente encoberto por conteúdo do autor. O projeto busca deixá-lo integralmente visível. Alvos de pelo menos 24 × 24 px CSS, consideradas as exceções da norma. Preferir 44 × 44 px para uso confortável.
- **1.4.4 e 1.4.10.** Ampliar texto a 200% e testar refluxo a 320 px CSS sem rolagem horizontal da página. Se a grade exigir duas dimensões, conter a rolagem nela e oferecer visualização em lista.
- **Linguagem e entrada.** Usar label visível, ajuda persistente, erros associados e verbo específico, como “Salvar alteração”. Reforçar estados com símbolo e texto. Permitir Tab, Shift+Tab, Enter e Escape. Respeitar prefers-reduced-motion.
- **Idioma e direção.** Declarar lang e dir. Usar margin-inline-start, padding-block, inset-inline-end e text-align: start. Em nomes mistos, usar bdi ou dir=auto. Espelhar setas direcionais quando apropriado. Testar RTL e traduções 30–50% mais longas, incluindo botões e abas.
- **Dados.** Aceitar nome único e diferentes ordens de sobrenomes. Separar idioma de exibição, moeda da transação e fuso da clínica. R$ 1.000,50 pode aparecer como BRL 1,000.50 em outra localidade sem conversão monetária. Usar datas inequívocas. Ver [nomes pessoais no W3C](https://www.w3.org/International/questions/qa-personal-names).
- **Validação com pessoas.** Pedir a profissionais com diferentes idades e experiências digitais que encontrem uma cliente sem compra, verifiquem um saldo e voltem à lista. Observar hesitações e erros sem ensinar o caminho. Registrar barreiras antes de alterar o fluxo.

### Aplicação em Go e HTMX

Compor layout e navegação uma vez. Manter os alvos client-results, client-detail e feedback estáveis. Durante a busca, substituir só o conteúdo de client-results. Após salvar, atualizar a lista e enviar o resumo e o aviso por hx-swap-oob quando necessário. Manter a região role=status montada. Se o botão de origem tiver sido substituído, devolver o foco ao novo botão da mesma linha ou ao título da lista. Evitar clonar IDs entre cartões e tabela.

Escrever os módulos Sass/SCSS com propriedades personalizadas, media queries e, quando útil, container queries. Embutir no binário Go. A amostra local demonstra parte dos padrões com dados fictícios e JavaScript simples. Os dois atalhos da demonstração apontam para seções da página. A navegação definitiva depende dos módulos do CRM.

Meta inicial por primeira visita, com compressão e sem dados de clientes ou imagens, de até 30 KiB de JS incluindo HTMX e 20 KiB de CSS. Medir no painel Network com cache desativado. Revisar qualquer aumento antes de adicionar pacotes. Paginar a tabela no servidor, preferindo cursor/keyset, e carregar detalhes sob demanda conforme [TABLES.md](TABLES.md). Carregar gráficos apenas quando necessários.

## 5. Critérios específicos do SaaS

- Agenda separa agendado, compareceu, faltou e cancelado. Mostrar hora local da clínica. Um pacote de R$ 600 usado em três sessões gera uma venda.
- Clientes mostram presença, compra e saldo separadamente. Em março, venda de R$ 600 com baixa de R$ 200 resulta em R$ 400 em aberto. Usar centavos inteiros e formatar em pt-BR.
- Campanhas conferem elegibilidade novamente antes do contato. Abrir WhatsApp difere de marcar envio manual. Não inferir leitura. E-mail automático deve impedir duplicidade. Não automatizar WhatsApp nem Telegram no MVP.
- Infraestrutura proposta com Go e PostgreSQL na Oracle ARM, Cloudflare Tunnel e cache apenas de estáticos públicos. Verificar ARM64, logs sem dados pessoais, backup externo restaurável e monitor independente. Nenhuma franquia de preço é garantia permanente.

## 6. Pedido reutilizável para a IA

> Leia AGENTS.md e o catálogo. Implemente a lista de clientes do mês. Antes de alterar, identifique o que existe e as lacunas. Reutilize tabela, badge e botão. Separe comparecimento de compra. Entregue página completa e fragmento, com estado vazio, erro e carregamento. Não adicione dependências. Verifique filtros, retorno pelo navegador e isolamento entre clínicas. Informe o que testou e o que ficou sem validação.

## 7. Revisão de UI inspirada no [case Otther / AbacatePay](https://otther.co/works/abacate-pay)

Esta revisão tem prioridade sobre os exemplos anteriores de navegação e composição. A tela inicial é a agenda. Clientes e financeiro continuam no roteiro. A demonstração independente mostra horários fictícios e dois atalhos locais. O painel autenticado mostra o estado vazio e o acesso à conta.

| Camada | Contrato aplicado |
|---|---|
| Fundamentos | Verde-lima sólido, fundo neutro, dois temas, texto legível, raios de 10 a 16 px e ícones SVG lineares. Pétalas em CSS são decorativas e ficam fora da área de leitura. |
| Componentes | Navegação recolhível, botão de tema, indicador, filtro, horário, selo e mensagem de lista vazia. Cor sempre acompanhada de texto. |
| Padrões | Tema junto à identificação da clínica, filtros junto da lista e duas métricas secundárias. A lista vira blocos por horário em telas pequenas. Evitar números inventados quando não houver fonte de dados. |
| Telas | Login, agenda e conta compartilham estilos e estrutura. No celular os dois destinos ficam no topo enquanto o produto tem poucos módulos. |

### Estados a modelar antes do CRUD

| Situação | Ação a oferecer futuramente | Efeito esperado |
|---|---|---|
| Agendado | Confirmar ou reagendar | Reserva o horário |
| Confirmado | Registrar chegada | Mantém a reserva |
| Aguardando | Iniciar atendimento | Registra presença |
| Em atendimento | Finalizar | Registra início |
| Finalizado | Consultar ficha ou registrar venda | Não gera cobrança automática |
| Cancelado | Criar nova reserva | Libera horário |
| Não compareceu | Oferecer retorno | Registra ausência |
| Reagendado | Abrir nova reserva | Preserva histórico e libera horário anterior |

A enumeração descreve regras propostas. A demo permite filtrar esses estados. Cada transição futura precisa de teste de permissão por clínica, repetição da ação e resposta inválida antes da implementação. Para gerar a amostra a partir do mesmo template, execute `EXPORT_DEMO=1 go test -count=1 ./internal/platform/web -run TestDemo`.
