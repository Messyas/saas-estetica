# Checklist de entrega do Estúdio

Revisão de 20/12/2026 sobre [3db0bc3](https://github.com/Messyas/saas-estetica/commit/3db0bc30c617e5c0366fc1caf2acc33f689b10a0). O MVP local já cobre a gestão comercial básica. O atendimento permanece em demonstração com dados fictícios. **Próxima entrega sugerida · R02.5, convites e transferência de responsabilidade por caso. R01.5 depende das decisões de R04.9.**

Este é o índice de trabalho. O [MVP](MVP.md) define o contrato funcional e a [implementação](IMPLEMENTATION.md) registra as dependências. R01–R13 identificam as prioridades desta revisão. As fases originais e C0–C6 continuam identificando os pré-requisitos. P0 é o núcleo da jornada, P1 reúne extensões e preparação operacional, P2 cobre evolução comercial. As extensões são propostas, sem ampliar automaticamente os requisitos do piloto.

`[x]` indica uma capacidade encontrada na revisão, limitada ao escopo descrito e com referência verificável.

`[ ]` indica trabalho ou verificação restante, inclusive quando já existe uma implementação parcial.

Não estimar prontidão por contagem de caixas. Cada item de trabalho tem um ID estável. Para fechá-lo, registrar a evidência em [TESTING](TESTING.md#registro-de-evidências) ou em relatório vinculado, com SHA, teste executado, resultado e limitações. Reabrir em caso de regressão. Uma decisão externa pendente permanece aberta, com motivo e responsável pela decisão.

## Base local verificada por inspeção

Preservar estas capacidades ao desenvolver o restante. Os links apontam para o código e as verificações disponíveis. A revisão documental não repetiu os testes.

- [x] B01 · [Identidade](../internal/identity/) e [rotas](../internal/platform/web/app.go) com senha, TOTP, recuperação, Google configurável, equipe e troca de clínica. Integrações externas aguardam validação.
- [x] B02 · [Clientes](../internal/clients/), [catálogo](../internal/catalog/) e [agenda](../internal/appointments/) com cadastro, reserva, transições e reagendamento.
- [x] B03 · [Vendas e recebíveis](../internal/billing/store.go) com parcelas, pagamentos, devoluções e consumo de sessões.
- [x] B04 · [Campanhas recorrentes](../internal/campaigns/), [mensagens](../internal/messaging/) e [alertas](../internal/alerts/) com tarefas de contato, WhatsApp manual e e-mail capturado localmente.
- [x] B05 · [Painéis da clínica e da plataforma](../internal/dashboard/) com projeções persistidas. Consultar as [medições históricas](PERFORMANCE_REPORT.md) antes de comparar desempenho.
- [x] B06 · [Atendimento local](CARE_LOCAL.md) com múltiplas queixas, histórico anterior, dor, satisfação, colaboração, leitura restrita e simulação de assinatura. Ver [jornada de teste](../internal/platform/web/care_test.go).
- [x] B07 · [Fotos](CARE_MEDIA.md) com fila PostgreSQL, AVIF, prévia WebP, galeria por cursor e comparação na mesma página. Ver [concorrência e isolamento](../internal/platform/web/media_queue_test.go).
- [x] B08 · [Interface](../internal/platform/web/) com HTML do Go, HTMX, JS modular, Sass, temas claro e escuro e [testes de navegador](../tests/browser/).

## Jornada de referência

Uma cliente pode ter vários casos e várias visitas. Uma visita pode ocorrer sem venda. Uma baixa de parcela não cria nova compra.

```mermaid
flowchart TD
    A[Central da cliente] --> B[Reserva e confirmação]
    B --> C[Chegada]
    C --> D{Caso existente?}
    D -->|Sim| E[Revisar plano]
    D -->|Não| F[Anamnese e abertura de casos]
    F --> E
    E --> G[Revisar termos aplicáveis]
    G -->|Pendência| H[Registrar e interromper a etapa afetada]
    G -->|Liberado| I[Procedimento e evolução]
    I --> J[Fotos autorizadas e satisfação]
    J --> K{Situação comercial}
    K -->|Pacote| L[Consumir sessão]
    K -->|Venda| M[Registrar venda e recebível]
    K -->|Sem cobrança| N[Planejar retorno]
    L --> N
    M --> N
    N --> B
```

## P0 · Jornada e proteção dos dados

### R01 · Central da cliente

[CL-01, CL-02, TABLE, PAGE, LAZY](MVP.md) · [Tabelas](TABLES.md) · [Atendimento](ATENDIMENTO.md)

- [x] R01.1 [Evidência local](TEST_REPORT.md#r011). Evoluir a ficha existente em /clients/{id}. Mostrar próxima visita, pendências autorizadas e ações rápidas. Testar perfis comercial, financeiro e clínico, cliente arquivada, acesso cruzado e estado vazio. Nenhum dado clínico deve aparecer no HTML comercial.
- [x] R01.2 [Evidência local](TEST_REPORT.md#r012). Organizar visão geral, dados pessoais, histórico, atendimentos, anamnese, prontuários, fotos, documentos, financeiro, pacotes e comunicação. Cada seção secundária deve ter URL navegável, autorização no servidor e carregamento sob demanda.
- [x] R01.3 [Evidência local](TEST_REPORT.md#r013). Unificar a linha do tempo com autoria, origem, data local e cursor estável. Verificar eventos simultâneos, retorno à lista, filtros e histórico sem JS. Medir consultas e impedir N+1.
- [x] R01.4 [Evidência local](TEST_REPORT.md#visitas-e-saldos). Mostrar compras do mês, sessões disponíveis, vencimentos e preferências apenas a quem tem permissão. Distinguir presença de pagamento e de compra.
- [ ] R01.5 Criar seção opcional de [preferências e perfil](CLIENT_PROFILE.md) após R04.9. Separar interesses, horários, canal e tratamento. Aceitar recusa e cadastro sem respostas. Não expor dados no resumo.

### R02 · Anamnese, evolução e tratamento

[CARE-01 a CARE-06](ATENDIMENTO.md) · [Modelo, concorrência e testes](CARE_ENGINEERING.md) · C0–C2 e C4

- [x] R02.1 [Evidência local](TEST_REPORT.md#r021). Versionar questionários por procedimento, perguntas condicionais e respostas. Prever alergias, medicamentos, intervenções, contraindicações relatadas, início aproximado e evolução dos sintomas. Preservar a versão respondida.
- [x] R02.2 [Evidência local](TEST_REPORT.md#r022). Permitir retomar rascunho com múltiplas queixas e tratamentos prévios. Distinguir data desconhecida de aproximada, campo vazio de zero e dor de satisfação.
- [x] R02.3 [Evidência local](TEST_REPORT.md#visitas-e-saldos). Associar o mesmo caso a várias visitas. Registrar objetivos, metas, frequência, técnicas, equipamento, produtos, lote, validade, intercorrências e orientações com autoria e data.
- [x] R02.4 [Evidência local](TEST_REPORT.md#visitas-e-saldos). Finalizar evolução, impedir sobrescrita e acrescentar adendo com motivo. Duas edições conflitantes devem preservar o conteúdo e oferecer revisão.
- [ ] R02.5 Aceitar convites, transferir responsabilidade, revogar acessos e testar leitura restrita por caso, inclusive entre casos da mesma pessoa.
- [x] R02.6 [Evidência local](TEST_REPORT.md#visitas-e-saldos). Acompanhar sessões previstas, realizadas, restantes, próxima data e satisfação ao longo do plano. Separar o plano terapêutico do saldo comercial.
- [ ] R02.7 Evoluir a comparação fotográfica entre visitas e páginas com divisor acessível, zoom sincronizado, datas, região, ângulo e posição. Separar autorização da galeria de autorização publicitária.

### R03 · Da agenda ao retorno

[AG-01, AG-02, CAT-01, FIN-01 a FIN-03, AL-01](MVP.md) · CARE-08 e CARE-10

- [x] R03.1 [Evidência local](TEST_REPORT.md#visitas-e-saldos). Abrir a ficha contextual da reserva após a chegada, selecionar caso ou iniciar anamnese e retomar a visita sem duplicá-la. Impedir vínculo a outra cliente e a reserva cancelada.
- [ ] R03.2 Exibir etapas pendentes, procedimento, satisfação, conclusão e retorno. Distinguir recusa de termo, cancelamento, falta e sessão realizada.
- [ ] R03.3 Oferecer venda, consumo de pacote ou encerramento sem cobrança. Repetir a requisição em paralelo sem duplicar venda, sessão, recebimento ou alerta. [Parcial](TEST_REPORT.md#visitas-e-saldos) · débito protegido por visita. Falta integrar a escolha de encerramento e testar as alternativas em conjunto.
- [x] R03.4 [Evidência local](TEST_REPORT.md#visitas-e-saldos). Testar pacote de R$ 600 em março, R$ 200 recebidos em março e mais R$ 200 em abril. A sessão de abril deixa R$ 200 em aberto e zero de faturamento novo. Só uma nova compra altera o indicador mensal.
- [ ] R03.5 Agendar retorno e encaminhar pendências privadas para a equipe autorizada. Confirmar que nenhum evento clínico cria automaticamente uma campanha.

### R04 · Privacidade, documentos e segurança

[Governança](CARE_GOVERNANCE.md) · [Autenticação](AUTENTICACAO.md) · [Fotos](CARE_MEDIA.md) · IAM-01, IAM-02, CARE-05 a CARE-10, C0–C6

Aplicar isolamento e classificação de acesso desde R01. Manter o módulo clínico local com dados fictícios durante estas entregas.

- [ ] R04.1 Definir perfis clínicos independentes, finalidades, responsáveis, ameaças e matriz de acesso. Auditar leitura, alteração, exportação, delegação e revogação sem registrar o conteúdo sensível nos logs.
- [ ] R04.2 Versionar termos e contratos por instrumento, congelar conteúdo e registrar decisão individual, autoria, integridade e horário. Testar recusa parcial, expiração, cancelamento, repetição e reautenticação no tablet.
- [ ] R04.3 Validar identidade do signatário, requisitos de assinatura profissional, evidências, entrega segura da cópia e regras aplicáveis com responsáveis jurídico e técnico. A simulação atual não satisfaz esse aceite.
- [ ] R04.4 Definir guarda por categoria, acesso da titular, exportação, correção, restrição, descarte e resposta a incidentes. Testar retenção em backups e restauração com auditoria.
- [ ] R04.5 Avaliar resolução, textura e cor em amostra autorizada para teste. Decidir preservação de originais antes do uso real. Hoje o AVIF é com perdas e o original é descartado ao final do processamento.
- [ ] R04.6 Implementar armazenamento privado cifrado, rotação e recuperação de chaves. Cobrir staging, filas paradas, miniaturas, WAL, cópias e acesso após revogação. Simular recuperação sem expor arquivos.
- [ ] R04.7 Verificar recuperação administrativa, MFA, revogação de sessões, alertas de alteração de segurança e controle de abuso. Avaliar passkeys. Validar Google OIDC e correio transacional em ambiente autorizado.
- [ ] R04.8 Vincular contrato e referência financeira mínima. Validar separadamente requisitos profissionais, sanitários, de privacidade e fiscais antes do piloto aplicável. Registrar decisões abertas e responsáveis.
- [ ] R04.9 Revisar [finalidade por atributo](CLIENT_PROFILE.md), necessidade, base de tratamento, menores, retenção, acesso, retirada e risco de inferência. Registrar quais campos podem ser ativados. Vetar marcador LGBT+ para segmentação e uso de prontuário como fonte.

### R05 · Experiência mobile e desktop

[Design system](DESIGN_SYSTEM.md) · [Interações](INTERACOES.md) · [Referências](UI_REFERENCE_MAP.md) · [Aceite](UI_ACCEPTANCE.md)

- [ ] R05.1 Inventariar componentes existentes antes de criar outros. Revisar navegação, busca global, paleta de comandos, modal, gaveta lateral e painel inferior com referência visual e comportamento documentado.
- [ ] R05.2 Validar etapas de formulários, abas, controle segmentado, seletor de período, tabelas, edição contextual e linha do tempo com teclado, toque e rótulos legíveis.
- [ ] R05.3 Mostrar prévia e progresso por foto, distinguir transmissão de conversão, tratar fila cheia, falha parcial e nova tentativa sem reenvio de itens concluídos.
- [ ] R05.4 Padronizar carregamento, vazio, falha, conflito, rascunho salvo, atividades recentes e desfazer ações reversíveis. Evitar confirmação otimista de pagamento, assinatura ou finalização.
- [ ] R05.5 Preservar foco, filtros, rolagem e histórico após trocas parciais. Testar voltar, recarregar, resposta fora de ordem, duplo clique, conexão lenta, interrupção e fallback HTML.
- [ ] R05.6 Revisar telas preenchidas em celular, tablet físico e desktop, temas claro e escuro, paleta de marca, zoom, textos longos, formatos locais, movimento reduzido, contraste e leitor de tela. Anexar capturas sintéticas e medir CSS ≤ 20 KiB e JS inicial ≤ 30 KiB gzip.

## P1 · Operação e preparação do piloto

### R06 · Agenda e recursos

[Agenda e catálogo](MVP.md) · [Interface](DESIGN_SYSTEM.md)

- [ ] R06.1 Revisar dia, semana, mês e visão simultânea por profissional. Oferecer mover e redimensionar com confirmação e alternativa por teclado ou formulário.
- [ ] R06.2 Modelar recorrência, exceções, férias, intervalos e bloqueios no fuso da clínica. Alterar uma ocorrência sem perder o restante da série.
- [ ] R06.3 Reservar salas e equipamentos compartilhados de modo transacional. Duas profissionais disputando o mesmo recurso e horário devem produzir uma única reserva válida.
- [ ] R06.4 Criar lista de espera, encaixes, histórico de faltas e visão de chegada e atendimento em andamento.
- [ ] R06.5 Planejar página pública de reserva e confirmação por link com expiração, proteção contra abuso, disponibilidade revalidada e nenhuma exposição da agenda alheia.

### R07 · Estoque, custos e comissões

Proposta de extensão de [CAT-01 e FIN](MVP.md). Definir regras de unidade, estoque negativo e comissão antes das movimentações.

- [ ] R07.1 Cadastrar fornecedores, itens, unidades, lotes, validade e estoque mínimo por clínica.
- [ ] R07.2 Registrar entrada, saída, inventário, perda, desperdício e ajuste com autoria. Conferir saldo pelo histórico e testar baixas simultâneas.
- [ ] R07.3 Vincular insumos ao procedimento e ao lote efetivamente utilizado. Rastrear por sessão com autorização, impedir duplicidade e tratar cancelamento.
- [ ] R07.4 Gerar alertas de vencimento e reposição sem duplicação. Apurar custo por procedimento e margem com valores históricos.
- [ ] R07.5 Definir base, vigência e momento da comissão por profissional. Conferir no fechamento os efeitos de desconto, parcela, devolução e estorno.

### R08 · Financeiro gerencial

[FIN-01 a FIN-03](MVP.md) · [Painéis](DASHBOARDS.md)

- [ ] R08.1 Registrar contas a pagar e despesas recorrentes. Separar caixa previsto, realizado, faturado e em aberto por período.
- [ ] R08.2 Fechar e conferir caixa por meio de pagamento. Exigir justificativa para ajustes e preservar posição histórica após reversão.
- [ ] R08.3 Criar orçamentos, validade, descontos e cupons. Converter em venda uma única vez e testar limites e arredondamento em centavos.
- [ ] R08.4 Apurar custos, margem e comissões. Exportar relatório contábil com filtros, autorização financeira e totais conciliáveis.
- [ ] R08.5 Definir fronteira fiscal, revisão da reforma tributária aplicável e separação da receita da clínica e da assinatura do SaaS. Deixar PIX, conciliação bancária e NFS-e para integrações futuras autorizadas.

### R09 · Relacionamento e marketing

[CA-01 a CA-03, MSG-01 a MSG-03, AL-01](MVP.md) · [CARE-08](CARE_GOVERNANCE.md)

- [ ] R09.1 Revisar calendário anual, recorrência mensal e anual, exceções, prévia da audiência e retomada da geração de tarefas após interrupção. A prévia não pode truncar a audiência.
- [ ] R09.2 Completar filtros de ausência de compra no mês, inatividade de 30/60/90 dias, aniversário, pacote terminando, interesse declarado, frequência, horário preferido e pedido de contato futuro.
- [ ] R09.3 Versionar preferências por finalidade e canal, descadastro, janelas de contato, frequência e sequência. Revalidar antes do contato. Impedir inferência por queixa, foto ou prontuário.
- [ ] R09.4 Testar WhatsApp manual com template, abertura e confirmação separadas. Validar lembretes da cliente e profissional no Mailpit, falha, entrega incerta e resolução sem duplicar e-mails.
- [ ] R09.5 Conferir alertas de falta, retorno, ausência de compra, pagamento vencido e tarefa de campanha. Adiar, resolver e encerrar quando a causa desaparecer.
- [ ] R09.6 Definir denominadores e janelas de conversão, retorno, retenção, abandono, ocupação, frequência, ticket médio, receita atribuída e valor acumulado. Testar venda revertida e atribuição única.
- [ ] R09.7 Implementar filtros aprovados e escolhas por finalidade. Testar faixa etária, ausência, recusa, retirada entre prévia e envio, concorrência e isolamento. Ver [cenários de campanha](CLIENT_PROFILE.md).
- [ ] R09.8 Validar relatórios agregados, cobertura da audiência, supressão de grupos pequenos, combinações de filtros e ausência de atributos em URLs, logs, alertas e exportações não autorizadas.

### R10 · Concorrência, conexão e desempenho

[Arquitetura](ARCHITECTURE.md) · [DASH-01, ADM-01, PERF-01](DASHBOARDS.md) · [Medições](PERFORMANCE_REPORT.md) · [Erros](ERROR_HANDLING.md)

- [ ] R10.1 Priorizar recuperação de conexão e rascunho versionado no servidor. Simular duas abas, edição concorrente e perda de rede após o servidor confirmar a operação.
- [ ] R10.2 Exibir conflito e permitir revisão sem sobrescrever alterações. Testar reenvio idempotente e sincronização após reconexão. Decidir quais dados, se houver, podem persistir no dispositivo compartilhado.
- [ ] R10.3 Avaliar atualização entre abas e SSE sob demanda. Medir conexões ociosas, retorno à aba, expiração de sessão e revogação. Manter consultas periódicas limitadas quando suficientes.
- [ ] R10.4 Medir latência por operação, consultas lentas, CPU, memória, disco, crescimento do banco, WAL, idade e falhas das filas. Definir alertas operacionais sem expor dados pessoais.
- [ ] R10.5 Repetir benchmarks dos painéis e reconciliação das projeções sob escrita concorrente. Conferir valores e atraso até aparecerem na tela, além da latência HTTP.
- [ ] R10.6 Executar carga mista prolongada de agenda, caixa, campanhas e fotos. Variar tamanho, número de clínicas e consumidores. Registrar p95, pico de memória, vazão, saturação, limpeza e recuperação após interrupção. Verificar fome de processamento entre clínicas.

### R11 · Prontidão para piloto

[Deploy manual futuro](DEPLOY.md) · [Governança](CARE_GOVERNANCE.md) · [Testes](TESTING.md)

- [ ] R11.1 Definir o escopo do piloto e registrar pendências impeditivas por perfil. Verificar R04, C0–C6 quando aplicáveis e o percurso completo com dados fictícios. Não liberar o prontuário real por aprovação apenas do módulo comercial.
- [ ] R11.2 Validar build Linux ARM64, capacidade e custos da VPS, limites de upload, TLS, segredos, exposição de portas e telemetria. Avaliar Cloudflare com política de cache e privacidade para rotas autenticadas.
- [ ] R11.3 Ensaiar backup e restauração completos, falha de migração, reversão, recuperação dos workers e incidente de privacidade. Registrar tempos e perda máxima aceitável de dados.
- [ ] R11.4 Validar leitor de tela, tablet compartilhado e jornadas com profissionais. Atribuir responsáveis por suporte, incidentes e decisão de liberação. Manter deploy manual fora desta revisão.

## P2 · Evolução comercial

### R12 · Gestão do próprio SaaS

[Administração global](DASHBOARDS.md) · Proposta separada do financeiro da clínica

- [ ] R12.1 Criar onboarding de clínica, identidade visual, convites, primeiro acesso e roteiro de configuração. Testar duas clínicas com contas e papéis distintos.
- [ ] R12.2 Definir planos, avaliação, limites de equipe e armazenamento, recursos por plano e informação de consumo. Aplicar limites no servidor.
- [ ] R12.3 Modelar cobrança recorrente, atraso, suspensão, reativação, cancelamento e exportação. Preservar a via autorizada de acesso e custódia dos documentos.
- [ ] R12.4 Criar central de suporte com ações auditáveis e privilégio mínimo. Conferir que administradores não recebam conteúdo clínico por padrão.
- [ ] R12.5 Calcular receita recorrente mensal, cancelamentos e conversão a partir de contratos efetivos. Manter indicadores indisponíveis até existir fonte real.

### R13 · Aplicativo e integrações futuras

- [ ] R13.1 Avaliar a experiência web mobile antes de escolher PWA ou aplicativo dedicado. Validar câmera, toque, retorno à sessão e política offline.
- [ ] R13.2 Planejar assinatura remota por e-mail com convite individual, expiração, revogação, verificação do signatário e cópia segura. Depende de R04.
- [ ] R13.3 Avaliar WhatsApp automático e Telegram somente após definir custo, autorização e preferências. Manter o link manual como fluxo do MVP.
- [ ] R13.4 Priorizar PIX, conciliação e adaptador fiscal após R08.5. Validar em ambiente de teste notificações repetidas, fora de ordem e indisponibilidade.

## Como retomar

1. Ler [instruções](../AGENTS.md) e [prompt de continuação](PROMPT_CONTINUACAO.md). Escolher um ID e conferir a versão atual. Se já houver implementação, testar a lacuna antes de alterar.
2. Escrever o cenário de aceitação, reproduzir a falha, implementar a menor entrega completa e refatorar. Executar [testes transversais](TESTING.md) e a matriz do domínio.
3. Registrar, por exemplo, `R03.3 | PARTIAL | SHA | teste e resultado | limitação | próxima ação`. Substituir os campos por evidência real. Manter a caixa aberta enquanto houver requisito obrigatório sem prova.
4. Atualizar este documento e os contratos afetados na mesma entrega. A próxima pessoa deve encontrar a pendência pelo ID sem depender do histórico de conversa.
