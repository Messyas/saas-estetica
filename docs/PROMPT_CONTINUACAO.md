# Prompt para a próxima implementação

Copie a partir da linha seguinte ou peça ao agente que execute este arquivo.

---

Leia [Correções críticas](CORRECOES_CRITICAS.md) antes de implementar. O registro explica as decisões posteriores a 4f7cb86 e os testes que precisam continuar passando. Trate os itens anteriores já corrigidos como regressões a verificar.

Leia [AGENTS.md](../AGENTS.md), o [checklist](ROADMAP.md) e os contratos vinculados. Confirme a HEAD, o estado da árvore, o baseline e o isolamento entre clínicas. Trabalhe no ID indicado pelo responsável. Na ausência de indicação, escolha o primeiro item P0 aplicável ainda aberto. Confira [os resultados do último ciclo](TEST_REPORT.md#visitas-e-saldos). R01.5 aguarda as decisões de R04.9. Entregue uma fatia funcional por vez.

## Próxima entrega sugerida · R02.1

Implemente questionários versionados por procedimento no módulo local de atendimento. Comece com um teste em que duas versões da mesma pergunta coexistem. Uma resposta antiga deve reabrir com enunciado, opções e condições originais mesmo após mudança do catálogo. Vincule a resposta ao caso autorizado e à versão imutável. Valide perguntas condicionais no servidor e teste campos enviados manualmente quando a condição estiver inativa. Diferencie recusa, desconhecido, ausência e zero.

Mantenha o caminho de anamnese livre sem procedimento, a relação entre vários casos e uma visita da migração 0015 e as permissões por caso. Reaproveite a transação por cliente, a chave de repetição e a auditoria sem conteúdo clínico. Cubra duas abas, troca de clínica e revogação. Preserve o uso sem JS e teste o teclado no celular. Prepare R02.2 com rascunhos privados no servidor, sem armazenar respostas no navegador. Não envie dados clínicos para campanhas.

## Método e evidências

1. Antes de editar, identifique o contrato, as permissões, as consultas e os componentes existentes. Reproduza a lacuna com teste que falha pelo motivo esperado. Implemente e refatore com o teste verde.
2. Siga [INTERACOES.md](INTERACOES.md). Use Go, PostgreSQL, HTMX, JS modular e Sass por componente. Preserve inglês no código e nos diagnósticos, português na interface, temas claro e escuro, CSS até 20 KiB gzip e JS inicial até 30 KiB gzip.
3. Execute a matriz aplicável de [TESTING.md](TESTING.md) com banco descartável e dados sintéticos. Registre autorização negativa, concorrência, testes com e sem JS e consultas efetivamente medidas. Preserve os testes de regressão de [correções críticas](CORRECOES_CRITICAS.md).
4. Vincule o ID à evidência e atualize [ROADMAP.md](ROADMAP.md). Deixe aberto o item parcial ou bloqueado, explique o motivo e indique a próxima ação. Não altere os relatórios históricos como se fossem novas medições.

Sem deploy, publicação externa automática, CI/CD novo, disparos reais ou dados de clientes reais.
