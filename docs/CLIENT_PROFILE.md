# Perfil opcional e preferências para campanhas

Proposta ligada a [R01, R04 e R09](ROADMAP.md), CL-01/02, CA-01/02/03, MSG-01/02/03, AL-01 e CARE-08/09. Esta revisão especifica o impacto. Não cria colunas, formulários de coleta ou novas audiências. Continua possível agendar, comprar e ser atendida sem responder.

## Decisão de produto

Uma pessoa pode desejar receber novidades sobre cuidados com barba ou eventos de diversidade sem revelar gênero ou orientação sexual. Perguntar diretamente quais assuntos ela quer receber. Usar linguagem neutra na ausência de preferência. Nunca deduzir identidade por nome, foto, procedimentos, pronomes, renda ou histórico clínico.

| Pedido | Representação proposta | Uso e limites no MVP |
|---|---|---|
| Faixa etária | Faixa autodeclarada opcional com data de atualização, ou cálculo no fuso da clínica se houver nascimento legitimamente disponível para essa finalidade. Não exigir data completa. | Sugestão de faixas adultas 18–24, 25–34, 35–44, 45–54, 55–64 e 65+. Não presumir maioridade. Sem seleção demográfica de menores ou idade desconhecida. |
| Gênero | Autodescrição opcional com opção de não responder. Separar nome de uso, forma de tratamento e pronomes. | Personalizar a forma de tratamento escolhida. Não selecionar campanha por gênero. Evitar campo livre em templates ou relatórios. |
| Pertencimento LGBT+ | Gênero, orientação sexual e pertencimento são dimensões distintas. Um indicador binário pode expor informação íntima. | Não criar marcador LGBT+, lista, inferência ou público semelhante. Oferecer inscrição aberta a todas as pessoas em temas ou eventos, sem atribuir identidade. Se surgir outra finalidade, exigir análise específica antes de coletar. |
| Profissão | Categoria de ocupação autodeclarada, sem empresa ou cargo detalhado. | Preferir horários desejados para campanhas de encaixe. Avaliar filtro por categoria ampla somente com finalidade aprovada e escolha específica. |
| Renda | Faixa opcional com moeda, período e data de referência, sem comprovante ou valor exato. Definir renda individual ou familiar antes de qualquer coleta. | Preferir faixa de orçamento por serviço ou interesse em promoções. Renda fica fora da coleta inicial e da seleção individual. Não alterar preço, crédito ou acesso. |
| Outros interesses | Assuntos, canais, frequência, horários e preferência por ofertas. | Usar somente escolhas positivas e atuais. Não usar anamnese, imagens, termos ou comentários de profissionais como fonte. |

Se uma campanha for voltada a eventos de inclusão, divulgar de forma ampla ou mediante inscrição voluntária naquele evento. Não exibir o tema íntimo em notificações de tela bloqueada nem transferir participantes para outra lista. Avaliar risco de inferência mesmo quando a lista usa um nome neutro.

## Impacto nas funcionalidades atuais

| Área | Alteração necessária | Critério de aceite |
|---|---|---|
| Cadastro, edição e importação | Bloco opcional separado, texto curto de finalidade, opções ignorar, corrigir e retirar. | Cadastro antigo segue válido. Em branco não significa recusa nem aceite. Nenhum preenchimento retroativo automático. |
| Central da cliente e equipe | Aba de preferências com permissão por clínica e finalidade. Diferenciar consultar, editar e segmentar. | Sem dados no cartão, autocomplete, URL, busca global ou HTML de perfil sem autorização, inclusive após revogação. |
| Agenda, catálogo e atendimento | Nenhuma dependência desses campos para reserva, pacote ou prontuário. | Recusa não muda disponibilidade, preço, prioridade ou orientação de atendimento. |
| Campanhas e recorrência | Começar por interesses, canal e horário. Guardar versão dos critérios e reconciliar tarefas pendentes a cada alteração. | A prévia e a geração usam a mesma regra. Reavaliar elegibilidade a cada ocorrência e antes de abrir WhatsApp ou entregar e-mail. |
| Templates, alertas e fila | Lista explícita de variáveis permitidas. Separar marketing de aviso operacional. | Retirar permissão cancela tarefas comerciais pendentes. Não incluir perfil em texto pronto, título de alerta, link, log ou diagnóstico. Não prometer revogar mensagens já entregues. |
| Financeiro e dashboards | Sem mudança nas vendas ou projeções financeiras. Se aprovado, calcular estatísticas agregadas em background por clínica e período. | Exibir denominador e cobertura das respostas. Suprimir grupos pequenos e cruzamentos que permitam identificação. Nenhum perfil individual no painel global. |
| Exportação, exclusão e backup | Incluir respostas e permissões no fluxo de direitos, com retenção e descarte definidos por finalidade. | Testar retificação, retirada, expiração, restauração e reaplicação das revogações antes da retomada dos envios. |

## Persistência e concorrência propostas

1. Manter o cadastro básico intacto. Antes de migrar, verificar campos e permissões de contato já existentes. Separar preferências comerciais por clínica, cliente, tema, finalidade e canal. Não duplicar uma fonte de verdade.
2. Registrar estado, versão do aviso, origem, instante, responsável e revisão para escrita concorrente. Histórico mínimo de mudanças com acesso restrito. Não replicar respostas pessoais na auditoria. Definir base de tratamento e retenção antes de habilitar cada campo.
3. Tratar ausência, recusa e autorização como estados distintos. Negativa atual prevalece sobre segmentos salvos e importações antigas. Uma gravação com versão obsoleta deve falhar sem reativar uma permissão.
4. Ao retirar autorização, invalidar tarefas e projeções na transação. Antes de cada saída, revalidar o escopo e a revisão atual. Se a entrega externa já começou, registrar a situação sem prometer cancelamento retroativo.
5. Usar consultas parametrizadas, índices orientados aos filtros aprovados e cursor limitado à clínica e à versão da audiência. Não transferir respostas ao navegador para filtrar a lista. Medir custo com dados sintéticos.

## Exemplos de aceite

- Uma cliente aceita ofertas por e-mail à tarde e recusa WhatsApp. A campanha de horários livres só pode gerar a tarefa do canal autorizado. O lembrete da reserva segue sua regra operacional independente.
- Uma campanha anual é agendada em janeiro e a pessoa retira a autorização em março. Em abril ela não integra a audiência nem uma tarefa anterior reutilizável. Repetir o teste com dois workers e uma aba desatualizada.
- Duas pessoas têm as mesmas preferências e históricos comerciais, mas identidades, renda e prontuários distintos. Os resultados de elegibilidade e preços permanecem iguais.
- Testar os limites das faixas, aniversário no fuso da clínica, resposta antiga, recusa e ausência de informação. Verificar API, HTML parcial e completo, logs, links, CSV e painéis com duas clínicas.
- Relatórios com grupos pequenos ou inferíveis por subtração devem ocultar a informação. Definir limiar e combinações permitidas antes de liberar relatórios.

## Governança

Consultar [governança CARE](CARE_GOVERNANCE.md) e a [LGPD, arts. 5º, 6º, 7º, 8º, 11, 14, 18 e 46](https://www.planalto.gov.br/ccivil_03/_ato2015-2018/2018/lei/l13709.htm). A lei inclui vida sexual entre os dados sensíveis. A política de produto acima é deliberadamente conservadora diante do risco de exposição e discriminação. Consentimento genérico de cadastro, atendimento ou fotografia não habilita marketing. Revisar finalidade, necessidade, fundamento, transparência e riscos de cada uso com o responsável por privacidade antes de ativar qualquer novo tratamento.
