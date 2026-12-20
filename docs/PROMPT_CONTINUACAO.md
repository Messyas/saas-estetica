# Prompt para a próxima implementação

Copie a partir da linha seguinte ou peça ao agente que execute este arquivo.

---

Leia [Correções críticas](CORRECOES_CRITICAS.md) antes de implementar. O registro explica as decisões posteriores a 4f7cb86 e os testes que precisam continuar passando. Trate os itens anteriores já corrigidos como regressões a verificar.

Leia [AGENTS.md](../AGENTS.md), o [checklist](ROADMAP.md) e os contratos vinculados. Confirme a HEAD, o estado da árvore, o baseline e o isolamento entre clínicas. Trabalhe no ID indicado pelo responsável. Na ausência de indicação, escolha o primeiro item P0 aplicável ainda aberto. Confira as evidências de R01.1 e R01.2 e avance para R01.3 se continuar pendente. Entregue uma fatia funcional por vez.

## Próxima entrega sugerida · R01.3

Implemente a linha do tempo da cliente como seção sob demanda. Consulte a [navegação existente](MVP.md#central-da-cliente) e [paginação](TABLES.md). Comece pelos eventos operacionais e por vendas e baixas autorizadas. Mantenha os registros clínicos no prontuário. Não replique notas, fotos, documentos ou motivos clínicos no histórico comercial.

Prove a ordenação determinística quando origens diferentes têm o mesmo horário e ID numérico. Aplique permissões antes da paginação. Vincule o cursor à clínica, cliente, filtros, direção e escopo de acesso. Verifique revogação entre páginas, sem duplicação, sem lacunas e sem N+1. Teste página completa, gaveta, navegação sem JS e retorno aos filtros. Meça SQL e volume de HTML com histórico grande.

## Método e evidências

1. Antes de editar, identifique o contrato, as permissões, as consultas e os componentes existentes. Reproduza a lacuna com teste que falha pelo motivo esperado. Implemente e refatore com o teste verde.
2. Siga [INTERACOES.md](INTERACOES.md). Use Go, PostgreSQL, HTMX, JS modular e Sass por componente. Preserve inglês no código e nos diagnósticos, português na interface, temas claro e escuro, CSS até 20 KiB gzip e JS inicial até 30 KiB gzip.
3. Execute a matriz aplicável de [TESTING.md](TESTING.md) com banco descartável e dados sintéticos. Registre autorização negativa, concorrência, testes com e sem JS e consultas efetivamente medidas. Preserve os testes de regressão de [correções críticas](CORRECOES_CRITICAS.md).
4. Vincule o ID à evidência e atualize [ROADMAP.md](ROADMAP.md). Deixe aberto o item parcial ou bloqueado, explique o motivo e indique a próxima ação. Não altere os relatórios históricos como se fossem novas medições.

Sem deploy, publicação externa automática, CI/CD novo, disparos reais ou dados de clientes reais.
