# Atendimento, anamnese e prontuário

Acompanhe R01–R04 no [checklist](ROADMAP.md). Consulte a [versão local](CARE_LOCAL.md) e a [fila de fotos](CARE_MEDIA.md) antes de interpretar os requisitos abaixo como entregues.

**Especificação proposta em 20/12/2026 · CARE-01 a CARE-10 · [Demonstração parcial local e limites](CARE_LOCAL.md). Sem liberação para uso clínico.** Complementa o [MVP](MVP.md). A referência de código é a revisão `fe19e71`. Ver [engenharia e testes](CARE_ENGINEERING.md), [documentos e conformidade](CARE_GOVERNANCE.md) e [ordem de entrega](IMPLEMENTATION.md).

## Uma cliente, vários casos, uma história coerente

A profissional abre o atendimento a partir da reserva ou da ficha da cliente. Confere a identidade, vê somente os casos que pode acessar e registra as queixas sem repetir o cadastro. A cliente recebe o tablet apenas para ler e decidir sobre os documentos. Depois da devolução, a profissional retoma a sessão, registra o que efetivamente fez e agenda o acompanhamento.

**Exemplo fictício.** Lia relata desconforto na região A há cerca de seis meses e outra queixa na região B desde março. A primeira já recebeu três sessões em outro estabelecimento, com melhora parcial. A segunda ainda não foi tratada. Ana registra os dois casos na mesma entrevista e convida Bia apenas para o primeiro. Na visita seguinte, Bia vê o histórico de A, acrescenta uma evolução própria e compara duas fotos. Não descobre B por títulos, contagem, anexos, resultados de busca ou pelo termo de A. Lia aceita as fotos de acompanhamento, recusa divulgação e decide separadamente se deseja receber novidades.

### Diagrama de componentes

As caixas representam responsabilidades no mesmo monólito Go. As setas indicam chamadas ou dados autorizados. Nenhum novo serviço de rede é necessário para a primeira etapa.

```mermaid
flowchart TD
    Agenda[Agenda e Clientes] --> Web[HTTP Go e templates HTMX]
    Web --> Access[Autorização por clínica e caso]
    Access --> Care[Atendimento e evolução]
    Care --> Team[Equipe do caso]
    Care --> Intake[Anamnese e plano]
    Care --> Media[Galeria privada]
    Care --> Terms[Documentos versionados]
    Tablet[Modo cliente isolado] --> Gate[Sessão restrita de assinatura]
    Gate --> Terms
    Terms --> Evidence[Artefatos e evidências]
    Media --> Storage[Armazenamento privado]
    Evidence --> Storage
    Care --> Store[Stores e auditoria]
    Team --> Store
    Intake --> Store
    Media --> Store
    Terms --> Store
    Store --> DB[(PostgreSQL)]
    Preferences[Preferências comerciais da cliente] --> Eligibility[Elegibilidade por finalidade e canal]
    Eligibility --> Campaigns[Campanhas e tarefas]
    Sales[Vendas confirmadas] --> Billing[Financeiro e adaptador fiscal futuro]
```

**Fronteiras.** A relação com o prontuário não dá ao CRM autorização de leitura. Um retorno assistencial gera uma tarefa privada para a equipe. Uma oferta parte de preferências comerciais. A cobrança nasce no Financeiro. Assinar ou anexar uma imagem não altera o caixa.

## CARE-01 · Abrir a ficha

- Em **Agenda → Detalhe → Iniciar atendimento**, preencher cliente e reserva no servidor. Em **Clientes → Atendimento**, permitir consulta e criação avulsa com origem e motivo. Reabrir visita em curso em vez de duplicá-la após duplo toque. Não confundir visita com reserva nem com venda.
- Cabeçalho com nome de uso, identificador interno curto, confirmação de identidade por segundo atributo minimizado, data e hora locais, responsável e modo atual. Não mostrar foto clínica na lista geral. Ao trocar de cliente, limpar componentes, anexos temporários e estado de seleção.
- Resumo com casos autorizados, última evolução, próximos retornos e pendências. Um caso reúne uma queixa acompanhável ao longo do tempo. Uma visita pode atender vários casos. A entrevista agrupa o trabalho na tela, mas cada resposta pertence a um escopo explícito.
- Distinguir “Sem casos cadastrados” para quem pode criar de “Acesso indisponível” sem revelar casos de terceiros. Desativação cadastral bloqueia novos atendimentos e preserva acesso histórico autorizado conforme política.

## CARE-02 · Anamnese com múltiplas queixas

Use página dedicada com salvamento por seção. O primeiro bloco identifica a entrevista, modelo e versão, data, autora e fonte do relato. Em **Adicionar queixa**, abrir um bloco repetível com foco no título. Oferecer **Vincular caso existente** para acompanhamento. Exibir índice dos blocos, pendências e ação de desfazer remoção de rascunho. A revisão final discrimina cada caso e mostra o que será compartilhado.

| Grupo | Dados e regras de captura |
|---|---|
| Identificação do caso | Título curto, localização ou região, lateralidade se pertinente, objetivo da cliente, categoria principal e categorias secundárias versionadas da clínica. Permitir “Em avaliação”. Não inferir diagnóstico. |
| Cronologia | Início exato, mês, ano, duração aproximada com unidade ou desconhecido. Guardar precisão, data de referência e relato original. Se houver data exata, derivar duração na data da entrevista. Nunca converter “há meses” em data inventada. |
| Tratamento prévio | Sim, não, desconhecido ou preferiu não informar. Se sim, lista repetível com técnica relatada, período, duração, sessões, frequência, resultado, intercorrências e situação atual. Distinguir início da queixa de início do tratamento. |
| Relato e dor | Texto da cliente separado da observação profissional. Presença, localização, frequência, fatores relatados e intensidade opcional inteira de 0 a 10, com âncoras “sem dor” e “pior dor imaginável”. Ausente, não avaliada e recusada são respostas diferentes. |
| Segurança | Perguntas condicionais previstas no protocolo aprovado para o procedimento, com respostas, data da confirmação, alertas, profissional que revisou e decisão justificada. Evitar coleta extensa sem finalidade. Bloqueios obrigatórios impedem iniciar, mas permitem documentar avaliação, recusa ou encaminhamento. |
| Plano | Objetivo acordado, procedimentos propostos, quantidade prevista de sessões, intervalo, responsável e próxima revisão. Separar plano de execução e de pacote vendido. |

**Histórico compartilhado.** Perguntas comuns são feitas uma vez. Para reutilizar uma resposta, a autora revisa e confirma quais casos precisam dela. Gravar uma versão vinculada a cada destino autorizado. Uma anotação sobre B nunca acompanha automaticamente A. Alterar uma resposta relevante gera pendência de revisão nos destinos permitidos, sem reescrever o passado. Modelos publicados são imutáveis e preservam texto, opções, unidades e regras condicionais. Ao ocultar uma pergunta condicional, confirmar descarte do valor anterior antes de enviar.

## CARE-03 · Prontuário e evolução

A linha do tempo distingue relato, avaliação, plano, procedimento realizado, observação, intercorrência, imagem, decisão documental, retorno e adendo. Ordenar por ocorrência, com data de registro visível se retroativa. Entrada tardia exige justificativa. Documentar também atendimentos interrompidos ou sem procedimento.

| Seção da evolução | Contrato mínimo |
|---|---|
| Contexto | Cliente, caso, visita, local, instante, autora autenticada, executora e participantes. Guardar qualificação e registro quando aplicáveis, inclusive no histórico após mudança cadastral. |
| Relato | Alteração desde a última visita, percepção e dor atual. Origem e data explícitas. |
| Observação | Achados, condições relevantes, medidas com unidade, revisão de restrições e decisão de prosseguir, adiar, interromper ou encaminhar. |
| Execução | O que de fato ocorreu, região, técnica, início e fim. Quando pertinente, produto, fabricante, lote, validade, regularização, equipamento, identificação e parâmetros com unidade. Preservar o nome usado na época. |
| Resultado | Resposta imediata, comentários individualizados da executora, intercorrência, ação, pessoa acionada e acompanhamento. Registro interno não substitui eventual notificação obrigatória. |
| Continuidade | Orientações entregues, próximo contato, prazo, responsável e motivo de alta, pausa ou retorno. |
| Autoria | Finalização datada com mecanismo de subscrição exigido para o perfil. Cada participante registra a própria contribuição. Adendo preserva original, referência, motivo, autora e instante. |

**CARE-04 · Percepção momentânea.** Pergunta opcional “Como você se sente com o resultado neste momento?”. Escala 1 a 5 com rótulos de muito insatisfeita a muito satisfeita, comentário facultativo, etapa antes/imediatamente após/retorno, instante, pessoa que respondeu e quem registrou. Permitir pular. Uma resposta posterior acrescenta uma medição. Não transformar falta de resposta em zero, confundir satisfação com dor ou inferir eficácia. A profissional pode transcrever a resposta verbal, identificando a fonte. O tablet de assinatura não abre a evolução.

## CARE-05 · Colaboração e leitura

| Participante | Leitura | Escrita ou decisão |
|---|---|---|
| Responsável habilitada e atribuída | Caso e documentos liberados | Plano, própria evolução, atribuição e encerramento com passagem de responsabilidade |
| Colaboradora atribuída | Escopo e período concedidos | Própria contribuição e anexos se permitido. Não altera entrada alheia |
| Observadora | Resumo e registros permitidos | Somente leitura. Sem edição, download de original, exportação ou convite |
| Recepção, financeiro, gestão ou suporte sem atribuição | Apenas o necessário à atividade administrativa | Sem acesso ao conteúdo, inclusive para proprietária e administradora global |
| Cliente no tablet | Apenas o pacote selecionado e identificação mínima | Ler, aceitar, recusar ou cancelar. Sem acesso à ficha ou navegação interna |

Permissões adicionais independentes para imagens, exportação, atribuição e publicação documental. **Ver como leitura** oculta controles para revisão, mas não substitui o perfil restrito no servidor. A equipe aparece com função, vigência, status do convite e tarefas. Transferência exige aceite da sucessora antes de retirar a última responsável ativa. Saída imediata por revogação bloqueia o acesso e coloca o caso na fila restrita de redistribuição. Nunca manter uma permissão vencida para satisfazer a regra de continuidade.

Duas profissionais podem registrar notas distintas em paralelo. Em conflito no mesmo rascunho, preservar o texto ainda autorizado em memória, mostrar autora, horário e diferenças por campo, oferecer recarregar ou registrar nova contribuição. Não sobrescrever silenciosamente. A atualização da equipe pode usar consulta incremental enquanto a tela estiver visível. Chat e edição conjunta caractere a caractere ficam fora da primeira entrega.

## CARE-06 · Galeria de acompanhamento

- Uma coleção por caso e objetivo, com vários registros **Antes**, **Durante** e **Depois**. Cada imagem pertence a uma visita ou importação identificada. Registrar data da captura e precisão, origem, responsável, região, ângulo, lado, observações e documento aplicável. Data de upload é separada.
- Permitir câmera ou seleção múltipla no dispositivo da profissional, prévia, revisão da cliente e do caso, progresso e repetição por arquivo. A profissional pode anexar arquivo fornecido pela cliente, registrando a origem. Envio remoto pela cliente exigirá permissão específica futura.
- Escolher duas imagens por data e ângulo, lado a lado ou alternadas no celular. Mostrar datas, legendas, divergência de posição e origem. Zoom e alternância por botões acessíveis. Sem retoque, embelezamento ou ajuste destrutivo. Identificar quando não existe par comparável.
- Separar registro assistencial, uso educacional e divulgação. Galeria privada por padrão. Publicação externa fora do módulo. Revogar divulgação não apaga automaticamente evidência sujeita a guarda.

## CARE-07 a CARE-10 · Decisões que atravessam módulos

- **CARE-07** — [Assinatura presencial](CARE_GOVERNANCE.md#assinatura-presencial-no-tablet) ao fim do formulário e antes do ato que depende dela. Envio por e-mail entra em etapa posterior.
- **CARE-08** — [Categorias e reativação](CARE_GOVERNANCE.md#categorias-e-reativação) com escolha explícita de interesses comerciais e bloqueio de uso indevido da história clínica.
- **CARE-09** — [Privacidade e guarda](CARE_GOVERNANCE.md#privacidade-e-guarda) com cópia, correção, revisão de acesso, incidentes e descarte controlado.
- **CARE-10** — [Contrato e financeiro](CARE_GOVERNANCE.md#contrato-e-financeiro) com versão aceita, orçamento e conciliação independentes.

## Experiência de uso e aceite visual

- **Desktop** — Cabeçalho compacto, resumo e abas com links reais para Casos, Evoluções, Imagens, Documentos e Equipe. Coluna lateral de contexto no caso aberto. Gaveta para leitura breve e convite. Página inteira para anamnese longa. Sem modal dentro de modal.
- **Celular e tablet** — Uma coluna, índice recolhível das queixas, navegação por etapas, ação principal alcançável sem cobrir o último campo ou teclado. Em modo cliente, desaparecer completamente a navegação da clínica. Suportar orientação horizontal e vertical.
- **Padrão visual** — Paleta e tokens do [design system](DESIGN_SYSTEM.md), temas claro e escuro, foco visível, alvos preferenciais de 44 px, textos redimensionáveis, status por texto e ícone. Exibir “Salvando”, “Salvo às …”, “Alterado por outra profissional” e “Não foi possível salvar” com anúncio acessível. Nunca indicar sucesso antes da confirmação.
- **Falhas** — Sem conexão, avisar e bloquear assinatura e conclusão. Rascunho temporário apenas em memória enquanto a sessão continuar autorizada. Sem JS, preservar formulários, páginas de detalhe, envio por arquivo e paginação. Se o método de assinatura exigir JS, oferecer procedimento alternativo aprovado, jamais simular aceite.
- **Critério de saída** — Repetir o exemplo de Lia em 320, 390, 768 e 1440 px, tablet em ambas as orientações, zoom de 200%, teclado e leitor de tela. Usar exclusivamente pessoas e arquivos sintéticos nas evidências. Vincular resultados à [matriz CARE](CARE_ENGINEERING.md#matriz-de-testes).
