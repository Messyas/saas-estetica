# Prompt para a próxima implementação

Copie a partir da linha seguinte ou peça ao agente que execute este arquivo.

---

Leia [Correções críticas](CORRECOES_CRITICAS.md) antes de implementar. O registro explica as decisões posteriores a 4f7cb86 e os testes que precisam continuar passando. Trate os itens anteriores já corrigidos como regressões a verificar.

Leia [AGENTS.md](../AGENTS.md), o [checklist](ROADMAP.md) e os contratos vinculados. Confirme a HEAD, o estado da árvore, o baseline e o isolamento entre clínicas. Trabalhe no ID indicado pelo responsável. Na ausência de indicação, escolha o primeiro item P0 aplicável ainda aberto. Confira as evidências de R01.1 a R01.3 e avance para R01.4 se continuar pendente. Entregue uma fatia funcional por vez.

## Próxima entrega sugerida · R01.4

Evolua o resumo da [central da cliente](MVP.md#central-da-cliente). Reaproveite as consultas de acompanhamento mensal, recebíveis e pacotes. Defina o mês pelo fuso da clínica. Mostre compras do mês, saldo de sessões, vencimentos e preferências existentes por permissão. Não trate consumo de pacote, presença ou baixa como nova venda. Valide o exemplo de março e abril do MVP, devoluções, saldo zero, virada de mês, ausência de dados e revogação.

Não some os valores do histórico para calcular indicadores. Uma devolução e o reembolso correspondente são eventos diferentes. Não carregue listas completas, atributos do perfil proposto ou dados clínicos no resumo. Preserve a gaveta, links diretos e o caminho HTML. Meça consultas e resposta com histórico extenso.

## Método e evidências

1. Antes de editar, identifique o contrato, as permissões, as consultas e os componentes existentes. Reproduza a lacuna com teste que falha pelo motivo esperado. Implemente e refatore com o teste verde.
2. Siga [INTERACOES.md](INTERACOES.md). Use Go, PostgreSQL, HTMX, JS modular e Sass por componente. Preserve inglês no código e nos diagnósticos, português na interface, temas claro e escuro, CSS até 20 KiB gzip e JS inicial até 30 KiB gzip.
3. Execute a matriz aplicável de [TESTING.md](TESTING.md) com banco descartável e dados sintéticos. Registre autorização negativa, concorrência, testes com e sem JS e consultas efetivamente medidas. Preserve os testes de regressão de [correções críticas](CORRECOES_CRITICAS.md).
4. Vincule o ID à evidência e atualize [ROADMAP.md](ROADMAP.md). Deixe aberto o item parcial ou bloqueado, explique o motivo e indique a próxima ação. Não altere os relatórios históricos como se fossem novas medições.

Sem deploy, publicação externa automática, CI/CD novo, disparos reais ou dados de clientes reais.
