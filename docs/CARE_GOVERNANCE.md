# Atendimento · documentos, proteção de dados e fronteira fiscal

[Fluxo do produto](ATENDIMENTO.md) · [Contratos técnicos](CARE_ENGINEERING.md) · Revisão de referências em 20/12/2026.

**Escopo brasileiro.** Requisitos de projeto para validação por responsável técnico, jurídico, privacidade e contabilidade. Não constituem parecer, modelo contratual pronto, certificação sanitária ou autorização profissional. Não usar informações reais ou assinatura com efeitos reais no desenvolvimento.

## Mapa de aplicabilidade

| Referência primária | Consequência para o produto | Decisão pendente por clínica |
|---|---|---|
| [Lei 13.643/2018, arts. 1º e 5º a 8º](https://www.planalto.gov.br/ccivil_03/_ato2015-2018/2018/lei/l13643.htm) | Separar funções e habilitações. Prever avaliação e programa de atendimento com técnicas e número de aplicações quando cabível. A lei exclui estética médica de seu escopo. | Quais profissões, atribuições, serviços e responsáveis estão habilitados? Cadastro no catálogo não confere habilitação. |
| [Anvisa, comunicado de 23/09/2026](https://www.gov.br/anvisa/pt-br/assuntos/noticias-anvisa/2026/anvisa-suspende-temporariamente-nota-tecnica-sobre-servicos-de-estetica) | A agência anunciou suspensão temporária dos efeitos da NT 2/2024, preservando as demais normas aplicáveis. Não usar essa nota como regra de validação ou formulário universal. | Reconsultar a situação da nota, atos posteriores e Vigilância Sanitária estadual e municipal antes da ativação. |
| [RDC Anvisa 63/2011, arts. 24 a 28](https://bvsms.saude.gov.br/bvs/saudelegis/anvisa/2011/rdc0063_25_11_2011.pdf) | No âmbito de serviços de saúde, prever identificação, procedimentos, autoria, legibilidade, guarda, integridade, confidencialidade e disponibilidade. O art. 27 trata de assinatura e carimbo no suporte físico. | Classificar o estabelecimento e cada atividade. Validar normas profissionais e sanitárias adicionais. Usar o padrão estruturado como decisão de qualidade também onde a RDC não incidir. |
| [LGPD, arts. 5º, 6º, 7º a 11, 14 a 20, 33, 37 a 39 e 46 a 49](https://www.planalto.gov.br/ccivil_03/_ato2015-2018/2018/lei/l13709compilado.htm) | Dados de saúde são sensíveis. Documentar finalidade, necessidade, base, responsáveis, compartilhamento, proteção e ciclo de vida. Imagens deste módulo recebem proteção equivalente pelo contexto. | Identificar controlador e operador por operação. Validar bases do art. 11 para cada finalidade sensível, inclusive a aplicabilidade restrita da tutela da saúde. |
| [Lei 13.787/2018, arts. 2º a 6º](https://www.planalto.gov.br/ccivil_03/_ato2015-2018/2018/lei/l13787.htm) | Quando se tratar de prontuário de paciente, o prazo mínimo geral antes de possível eliminação é 20 anos do último registro, inclusive para os originalmente eletrônicos pelo art. 6º, § 5º. Digitalização de papel e destruição do original têm requisitos próprios. | Confirmar enquadramento, prazos diferenciados, regras de arquivo e impedimentos. Nunca destruir originais com base em simples upload. |
| [MP 2.200-2/2001, art. 10](https://www.planalto.gov.br/ccivil_03/mpv/antigas_2001/2200-2.htm) e [Lei 14.063/2020, arts. 4º, 13 e 14](https://www.planalto.gov.br/ccivil_03/_ato2019-2022/2020/lei/l14063.htm) | Outros meios de comprovação de autoria e integridade podem ser admitidos nas condições legais. Para documentos de profissionais de saúde abrangidos pelo art. 14, prever assinatura avançada ou qualificada, observadas exceções e regras específicas. | Classificar documento e signatário separadamente. Não usar rubrica no tablet como prova automática desse nível. Receituários e atestados ficam fora do produto. |
| [Portal oficial da NFS-e](https://www.gov.br/nfse/pt-br) e [orientação sobre leiaute e IBS/CBS](https://www.gov.br/nfse/pt-br/noticias/nfs-e-nacional-confira-oas-rientacoes-sobre-leiaute-em-producao-regras-de-preenchimento-de-ibs-cbs-e-status-da-nota-tecnica-009/) | Isolar versões de leiaute, ambiente e vigência. Diferenciar publicação de uma nota técnica da entrada efetiva em produção. | Validar município, regime, natureza da operação, prestador, prazos e classificação na data do fato. Não presumir benefício fiscal pela palavra “estética”. |

Criar um perfil versionado por clínica, unidade e procedimento, com qualificação exigida, documentos, perguntas bloqueantes, regras de guarda, método de assinatura, fontes, vigência e aprovadores. Sem perfil aprovado, liberar apenas testes sintéticos. Mudanças entram por nova versão e revisão de casos em andamento. Nunca modificar documento já apresentado.

## Pacote documental

| Instrumento | Quem decide e quando | Efeito de recusa |
|---|---|---|
| Anamnese e confirmação de relato | A profissional documenta. A cliente pode confirmar o extrato que lhe pertence. | Registrar divergência, corrigir antes do aceite e revisar se é seguro prosseguir. |
| Plano, orçamento e contrato de prestação | Partes identificadas aceitam escopo, sessões, preço e obrigações antes da contratação. | Não marcar contratação. Preservar a avaliação quando permitida. |
| Consentimento informado do procedimento | Cliente ou representante validado, após explicação, perguntas e oportunidade de recusa. | Bloquear apenas o ato dependente. Manter possibilidade de orientação ou encaminhamento. |
| Aviso de privacidade | Disponibilizar finalidades, direitos, responsáveis e canal de atendimento. | Registrar entrega separadamente. Ciência não é autorização genérica. |
| Fotografias para acompanhamento | Aplicar fundamento documentado e colher autorização específica quando requerida. | Bloquear captura sem fundamento. Distinguir recusa opcional de requisito técnico essencial a revisar. |
| Uso externo de imagem | Por finalidade, meios, período e material. Desabilitado na primeira versão. | Sem publicação. Não condicionar atendimento a publicidade. |
| Comunicação comercial | Escolha livre de assunto e canal, inicialmente desmarcados. | Nenhuma oferta por aquele canal. Preservar as demais decisões. |
| Evolução profissional | Cada responsável subscreve seu ato conforme perfil. | Registrar pendência de autoria e preservar evidências, inclusive intercorrências. |

O modelo de procedimento inclui objetivo, região, alternativas, limitações, riscos, cuidados, possibilidade de interrupção, canal de suporte e resposta a dúvidas. O contrato inclui identificação das partes, escopo, sessões previstas, validade, preços em centavos, forma de pagamento, cancelamento, remarcação, restituição, responsabilidades e entrega de cópia. Não prometer resultado ou usar renúncia ampla a direitos. Texto jurídico e conteúdo técnico exigem aprovação antes de uso.

## Assinatura presencial no tablet

**A profissional prepara. A cliente assina.** O botão final “Passar para assinatura” deve aparecer após revisão do formulário. O consentimento prévio aplicável precisa estar resolvido antes da execução. Não exigir assinatura como condição para registrar fatos já ocorridos.

```mermaid
sequenceDiagram
    participant P as Profissional
    participant A as Aplicação Go
    participant D as Documentos
    participant C as Cliente no tablet
    P->>A: Revisar e passar para assinatura
    A->>D: Validar perfil e congelar versões
    D-->>A: Pacote e resumo de integridade
    A->>A: Suspender sessão profissional no dispositivo
    A-->>C: Abrir tela isolada de leitura
    C->>A: Decidir por documento e confirmar
    A->>D: Verificar titular, validade e versão
    alt Pacote válido
        D->>D: Gravar decisão e evidências uma vez
        D-->>C: Confirmação e opção de cópia
    else Alterado, vencido ou cancelado
        D-->>C: Interromper sem atribuir assinatura
    end
    C->>A: Devolver tablet
    A->>A: Invalidar sessão restrita
    P->>A: Reautenticar
    A-->>P: Reavaliar pendências e liberar atos permitidos
```

1. **Identidade.** Conferir presencialmente o titular conforme procedimento aprovado. Registrar método, agente, instante e resultado mínimo. Não fotografar documento por padrão. Se houver representação ou menoridade, bloquear o fluxo comum até validação de poderes, melhor interesse e procedimento próprio. Não declarar a profissional como representante por conveniência.
2. **Congelamento.** Gerar artefato legível e autossuficiente em bytes estáveis, com valores, versão e anexos explicitamente permitidos. Guardar resumo SHA-256 do conteúdo exato, versão do renderizador e referência privada. O cliente vê esse mesmo conteúdo antes de decidir. Sem links mutáveis ou modelos recalculados na leitura.
3. **Isolamento real.** Fazer navegação completa para tela restrita sem shell. Suspender no servidor a credencial da profissional nesse dispositivo e invalidar ações em outras abas da mesma sessão. Sem dados no histórico HTMX, cache, notificações de tela, sugestões, analytics ou armazenamento local. Descartar DOM sensível ao ocultar a tela e revalidar ao restaurar. Na entrega, usar dispositivo dedicado ou modo quiosque gerenciado, fechar outras abas e aplicações e bloquear prévias do sistema. O navegador sozinho não impede troca de aplicativo nem captura de tela.
4. **Decisão acessível.** Exibir identidade minimizada, texto completo com zoom, “Tirar dúvida”, “Recusar”, “Limpar assinatura” e “Confirmar”. Nunca pré-marcar escolhas. Captura por dedo ou caneta com área reorientável. Evitar pressão, velocidade e perfis biométricos. Não reutilizar um traço em outro documento. Oferecer alternativa acessível aprovada ou fluxo em papel controlado. Registrar papel como tal, sem fabricar assinatura eletrônica.
5. **Registro.** Guardar instrumento, signatário e papel, decisões, versão, método, evidência do vínculo de identidade, data UTC do servidor, operador que iniciou, resumo do original e do artefato final, resultado da verificação e identificador de auditoria. Proteger evidências contra alteração e verificar ao exportar. O hash detecta alterações quando comparado a uma referência confiável. Por si só não prova identidade ou vontade.
6. **Saída.** Expiração proposta de dez minutos de inatividade com aviso e opção de solicitar mais tempo, limite absoluto de trinta minutos. Cancelar ou expirar não equivale a recusar. Mostrar confirmação, oferecer cópia segura sem download automático em tablet compartilhado, registrar entrega ou pendência e apagar buffers locais. Retorno à profissional sempre exige nova autenticação conforme a política, inclusive MFA quando exigido.
7. **Mudança de conteúdo.** Invalidar sessões pendentes que abrangem o documento alterado. Nova versão requer nova manifestação para atos futuros. Preservar decisões anteriores, revogação, data efetiva e fundamento de guarda. Não reclassificar uma recusa como aceite nem preencher retroativamente.

**Futuro por e-mail.** Reaproveitar o mesmo pacote. Enfileirar convite neutro via outbox, sem anexos ou diagnóstico. Segredo aleatório de uso único, apenas digest persistido, validade curta, reenvio invalida anterior. Impedir registro em logs, referer e histórico persistente. GET de pré-visualização não consome convite nem assina. Exigir verificação independente adequada, troca por sessão restrita e POST explícito com proteção CSRF. A posse do e-mail não prova sozinha a identidade. Validar em Mailpit antes de qualquer integração externa.

## Categorias e reativação

**Decisão conservadora do produto.** Usar dois vocabulários sem conversão automática. A categoria assistencial organiza protocolos, equipe e retorno privado. O interesse comercial é escolhido de forma independente pela cliente em lista de temas amplos, como “Novidades do estúdio”. A profissional pode abrir esse formulário ao concluir o atendimento, sem sugestão derivada da queixa.

- Proibir envio ao CRM de caso, categoria clínica, região, condição, procedimento sensível, dor, satisfação, texto livre, mídia ou inferência equivalente. Não mascarar dado sensível com código, hash ou segmento de uma pessoa. Revisar também filtros derivados de compra e serviço que revelem saúde.
- Exemplo permitido pela política após validação da finalidade e canal — cliente interessada em novidades, sem compra no período e sem reserva futura recebe convite genérico. Exemplo bloqueado — selecionar quem relatou dor e divulgar outro procedimento. Acompanhamento pactuado gera tarefa privada com prazo, sem oferta.
- Os campos atuais `marketing_consent` e `marketing_opt_out` são insuficientes para comprovar finalidade, canal e versão. Conservar opt-out como veto global. Sem evidência específica, excluir da nova segmentação. Revalidar ao materializar, abrir WhatsApp manual e imediatamente antes do envio. Cancelar pendências após retirada e registrar apenas motivo operacional. Não prometer recolhimento de texto já entregue a aplicativo externo.
- Qualquer proposta de segmentação baseada em saúde exige análise própria do art. 11, inclusive § 4º quando houver compartilhamento entre controladores, riscos de discriminação e regras profissionais. Permanece fora desta entrega. [Orientação da ANPD sobre legítimo interesse](https://www.gov.br/anpd/pt-br/assuntos/noticias/anpd-lanca-guia-orientativo-sobre-legitimo-interesse).

## Privacidade e guarda

| Operação | Decisão antes do piloto | Evidência operacional |
|---|---|---|
| Atendimento e imagem | Mapear base por dado e finalidade, necessidade e acesso. Não presumir que contrato comercial basta para dados sensíveis. | Inventário, avaliação de risco, relatório de impacto como requisito interno, contratos com operadores e revisão de transferências internacionais. |
| Direitos da titular | Canal autenticado para confirmação, acesso, cópia, correção, revogação, oposição e pedidos de eliminação. Verificar representação, dados de terceiros e prazos por tipo de pedido. | Protocolo, decisão fundamentada, responsável e entrega rastreada. Correção clínica por adendo. Aplicar art. 19 às modalidades de confirmação e acesso. |
| Retenção | Separar prontuário, evidências, mídia, temporários, campanha, auditoria e documentos fiscais. Associar classe, fundamento, evento inicial, prazo, revisão e bloqueio de descarte. | Simular candidatos, revisar impedimentos e registrar destinação. Sem prazo validado, bloquear piloto. Não aplicar 20 anos indiscriminadamente. |
| Incidente | Operador comunica controlador sem demora injustificada. Conter, preservar evidência e avaliar risco ou dano relevante. Para comunicação exigível, observar regra geral de três dias úteis e eventuais regras específicas. | Registrar ciência, avaliação, titulares afetados, providências e comunicações conforme [ANPD](https://www.gov.br/anpd/pt-br/anpd/canais_atendimento/agente-de-tratamento/comunicado-de-incidente-de-seguranca-cis). Ensaio com dados sintéticos. |
| Encerramento da clínica | Definir custódia, continuidade, exportação verificada, comunicação e eliminação residual autorizada. | Backup cifrado, teste de restauração, trilha de exclusão reaplicada após recuperação e certificado de destinação quando aplicável. |

## Contrato e financeiro

O contrato aceito fixa condições comerciais e sua versão. A venda confirmada segue o domínio de faturamento existente. Recebimento, estorno, emissão fiscal e autorização sanitária têm transições independentes. Um cancelamento abre revisão de obrigações e ajustes, sem apagar prontuário nem emitir estorno automaticamente.

**Adaptador fiscal futuro.** Receber só prestador, tomador necessário, município, competência, código e descrição fiscal apropriada, valores, descontos, classificação e versão da regra. Proibir campos clínicos. Parametrizar vigências de IBS/CBS e demais tributos conforme regime e leiaute aplicáveis. Guardar ambiente, referência da venda, chave idempotente, protocolo, número da nota, versão de esquema e eventos de cancelamento ou substituição. Em resposta incerta, consultar situação antes de repetir. Conciliar vendas e documentos sem duplicar receita. Testar virada de vigência, arredondamento, rejeição, indisponibilidade e substituição em ambiente controlado. Emissão real e apuração tributária continuam fora do escopo.

## Registro de liberação por perfil

Copiar esta tabela para cada perfil de estabelecimento e procedimento, sem dados pessoais. Registrar o responsável por função, data, referência da evidência, vigência e próxima revisão. Pendência em requisito aplicável impede o piloto daquele perfil. Justificar itens inaplicáveis.

| Decisão | Responsável pela validação | Evidência mínima | Estado inicial |
|---|---|---|---|
| Enquadramento e atribuições | Responsável técnico e assessoria local | Norma vigente, licença e matriz de procedimentos e habilitações | Pendente |
| Instrumentos e assinaturas | Jurídico e responsável técnico | Texto aprovado, versão, signatários, método e alternativa acessível por documento | Pendente |
| Proteção de dados | Controlador e privacidade | Finalidades, bases, retenção, fornecedores, direitos e resposta a incidentes | Pendente |
| Custódia e acesso | Engenharia e segurança | Testes de isolamento, exportação, revogação, restauração e tablet físico | Pendente |
| Contrato e faturamento | Gestão e contabilidade | Regra comercial aprovada, conciliação e procedimento fiscal em uso, inclusive se externo | Pendente |
