# Prompt para a próxima implementação

Copie a partir da linha seguinte ou peça ao agente que execute este arquivo.

---

Leia [Correções críticas](CORRECOES_CRITICAS.md) antes de implementar. O registro explica as decisões posteriores a 4f7cb86 e os testes que precisam continuar passando. Trate os itens anteriores já corrigidos como regressões a verificar.

Leia [AGENTS.md](../AGENTS.md), o [checklist](ROADMAP.md) e os contratos vinculados. Confirme a HEAD, o estado da árvore, o baseline e o isolamento entre clínicas. Trabalhe no ID indicado pelo responsável. Na ausência de indicação, escolha o primeiro item P0 aplicável ainda aberto. Confira [os resultados do último ciclo](TEST_REPORT.md#r021). R01.5 aguarda as decisões de R04.9. Entregue uma fatia funcional por vez.

## Próxima entrega sugerida · R02.2

Implemente rascunhos privados de anamnese no servidor para retomar múltiplas queixas e tratamentos anteriores. Comece com testes de interrupção e retomada em outra sessão da mesma profissional. Uma colega autorizada no caso não deve herdar o rascunho privado. Cubra troca de clínica, revogação, cliente arquivada, conflito entre abas e reenvio após falha de rede.

Preserve a ordem e a associação de tratamentos a cada queixa. Distinga data aproximada, desconhecida e exata. Preserve o relato original, dor zero, dor ausente e satisfação em escalas diferentes. Salvar um rascunho incompleto não pode criar caso, evolução, termo, resposta definitiva ou campanha. Finalize em uma transação, sem duplicar encontros, e mantenha a navegação sem JavaScript. Não grave conteúdo clínico em logs, URL ou armazenamento local do navegador.

Reaproveite as regras de vínculo da migração 0015. Preserve as respostas definitivas e os modelos de 0016. Rode TestQuestionnaireVersions e TestCareBrowser com a largura de 390 px. Consulte [o roteiro clínico](CARE_LOCAL.md) antes de mudar a interface.

## Método e evidências

1. Antes de editar, identifique o contrato, as permissões, as consultas e os componentes existentes. Reproduza a lacuna com teste que falha pelo motivo esperado. Implemente e refatore com o teste verde.
2. Siga [INTERACOES.md](INTERACOES.md). Use Go, PostgreSQL, HTMX, JS modular e Sass por componente. Preserve inglês no código e nos diagnósticos, português na interface, temas claro e escuro, CSS até 20 KiB gzip e JS inicial até 30 KiB gzip.
3. Execute a matriz aplicável de [TESTING.md](TESTING.md) com banco descartável e dados sintéticos. Registre autorização negativa, concorrência, testes com e sem JS e consultas efetivamente medidas. Preserve os testes de regressão de [correções críticas](CORRECOES_CRITICAS.md).
4. Vincule o ID à evidência e atualize [ROADMAP.md](ROADMAP.md). Deixe aberto o item parcial ou bloqueado, explique o motivo e indique a próxima ação. Não altere os relatórios históricos como se fossem novas medições.

Sem deploy, publicação externa automática, CI/CD novo, disparos reais ou dados de clientes reais.
