# Prompt para a próxima implementação

Copie a partir da linha seguinte ou peça ao agente que execute este arquivo.

---

Leia [Correções críticas](CORRECOES_CRITICAS.md) antes de implementar. O registro explica as decisões posteriores a 4f7cb86 e os testes que precisam continuar passando. Trate os itens anteriores já corrigidos como regressões a verificar.

Leia [AGENTS.md](../AGENTS.md), o [checklist](ROADMAP.md) e os contratos vinculados. Confirme a HEAD, o estado da árvore, o baseline e o isolamento entre clínicas. Trabalhe no ID indicado pelo responsável. Na ausência de indicação, escolha o primeiro item P0 aplicável ainda aberto. Confira [os resultados do último ciclo](TEST_REPORT.md#r022). R01.5 aguarda as decisões de R04.9. Entregue uma fatia funcional por vez.

## Próxima entrega sugerida · R02.5

Implemente convites por caso, aceite e transferência de responsabilidade. Hoje a ação share concede acesso imediatamente. Comece com um teste mostrando que uma pessoa convidada não pode abrir o caso antes do aceite. Mantenha o escopo da clínica e da sessão no servidor. Defina como preservar atribuições legítimas existentes sem transformar convites pendentes em acessos.

Teste uma cliente com dois casos e três profissionais. Dê leitura em apenas um caso e verifique HTML, questionários, URLs diretas e mídia privada. Teste revogação simultânea a uma escrita e aceite repetido. Na transferência mantenha uma única responsável, preserve autoria histórica e faça a transição em uma transação auditada. Não transfira ou revele rascunhos privados da profissional anterior. Preserve a restrição do módulo a dados fictícios. Não envie convites externos reais.

Consulte [o roteiro clínico](CARE_LOCAL.md). Reexecute TestPrivateIntakeDraft, TestDraftVisitLifecycle, TestQuestionnaireVersions, TestCareJourney e TestCareBrowser, incluindo o caminho sem JavaScript.

## Método e evidências

1. Antes de editar, identifique o contrato, as permissões, as consultas e os componentes existentes. Reproduza a lacuna com teste que falha pelo motivo esperado. Implemente e refatore com o teste verde.
2. Siga [INTERACOES.md](INTERACOES.md). Use Go, PostgreSQL, HTMX, JS modular e Sass por componente. Preserve inglês no código e nos diagnósticos, português na interface, temas claro e escuro, CSS até 20 KiB gzip e JS inicial até 30 KiB gzip.
3. Execute a matriz aplicável de [TESTING.md](TESTING.md) com banco descartável e dados sintéticos. Registre autorização negativa, concorrência, testes com e sem JS e consultas efetivamente medidas. Preserve os testes de regressão de [correções críticas](CORRECOES_CRITICAS.md).
4. Vincule o ID à evidência e atualize [ROADMAP.md](ROADMAP.md). Deixe aberto o item parcial ou bloqueado, explique o motivo e indique a próxima ação. Não altere os relatórios históricos como se fossem novas medições.

Sem deploy, publicação externa automática, CI/CD novo, disparos reais ou dados de clientes reais.
