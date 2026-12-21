# Especificação funcional do MVP

Consulte o [checklist por fase](ROADMAP.md) para acompanhar os requisitos e separar extensões propostas do escopo comercial inicial.

**Escopo consolidado para implementação.** O produto é o Estúdio, um SaaS de gestão para profissionais e clínicas de estética. A tarefa central é agendar, acompanhar presença e compra, fazer contatos de retorno e registrar o faturamento da clínica. Este documento traz requisitos a implementar, não uma afirmação de que o código já os entrega. O [plano de execução](IMPLEMENTATION.md) separa o que existe do que falta. Cada ID tem critérios de aceitação no [plano de testes](TESTING.md).

## 1. Decisões de produto

- Interface em pt-BR, código e estados técnicos em inglês, BRL no MVP. Cada clínica tem fuso IANA configurável (por exemplo, America/Manaus), sem depender do fuso da máquina. Datas de calendário e início/fim de mês pertencem à clínica. Persistir instantes em UTC.
- Agenda é a tela inicial; os outros destinos são Dashboard, Clientes, Campanhas, Financeiro, Alertas e Minha conta. A administração da plataforma tem navegação e rota separadas. No celular, priorizar Agenda, Clientes, Alertas e acesso às demais funções; não exibir links mortos.
- Uma clínica pode ter várias profissionais. Contas provisionadas pela administração, sem cadastro público por enquanto. Cada usuário deve operar explicitamente em uma clínica da qual é membro. Não criar conta do cliente para enviar comunicações.
- WhatsApp manual por link direto; e-mail automatizado com configuração e rastreio; Telegram e API paga do WhatsApp fora do MVP.
- Financeiro significa **faturamento da clínica**, não cobrança da assinatura do SaaS, contabilidade fiscal, emissão de nota ou processamento de cartão.
- Usar apenas dados sintéticos até autorização de piloto. Dados de saúde, fotos clínicas e assinaturas pertencem exclusivamente à [extensão CARE](ATENDIMENTO.md), inicialmente desabilitada. Proibido usar notas de agenda, CRM, mensagens ou campanhas como prontuário. Não armazenar documentos de identidade ou cartões.

## 2. Identidade, clínica e catálogos — IAM, CAT

**IAM-01 – identidade.** Login com senha, logout, confirmação de e-mail, recuperação, troca de senha, opção de entrada Google após vínculo explícito e 2FA TOTP com códigos reserva. Preservar o contrato descrito em [AUTENTICACAO.md](AUTENTICACAO.md) e mensagens de erro seguras. MFA nunca pode ser contornado por recuperação, login social ou acesso direto a uma rota. Proteger tanto documentos quanto fragmentos e operações internas.

**IAM-02 – isolamento.** Migrar o nome textual atual para entidades de clínica e associação de membros com ID estável. Proposta inicial de papéis: owner (administração, permissões e módulos comerciais, sem acesso clínico automático), operator (agenda, clientes, campanhas, alertas), finance (leituras necessárias e transações financeiras). Owner também opera; outras funções não podem se conceder permissões. Atribuições podem acumular, mas acesso financeiro deve ser explícito. Owner pode criar/desativar membros mediante administração local; não remover último owner. A sessão informa a clínica selecionada, validada pelo servidor a cada operação. Não deduzir identidade de nomes iguais. Se houver dados legados, fazer associação explícita antes de migrar.

**CAT-01 – catálogo.** Cadastrar, editar e arquivar profissionais, serviços, produtos e pacotes (nome, preço de referência em centavos; duração e quantidade de sessões quando aplicáveis). Seleção de profissional e serviço habilita agenda e venda. Arquivar não altera vendas passadas; ausência de catálogo gera estado vazio com ação. Não oferecer estoque ou folha de pagamento neste MVP.

## 3. Agenda — AG

**AG-01 – reserva.** Escolher cliente, profissional, serviço, início e fim locais, campanha opcional e observação operacional curta. Mostrar dia, semana e navegação por data; lista diária é suficiente para a primeira entrega, semana antes de conclusão do MVP. Horários em intervalos semiabertos [início, fim), fim maior que início. Impedir colisões para a mesma profissional em reservas ativas, inclusive em requisições simultâneas. Horários adjacentes e profissionais diferentes podem coexistir. Respeitar duração e disponibilidade configurada; não inventar expediente fixo.

**AG-02 – presença e histórico.** Ações disponíveis dependem do estado, com confirmação para cancelamento. Registrar autor e instante de cada transição. Reagendamento cria outra reserva ligada à antiga, em transação, preservando a origem; se conflito, reserva antiga permanece. Não apagar histórico.

| Estado técnico | Exibição | Transições permitidas |
|---|---|---|
| scheduled | Agendado | confirmed, waiting, cancelled, no_show, rescheduled |
| confirmed | Confirmado | waiting, cancelled, no_show, rescheduled |
| waiting | Aguardando | in_progress, cancelled |
| in_progress | Em atendimento | completed |
| completed | Finalizado | nenhuma via fluxo normal |
| cancelled | Cancelado | nenhuma |
| no_show | Não compareceu | nenhuma, permitir criar novo horário |
| rescheduled | Reagendado | nenhuma, consultar nova reserva |

Preset proposto: falta só depois do início previsto, presença registrada na chegada (waiting ou posterior); cancelamento após chegada preserva registro de presença, mas não conta como serviço concluído. Corrigir erro operacional por fluxo autorizado e auditado, não reescrever passado. Agendamento, presença, conclusão e venda são eventos distintos. Ao finalizar, oferecer registrar venda, consumir sessão de pacote previamente comprado ou concluir sem cobrança. Nunca gerar venda implicitamente.

## 4. Clientes e acompanhamento mensal — CL

**CL-01 – cadastro e ficha.** Nome flexível (sem sobrenome obrigatório), telefone com país/DDD, e-mail opcional, preferências de canal e consentimento/opt-out de marketing, responsável opcional e registro de retorno. Permitir editar e arquivar mantendo histórico. Conferir possíveis duplicados por contato, sem fundir automaticamente. Exibir ficha com históricos de agenda, presença, compras, parcelas e contatos, conforme permissão.

**CL-02 – acompanhar mês.** Selecionar mês atual por padrão; buscar nome/contato sem colocar PII na URL; combinar filtros por profissional, comparecimento, compra, inadimplência e situação do contato. Mostrar última visita, próxima reserva, presença no período, se comprou, valor comprado, saldo em aberto e último contato. Para lista mensal, saldo é posição na data de corte do mês (ou agora, se mês atual), detalhar vencido e a vencer. Se o mês é futuro, não mostrar dados como realizados. Presença pela data da chegada e compra pela data da venda confirmada com líquido positivo. Não confundir pagamento com compra. Incluir “veio e não comprou”, “comprou e ainda não veio”, “sem compra” e “faltou”. Detalhar origem do dado. Clientes sem atividade também aparecem, se ativos e elegíveis. Paginação e ordenação estáveis.

### Central da cliente

A página /clients/{id} e o fragmento /clients/{id}/detail usam o mesmo parâmetro de consulta `section`. Cada clique revalida a sessão e o acesso à clínica. A página completa usa links nativos. Na lista, HTMX substitui o conteúdo da gaveta e preserva os filtros. O histórico do navegador continua pertencendo à página que abriu a gaveta.

| Seção | Conteúdo solicitado | Acesso |
|---|---|---|
| overview ou ausência | Próxima visita, canal, autorização de contato e pendências por papel. Sem formulário, histórico ou vendas recentes. | Membro ativo |
| timeline | [Histórico](TABLES.md#histórico-da-cliente) com 25 eventos por página e filtros de origem | Membro ativo. Vendas, pagamentos, ajustes e pacotes apenas com acesso financeiro. |
| profile | Cadastro, observações e retorno. Edição, alertas de duplicidade e opções de profissionais para operação. | Membro ativo, escrita por operação |
| visits | Dez agendamentos mais recentes por início e ID | Membro ativo |
| communication | Canal preferido e situação do aceite comercial existente | Membro ativo |
| finance | Dez vendas mais recentes | Financeiro ou responsável da clínica |
| packages | Dez pacotes mais recentes e saldo de sessões | Financeiro ou responsável da clínica |

Parâmetro desconhecido resulta em 400. Subseção financeira sem papel resulta em 403. O resumo financeiro exige permissão antes da consulta. Compras incluem vendas confirmadas no mês local da clínica até agora, descontadas as devoluções vinculadas a essas vendas. O reembolso correspondente não é deduzido novamente. Saldo em aberto, atraso, próximo vencimento e sessões disponíveis são valores atuais de todos os meses. Uma parcela de hoje entra no próximo vencimento. O atraso começa após a data local. Uma sessão de pacote vinculada a uma reserva só pode ser debitada uma vez por visita, mesmo com chaves diferentes. A operação avulsa sem reserva continua dependendo da chave de repetição. Para navegar pelos eventos além das listas recentes, abra Histórico. O valor de um evento financeiro é o valor daquele registro, sem recalcular o saldo. A entrada de [atendimento](CARE_LOCAL.md) é independente e só aparece quando o módulo está habilitado para a conta. Não adicionar respostas da anamnese à ficha comercial.

Na área clínica local, [Questionários](CARE_LOCAL.md) exige uma reserva vinculada para responder. O serviço da reserva seleciona o modelo e a seção do caso mantém as respostas históricas. A anamnese livre permite salvar um rascunho privado por profissional, clínica, cliente e reserva. A entrada sem reserva tem rascunho próprio. Somente a finalização cria os casos. O rascunho não integra o prontuário, a galeria ou os termos. A ficha comercial, os indicadores, os filtros de campanha e o histórico geral não recebem respostas.

### Extensão de perfil opcional · R01.5, R04.9, R09.7 e R09.8

Antes de alterar cadastro, campanha ou relatório, aplicar a [especificação de perfil e preferências](CLIENT_PROFILE.md). O modelo atual de canal e aceite geral não representa autorização granular. Não preencher preferências de clientes antigos por inferência. A nova segmentação permanece em planejamento.

## 5. Campanhas e marketing durante o ano — CA

**CA-01 – planejamento anual.** Calendário de janeiro a dezembro com lista por mês. Criar, duplicar, editar, agendar, ativar, pausar, retomar e encerrar. Campos: nome, objetivo, início/fim inclusive em datas da clínica, repetição opcional, responsável, público, janela de contato, canal, modelo de mensagem. Estados: draft, scheduled, active, paused, ended. A duplicação copia configuração para rascunho, nunca contatos nem resultados. Programação única ou recorrência mensal/anual simples; sem linguagem de cron exposta. Definir fim da série e prévia de ocorrências, evitar execução dupla; dias inexistentes pulam o mês (proposta inicial, explicitada na UI).

| Estratégia configurável | Público | Condição de saída |
|---|---|---|
| Recuperar clientes | Última visita mais antiga que X dias; nunca visitou só se opção explícita | Novo agendamento válido |
| Preencher horários livres | Pessoas elegíveis pelo período/disponibilidade indicada no cadastro | Intervalo preenchido ou vencido |
| Estimular recompra | Sem compra válida no mês-alvo | Venda confirmada de valor líquido positivo |

**CA-02 – execução e fila.** Pré-visualizar contagem e amostra de elegíveis antes de ativar. Reavaliar no servidor a cada geração e imediatamente antes de abordar/enviar: consentimento, desativação, compra, nova reserva e limite da campanha. Criar tarefa por clínica, campanha, ocorrência, cliente e canal; restrição de unicidade. Pausa suspende pendentes; retomada reavalia e não repete contatos concluídos. Encerramento cancela pendências. Não fazer contato retroativo em massa depois de longa parada; sinalizar execução atrasada e solicitar revisão da responsável. Registrar exclusões sem expor dados indevidos.

**CA-03 – resultados.** Exibir elegíveis (contagem datada), tarefas pendentes, aberturas WhatsApp, envios declarados, e-mails aceitos pelo provedor, agendamentos, presenças, compradores únicos e faturamento associado. Uma reserva ou venda tem no máximo uma campanha de origem. Venda pode herdar campanha da reserva; correção autorizada no histórico; não inferir causalidade por coincidência temporal. Cancelamento sem visita/venda não gera resultado de presença ou faturamento. Exibir dados sem atribuição também no financeiro geral. Mostrar denominadores e período em taxas, traço quando não houver base.

## 6. Comunicação — MSG

**MSG-01 – modelos.** Cadastrar e editar título, canal, finalidade e corpo em texto simples, com prévia e limites. Variáveis permitidas inicialmente: {nome}, {profissional}, {data}, {hora}. Catálogo técnico pode usar chaves name, professional, date, time com tradução exibida; escolher uma representação única na implementação. Rejeitar variável desconhecida ou ausente em vez de enviar marcador quebrado. Guardar versão/referência do modelo utilizado, preservar histórico. Não executar código nem HTML de usuário.

| Modelo inicial | Texto sugerido |
|---|---|
| Confirmação | Oi, {nome}! Seu horário com {profissional} está reservado para {data} às {hora}. Pode confirmar? |
| Retorno | Oi, {nome}! Já está na época do seu retorno. Quer que eu te mande os horários disponíveis? |
| Horário livre | Oi, {nome}! Abriu uma vaga em {data} às {hora}. Quer reservar? |
| Recompra | Oi, {nome}! Quer conversar sobre seu próximo atendimento? |

**MSG-02 – WhatsApp manual gratuito.** Prévia editável, telefone validado no formato internacional (dígitos com código de país, sem +, espaços ou pontuação no link), texto codificado para URL: https://wa.me/NUMERO?text=TEXTO. Usar URL builder, não concatenação de texto não confiável. Autorizar e revalidar antes de gerar o link, abrir por ação consciente. Oferecer copiar mensagem caso aplicativo não esteja disponível. Registrar separadamente abertura solicitada e “Enviei” declarado pela profissional com data e autor. Se desistir, tarefa permanece pendente. Nunca mostrar entrega, leitura ou resposta presumida. Não colocar conteúdo/telefone em logs, analytics ou cache. Não automatizar WhatsApp Web, scraping ou API. [Referência do link direto](https://faq.whatsapp.com/5913398998672934/?locale=pt_BR).

**MSG-03 – e-mail automático.** Email da profissional vem do perfil; destinatário cliente vem da ficha e consentimento/preferências aplicáveis. Configurar gatilho, antecedência, canal, modelo, responsável e destinatário. Cliente: confirmação, alteração, cancelamento e lembrete do próprio horário. Profissional: mudanças de agenda, faltas e resumo de pendências. Campanhas por e-mail apenas quando canal e consentimento estiverem válidos. Enviar individualmente; nunca lista de destinatários exposta a clientes. Reagendamento/cancelamento invalida lembrete anterior, worker revalida versão antes de enviar. Hora de envio e periodicidade usam fuso da clínica. Sem e-mail, desabilitado ou cota esgotada, registrar pendência e alertar operadora, sem cobrar automaticamente. Retry controlado para falhas transitórias; exibir estado real (queued, accepted, failed, cancelled, unknown), não “lido/entregue” sem confirmação. Local usa Mailpit/fake; provedor transacional futuro depende de credenciais, limites vigentes e autorização explícita. A fila persistente não depende de goroutine volátil; detalhes em IMPLEMENTATION.md.

## 7. Central de alertas — AL

**AL-01 – monitoramento.** Alertas por retorno vencido, falta, cliente sem compra no mês-alvo, pagamento vencido, tarefa de campanha em aberto, endereço ausente e falha de e-mail. Mostrar motivo específico, entidade, responsável, prazo e ação “Abrir ficha”, “Entrar em contato”, “Adiar” ou “Concluir”, conforme caso. Estados open, snoozed, resolved; distinguir alerta lido de condição resolvida. Adiar não altera dívida/presença. Deduplicar por regra e ocorrência; resolver automaticamente ao pagar, comprar, reagendar ou encerrar condição relevante, preservando histórico. Filtros de responsável, tipo, prazo e situação; contagem real na navegação. Evitar gerar milhares de alertas individuais para toda a carteira todo dia: agrupar pendências da regra/período e permitir drill-down, sem perder tarefas individuais. E-mail interno de resumo configurável, sem informações sensíveis em assunto. Desativar alertas não desativa integridade financeira.

## 8. Faturamento da clínica — FIN

**FIN-01 – vendas.** Registrar cliente, profissional, serviço/produto/pacote, quantidade, preço unitário congelado, desconto, data e origem opcionais (atendimento e campanha). Valores monetários inteiros em centavos (int64/BIGINT, limites e overflow tratados), BRL, sem float. Total bruto soma itens; desconto entre zero e bruto; líquido = bruto − desconto. Rascunho não conta. Confirmação atômica da venda e parcelas: soma das parcelas = líquido (ajuste de arredondamento documentado na última parcela). Sem cobrança nova em uso de pacote; consumir sessões em registro vinculado com limite, sem saldo negativo. Guardar histórico de preço mesmo após editar catálogo.

**FIN-02 – recebíveis.** Vencimento, forma de pagamento, parcelas, baixas parciais ou integrais, estornos e devoluções vinculados a venda/pagamento original. Impedir recebimento acima do saldo e devolução acima do efetivamente recebido (ou crédito já reconhecido, conforme tipo). Cancelamento de saldo e reembolso são distintos; venda com recebimento exige devolução/ajuste explícito, não delete. Proposta para o MVP: devolução reduz líquido da venda e saldo de parcelas; se já pago em excesso, registrar reembolso correspondente, tudo em transação. Não sobrescrever pagamento confirmado; corrigir por lançamento de reversão auditado. Repetir requisição idempotente não duplica venda, consumo ou pagamento.

**FIN-03 – indicadores e filtros.** Período, profissional e campanha. Mostrar vendas, recebido, a receber (vencido/a vencer), compradores e ticket médio, tabela de parcelas e detalhes. Definições:

| Indicador | Regra |
|---|---|
| Faturamento mensal (competência comercial) | Líquido das vendas confirmadas no mês, menos cancelamentos/devoluções relativos a essas vendas até a data de consulta; pode revisar períodos anteriores. Não é recebido. |
| Recebido no mês (caixa) | Pagamentos pela data de recebimento menos reembolsos efetivados no mês, inclusive vendas antigas. |
| A receber | Saldo acumulado de todas as parcelas abertas na data de corte, inclusive vendas de outros meses; vencido quando vencimento é anterior à data de corte local. |
| Compradores no mês | Clientes distintos com pelo menos uma venda válida de líquido positivo no mês. |
| Ticket médio | Faturamento / quantidade de vendas válidas com líquido positivo. Arredondar só exibição; traço sem vendas. |
| Faturamento de campanha | Mesma regra de faturamento filtrada pela origem da venda, sem duplicação. |

Para relatório histórico, considerar venda, baixa, cancelamento e reversão pelo tempo efetivo do evento; não deixar eventos futuros afetarem saldo na data de corte. Distinguir consulta do mês (faturamento revisável até agora) e posição histórica (saldo as-of). Explicitamente rotular no painel. Proposta para conferência: vendas confirmadas líquidas acumuladas até corte − recebimentos líquidos acumulados = saldo, considerando cancelamentos/devoluções e sem crédito não alocado.

**Exemplo obrigatório:** pacote de R$ 600 comprado em março, R$ 200 recebidos em março: faturado 600, recebido 200, saldo 400. Sessão em abril: presença, faturamento 0. Outra baixa de 200 em abril: recebido 200, saldo 200, sem nova compra em abril. Uma compra de R$ 50 em abril passa comprador daquele mês a verdadeiro, independentemente do comparecimento.

## 9. Dashboards operacional e administrativo — DASH, ADM, PERF

**DASH-01 – dashboard da clínica.** Rota /dashboard, indicadores autorizados por clínica e período: agenda/presença, compras, vendas e recebíveis (somente role financeira), campanhas e alertas, com atalhos para detalhes reais. Agenda continua em /.

**ADM-01 – administração global do SaaS.** Rota /admin/dashboard e lista /admin/clinics, separadas do painel da clínica. Consolidação de atividade, clínicas, membros, saúde, filas e falhas. Valores financeiros consolidados apenas com permissão adicional explícita. Owner de clínica não é administrador da plataforma. Não mostrar PII, detalhes privados das clínicas ou métricas fictícias de assinatura; MFA obrigatório.

**PERF-01 – leitura otimizada.** Projeções persistentes por clínica/período e agregados globais, atualizados incrementalmente em background, sem reagregar histórico quando o painel carrega. Fonte transacional definitiva preservada, invalidação transacional, reconciliação e indicadores de freshness; orçamento de queries e testes de carga.

O contrato detalhado de métricas, segurança, rotas, desempenho, arquitetura, testes e critérios está em [DASHBOARDS.md](DASHBOARDS.md).

## 10. Tabelas, paginação e carregamento sob demanda — TABLE, PAGE, LAZY

Toda lista de negócio e administração usa o contrato [TABLES.md](TABLES.md): componentes reutilizáveis, paginação server-side (cursor/keyset para listas crescentes), filtros e ordenação estáveis; 25 linhas por padrão, máximo 100. Lazy loading seletivo para detalhes, históricos e dados secundários, sem degradar o acesso imediato à tarefa essencial. Garantir autorização, UX responsiva, navegação sem JS e orçamentos de consulta, com testes positivos, negativos, concorrentes e de carga.

## 11. Definição de produto concluído

Todos os IDs IAM, CAT, AG, CL, CA, MSG, AL, FIN, DASH, ADM, PERF, TABLE, PAGE e LAZY atendem os cenários do plano de testes, sem rotas decorativas ou métricas estáticas. Profissional consegue percorrer o fluxo completo: cadastrar cliente → reservar → chegada → conclusão → venda → baixa → acompanhar mês → campanha → WhatsApp manual/e-mail local → alerta resolvido. Interface responsiva em dois temas, sem JS para operações essenciais, com mensagens claras de erro. Integrações reais, dados reais, serviços pagos, publicação e deploy ficam condicionados à autorização e checklist de piloto.

## Extensão de atendimento · CARE

A [especificação de produto](ATENDIMENTO.md) integra o contrato funcional. Entrega independente do MVP comercial, sob os critérios de [governança](CARE_GOVERNANCE.md) e [testes](CARE_ENGINEERING.md#matriz-de-testes). Nenhum acesso por herança de papel comercial.

| Requisito | Resultado esperado |
|---|---|
| CARE-01 | Abrir visita pela agenda ou cliente e enxergar somente casos permitidos. |
| CARE-02 | Anamnese com várias queixas, tratamentos prévios e histórico com datas aproximadas. |
| CARE-03 | Evolução padronizada, autoria, finalização e adendo rastreável. |
| CARE-04 | Dor e satisfação momentânea opcionais em escalas independentes. |
| CARE-05 | Equipe por caso, leitura restrita e colaboração concorrente. |
| CARE-06 | Coleções privadas antes, durante e depois, com comparação acessível. |
| CARE-07 | Assinatura presencial isolada por instrumento. Convite remoto posterior. |
| CARE-08 | Retorno assistencial privado e reativação por interesses comerciais independentes. |
| CARE-09 | Direitos da titular, auditoria, guarda, incidentes e descarte. |
| CARE-10 | Contrato versionado e integração mínima com faturamento. Emissão fiscal futura. |
