# Prompt para a próxima implementação

Copie a partir da linha seguinte ou peça ao agente que execute este arquivo.

---

Leia [Correções críticas](CORRECOES_CRITICAS.md) antes de implementar. O registro explica as decisões posteriores a 4f7cb86 e os testes que precisam continuar passando. Trate os itens anteriores já corrigidos como regressões a verificar.

Atue como engenheiro sênior de produto, Go/PostgreSQL e frontend acessível no Messyas/saas-estetica. Implemente as correções no código e comprove o resultado no navegador. Leia AGENTS.md e docs/INTERACOES.md integralmente, siga os documentos vinculados e compare a branch atual com o registro das correções críticas. Preserve mudanças existentes. Reproduza antes de alterar. Entregue código funcional, testes e evidências. Continue pelas etapas sem parar na elaboração de um plano.

**JavaScript está autorizado e é esperado.** Queremos a fluidez das boas SPAs usando Go, html/template, HTMX local, JavaScript modular e SCSS por componente. Evite frameworks pesados. Mantenha 30 KiB gzip de JS inicial e 20 KiB de CSS. Use inglês para código e diagnósticos, textos de interface localizados. Mantenha desenvolvimento local, sem deploy, CI/CD novo, disparos reais ou dados pessoais em capturas.

1. Registre SHA, status da árvore e baseline. Suba o projeto com banco descartável. Inspecione rotas, componentes, assets e testes reais. Crie dados fictícios representativos. Capture o antes com listas preenchidas. Para cada problema, escreva um teste de comportamento, observe a falha correta, implemente e refatore com o teste verde.
2. Corrija os riscos de integridade da seção 7. Exija chaves financeiras, prove repetição concorrente de pagamento integral e conflito de payload. Verifique retomada de campanhas após timeout. Preserve isolamento entre clínicas, permissões, CSRF e logs seguros.
3. Faça Equipe ser a tela de referência. Compare composição com Otther/AbacatePay e comportamento com shadcn e Radix. Registre referência, decisão e teste por componente em docs/UI_ENGINEERING.md. Implemente modal de criação e edição, validação que preserva o formulário, menu acessível, foco restaurado, confirmação de descarte, feedback e filtros persistentes. Confira o resultado em navegador antes de generalizar.
4. Reaproveite os componentes em Clientes, Agenda e Financeiro. A ação principal abre a tarefa diretamente. Preserve contexto e atualize apenas regiões dependentes. Implemente a busca paginada com teclado, descarte de respostas antigas e seleção válida. Prove que agendamento e venda funcionam também pela alternativa HTML. Revise campanhas, alertas, catálogo, modelos e administração para eliminar inconsistências equivalentes.
5. Atualize painéis da clínica e do administrador enquanto as projeções estiverem pendentes. Prove que as consultas param. Meça HTTP, SQL e atraso de consolidação separadamente. Respeite a carga definida em docs/DASHBOARDS.md.
6. Execute testes Go com PostgreSQL, concorrência e race detector quando disponível, build SCSS, Playwright real, acessibilidade e orçamento de assets. Cubra a matriz da seção 8, reveja as capturas e corrija regressões. Use asserts específicos e sincronização por estado. Não aceite apenas presença de atributos, GET 200, espera fixa ou busca de texto na página inteira.
7. Atualize docs/REFACTORING_STATUS.md, docs/TEST_REPORT.md e docs/PERFORMANCE_REPORT.md com resultados reais. Entregue uma tabela por achado com causa, arquivos, teste, resultado e pendência. Inclua comandos, capturas antes/depois, métricas e limitações. Diferencie implementado, verificado, bloqueado e pendente. Se faltar alguma ferramenta, prossiga com as etapas independentes e registre exatamente o que ficou sem prova.

A prioridade visual é reduzir o esforço das tarefas diárias no celular e no desktop. Preserve os temas claro e escuro, crimson sóbrio, superfícies limpas, legibilidade e hierarquia. Um fluxo só está pronto quando abrir, editar, errar, recuperar, salvar e voltar funcionam com dados representativos.
