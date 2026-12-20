# Engenharia do atendimento · contrato para implementação

[Produto e diagrama de componentes](ATENDIMENTO.md) · [Políticas e assinatura](CARE_GOVERNANCE.md) · [Arquitetura](ARCHITECTURE.md) · [Testes gerais](TESTING.md)

Consultar a [implementação parcial e rotas reais](CARE_LOCAL.md) antes de alterar o código. Os nomes abaixo descrevem o alvo de arquitetura. Não criar endpoints vazios, migrations ou flags de fachada ao ler este documento. Começar pela fase C0 de [IMPLEMENTATION.md](IMPLEMENTATION.md).

## O que reaproveitar

Na revisão `fe19e71` há `accounts`, `memberships`, `professionals`, `clients`, `catalog_items` e `appointments`. Conferir [0002](../internal/platform/database/migrations/0002_tenancy_and_roles.sql), [0003](../internal/platform/database/migrations/0003_catalog_and_clients.sql) e [0004](../internal/platform/database/migrations/0004_appointments_and_projections.sql). A profissional de agenda pode ter `member_account_id` nulo. Nome, e-mail ou presença na agenda nunca estabelecem autoria. A associação atual exige pelo menos um dos três papéis existentes. Não conceder `operator` como atalho para acesso clínico independente.

| Local proposto | Responsabilidade |
|---|---|
| `internal/care` | Tipos concretos, regras, política de acesso, casos, entrevistas, equipe, visitas e evoluções. Separar arquivos por comportamento. Métodos recebem contexto e ator autenticado. |
| `internal/care/documents` | Modelos, congelamento, decisões, subscrição e sessão restrita. Sem dependência do pacote pai. |
| `internal/care/media` | Fluxo de upload, quarentena, derivação de miniaturas e autorização de entrega pelo serviço chamador. Armazenamento privado por adaptador. |
| `internal/platform/database/migrations` | Próximo número livre após sincronizar a branch. Chaves compostas, constraints, índices e backfill reversível. Nada de HTML, renderização ou regra de negócio em DDL. |
| `internal/platform/web` | Handlers, CSRF, autorização inicial, presenters, páginas e fragmentos. Revalidar autorização no serviço. Sem SQL direto. A tela de assinatura usa layout e rotas próprios. |
| `internal/platform/web/scss/components` e `assets/js` | Estender componentes compartilhados. Carregar galeria e captura por demanda, inclusive após troca HTMX. Remover listeners, URLs de objetos e buffers ao desmontar. |
| `internal/clients`, `campaigns`, `billing` | Preferências comerciais, tarefas e venda ficam nos domínios existentes. Proibir importação de prontuário por campanhas, mensagens e dashboards. |

Usar Go idiomático, composição e interfaces pequenas no consumidor apenas para fronteiras reais como armazenamento e verificação de assinatura. Sem repositório genérico ou camada HTTP paralela. Estender [TestDependencyBoundaries](../internal/architecture_test.go) para `care` e subpacotes. Verificar dependências e consultas reais, pois o teste de imports sozinho não impede leitura indevida por SQL. Usar projeções com lista explícita de colunas e separar privilégios de banco para fluxos de marketing.

## Modelo relacional proposto

```mermaid
erDiagram
    CLIENT ||--o{ CARE_CASE : possui
    CLIENT ||--o{ ENCOUNTER : visita
    ENCOUNTER ||--|{ ENCOUNTER_CASE : abrange
    CARE_CASE ||--o{ ENCOUNTER_CASE : acompanha
    CARE_CASE ||--|{ CASE_MEMBER : atribui
    MEMBERSHIP ||--o{ CASE_MEMBER : participa
    ENCOUNTER_CASE ||--o{ INTAKE_REVISION : historia
    INTAKE_REVISION ||--o{ PRIOR_TREATMENT : detalha
    ENCOUNTER_CASE ||--o{ CARE_ENTRY : registra
    CARE_ENTRY ||--o{ CARE_ENTRY : complementa
    ENCOUNTER_CASE ||--o{ EXPERIENCE_SAMPLE : mede
    CARE_CASE ||--o{ MEDIA_COLLECTION : agrupa
    MEDIA_COLLECTION ||--o{ CARE_ASSET : contem
    ENCOUNTER_CASE ||--o{ DOCUMENT_INSTANCE : apresenta
    DOCUMENT_INSTANCE ||--o{ DOCUMENT_DECISION : recebe
```

O diagrama mostra o estado persistido de uma visita com casos. Caso ativo normalmente tem responsável. A exceção por revogação imediata entra em `awaiting_assignment`. Documento com vários casos exige tabela de junção e autorização sobre **todos** os casos para leitura integral. Preferir instrumentos por caso e agrupar apenas na apresentação ao titular. Contratos comerciais sem conteúdo assistencial têm vínculo próprio com a cliente.

### Chaves e restrições

Tabelas de negócio levam `clinic_id` obrigatório. Usar ID interno e identificador público opaco. FKs compostas devem garantir que filha e pai pertençam à mesma clínica **e à mesma cliente**. Para referências cruzadas, criar primeiro as chaves únicas correspondentes nas tabelas pai. Nunca confiar na mera coincidência de IDs locais. Guardar instantes em `timestamptz` e datas parciais com precisão explícita. Evitar cascata destrutiva em prontuários.

| Tabela ou conjunto | Contrato de dados |
|---|---|
| `care_capabilities` e `care_profiles` | Vínculo ativo, capacidade, escopo, concedente, validade, habilitação verificada e perfil regulatório versionado. Migrar o CHECK atual de memberships para comportar papel clínico exclusivo com negação por padrão. Não alterar permissões comerciais existentes. |
| `care_cases` | Cliente, título protegido, estado, início relatado, precisão, responsável lógico via equipe, `version` e última atividade. Único por `(clinic_id,client_id,id)`. Categoria em `care_categories` e N:N `case_categories` com versão, inativação e uma principal por caso. |
| `case_members` | Caso, membership, função, permissões específicas, convite, aceite, vigência, revogação e motivo. Índice único parcial de responsável ativo, sem duplicar vínculo ativo. Validar ao menos uma responsável na ativação e transferência sob lock do caso. Histórico de autoria independente da conta ativa. |
| `care_encounters` e `encounter_cases` | Cliente, origem, reserva opcional, instante e estado. Uma visita por reserva vinculada por índice único parcial. Junção única por clínica, cliente, visita e caso. Atendimento avulso usa chave de idempotência. |
| `intake_templates`, `intake_revisions` e `prior_treatments` | Modelo publicado imutável. Revisão por vínculo da visita e caso. Campos consultáveis tipados. Respostas condicionais por chave estável, tipo e versão validados no servidor, JSONB apenas para extensões limitadas. Vários tratamentos ordenados, sem concatenar relatos. |
| `care_plans`, `care_entries` e `procedure_items` | Plano revisável, ocorrência, executora, autora, estado, revisão, entrada anterior e motivo de adendo. Materiais e parâmetros por execução. Bloquear UPDATE e DELETE de finalizadas pelo papel da aplicação. Processo de destinação separado. |
| `experience_samples` | Vínculo, tipo, fase, fonte, instante, escala e valor anulável. CHECK de dor 0–10 ou satisfação 1–5, motivo obrigatório quando ausente. |
| `media_collections` e `care_assets` | Caso, fase, sessão opcional, ângulo, origem, fundamento, chave opaca, checksum, tipo verificado, tamanho, estado, derivado e classe de retenção. Proibir comparação cruzada indevida. |
| `document_templates`, `document_instances`, `document_decisions` | Modelo e versão, artefato selado, signatário e papel, método exigido, hash, evento e evidência. Uma decisão consumada por instância e signatário previsto. Revogação e substituição como eventos posteriores. |
| `signing_sessions` e `signing_items` | Digest do segredo, pacote fechado, destinatário, operador iniciador, expiração, versão, estado e consumo. Vínculo único por item. Pacote pode terminar com decisões diferentes. |
| `care_audit_events` e `care_requests` | Auditoria restrita e append-only. Deduplicação por clínica, principal, operação e chave. Digest autenticado do comando canônico para evitar cópia do conteúdo sensível. Resultado por referência e reautorização no replay. |
| `marketing_preferences` | Fora de `care`. Cliente, finalidade, tema comercial, canal, texto e versão da manifestação, fonte, data, retirada. Sem FK para caso, anamnese ou imagem. |

Exemplo de integridade, ilustrativo e dependente do esquema final. Ambas as tabelas pai precisam de UNIQUE nas três colunas referenciadas.

```sql
CREATE TABLE encounter_cases (
    clinic_id bigint NOT NULL,
    client_id bigint NOT NULL,
    encounter_id bigint NOT NULL,
    case_id bigint NOT NULL,
    PRIMARY KEY (clinic_id, client_id, encounter_id, case_id),
    FOREIGN KEY (clinic_id, client_id, encounter_id)
        REFERENCES care_encounters (clinic_id, client_id, id) ON DELETE RESTRICT,
    FOREIGN KEY (clinic_id, client_id, case_id)
        REFERENCES care_cases (clinic_id, client_id, id) ON DELETE RESTRICT
);
```

## Ciclo de vida e concorrência

```mermaid
stateDiagram-v2
    [*] --> draft
    draft --> in_review
    in_review --> draft: corrigir
    in_review --> pending_signature: exige subscrição
    in_review --> finalized: perfil dispensa subscrição
    pending_signature --> finalized: evidência válida
    pending_signature --> draft: invalidar versão pendente
    finalized --> [*]
```

O diagrama vale para uma entrada profissional. Adendo nasce como outra entrada. Caso usa `open / paused / awaiting_assignment / closed`, com reabertura justificada. Visita usa `draft / in_progress / completed / interrupted / cancelled`. Instrumento usa `prepared / presented / accepted / declined / expired / superseded`. Uma decisão sobre um termo não finaliza a visita. Estado de agenda continua sob o domínio existente.

1. Carregar ator da sessão, verificar clínica ativa, capability, escopo, vigência e caso. Para criar o primeiro caso, exigir capacidade específica e vínculo de atendimento autorizado. Não derivar acesso do papel owner. Sem leitura lateral dos casos existentes.
2. Em transação curta, bloquear na mesma ordem associação, caso, vínculo e rascunho. Revalidar direitos dentro da transação. Revogação usa a mesma ordem. Para operações multicaso ordenar IDs e validar todos antes de gravar. Escritas anteriores confirmadas de outras seções não são descartadas.
3. Reclamar chave idempotente e comparar conteúdo. Mesmo comando devolve o resultado anterior autorizado. Conteúdo diferente devolve `409 IDEMPOTENCY_CONFLICT`. Serializar edição por `WHERE version = $expected AND state = 'draft'`, incrementar versão e conferir linhas afetadas. Uma edição concorrente não permite finalizar uma versão antiga. Usar versões por seção, sem travar todos os casos de uma cliente.
4. Registrar mudança, auditoria e evento necessário na mesma transação. Sem chamada de rede ou upload com lock aberto. Rollback em erro. Se a resposta se perder, consultar resultado por chave. Repetição de decisão no tablet devolve apenas recibo mínimo dentro da sessão autorizada. Credencial consumida não reabre o pacote.
5. Verificar documentos obrigatórios no comando que inicia o procedimento. Se existir pendência, impedir a execução planejada e permitir registrar ocorrência, recusa e providências. Não expor conteúdo em outbox comum ou mensagens técnicas.

## Rotas e interação

Rotas propostas. `{id}` representa identificador opaco autorizado. A clínica vem da sessão. GET não escreve. POST inclui CSRF, versão e chave idempotente quando aplicável. HTML completo e fragmentos compartilham a mesma política. Usar `303` após sucesso HTML e resposta parcial com foco restaurado em HTMX.

| Método e rota | Entrada e efeito |
|---|---|
| `GET /clients/{id}/care` | Resumo paginado e autorizado. Caso sem permissão não entra na contagem. |
| `POST /care/encounters` | Abrir visita por reserva ou cliente. Responder com a existente no replay. |
| `POST /care/encounters/{id}/cases` | Criar ou vincular queixa, sem misturar clientes. HTML permite adicionar uma por vez. |
| `GET /care/cases/{id}` e `GET /care/cases/{id}/timeline` | Modo leitura, filtros e cursor. Não buscar binários. |
| `POST /care/cases/{id}/members` e `POST /care/assignments/{id}/revoke` | Convite e revogação. Comandos distintos de aceite e transferência confirmada. |
| `POST /care/intakes/{id}/sections` | Salvar seção validada com versão. Em resposta atrasada descartar atualização obsoleta da UI. |
| `POST /care/entries/{id}/finalize` e `POST /care/entries/{id}/addenda` | Subscrição conforme perfil e correção sem sobrescrever. |
| `POST /care/collections/{id}/assets` e `GET /care/assets/{id}/preview` | Upload controlado e leitura autenticada de derivado. Permissão separada para original. |
| `POST /care/encounters/{id}/handoff` | Selar pacote, suspender credencial e iniciar sessão restrita. Navegação completa, sem swap no shell. |
| `GET /signing` e `POST /signing/decisions` | Apenas itens da sessão de assinatura. Recusar sessão profissional comum. Nenhuma consulta arbitrária por ID. |
| `POST /signing/finish` | Encerrar, invalidar e redirecionar para reautenticação. |
| `POST /care/cases/{id}/exports` | Solicitação auditada e minimizada com reautenticação. Revalidar no processamento e na retirada. |

**Falhas tipadas.** Usar `internal/platform/fault` e [ERROR_HANDLING.md](ERROR_HANDLING.md). Propostas novas em inglês. `404 RESOURCE_NOT_FOUND` para objeto fora do escopo, `403 CARE_ACTION_DENIED` para ação proibida em caso visível, `409 CARE_VERSION_CONFLICT`, `409 DOCUMENT_SUPERSEDED`, `410 SIGNING_SESSION_EXPIRED`, `413 MEDIA_TOO_LARGE`, `422 CARE_REQUIREMENTS_PENDING` e `503 CARE_STORAGE_UNAVAILABLE`. Operações como `care.entry.finalize`. Preservar causa internamente, sanitizar no limite de logs, UI localizada e erros associados ao campo. Tratar respostas 4xx em HTMX explicitamente, sem trocar o documento inteiro dentro da gaveta.

### Exemplo de conflito entre duas profissionais

Ana e Bia leem a seção autorizada na versão 7. Ana salva e recebe a versão 8. Bia tenta salvar a 7. O servidor verifica o acesso atual antes de devolver `409 CARE_VERSION_CONFLICT`, sem incluir conteúdo de outras seções. A UI mantém o rascunho de Bia e oferece comparar a versão 8. Após decisão explícita, Bia envia a versão 8 com nova chave. Se o acesso tiver sido revogado, descartar o rascunho local, remover o fragmento e negar inclusive a comparação. Bloquear respostas antigas de autosave por contador de requisição por seção. Nunca repetir automaticamente uma escrita rejeitada.

**Exemplo de teste de aceitação.** Guardar no caso B um marcador sintético único. Abrir A com a conta restrita, testar documento completo, fragmentos HTMX, exportação, mídia, logs e erros. Verificar ausência do marcador nos bytes das respostas, inclusive campos ocultos. Repetir com a conta responsável por B como controle positivo. Usar um segundo cliente da mesma clínica no teste de chave estrangeira, pois isolar somente clínicas não cobre essa falha.

## Segurança operacional e desempenho

- Cache privado desabilitado com `Cache-Control: no-store` em HTML, fragmentos, binários e exportações. Sem cache de CDN, service worker, localStorage, IndexedDB ou histórico HTMX. Sem dados sensíveis em URL, título de página, logs, analytics ou exceções. Proteger sessão, CSRF, origem, CSP e enquadramento. Negar acesso quando a auditoria obrigatória estiver indisponível.
- Auditar leitura, acesso negado, convite, exportação, mídia, impressão solicitada, alteração, decisão e descarte. Guardar ator, clínica, recurso pseudonimizado, ação, finalidade, instante, resultado e request ID em trilha de acesso separado. Sem conteúdo, segredo ou traço. Proteger contra adulteração e testar restauração. Métricas de latência, conflitos, falhas e filas sem rótulos por pessoa.
- Mídia proposta em armazenamento privado fora da raiz pública, cifrado com gestão de chaves separada. Validar streaming, formato real e decodificação. Limites iniciais configuráveis de 10 arquivos, 10 MiB por arquivo e 24 megapixels por imagem. Aceitar JPEG e PNG na primeira entrega, rejeitar SVG e formatos não suportados com orientação. Isolar upload até validação. Gerar derivados sem EXIF ou GPS. Quando o original precisar ser preservado, selar separadamente sob acesso restrito. Não sobrescrever bytes assinados.
- Fluxo de mídia `pending → quarantined → ready / rejected`. Banco e armazenamento não têm transação distribuída. Usar chave opaca única, confirmação após checksum, descarte de órfãos com carência e reconciliação idempotente. Não remover objetos sob retenção ou bloqueio. Backup inclui metadados, objetos e recuperação das chaves. Testar perda de objeto e de banco separadamente.
- Paginar histórico por `(occurred_at DESC, id DESC)` com índice prefixado por clínica e caso. Buscar 26 para exibir 25, cursor opaco AES-GCM de `internal/platform/pagination` vinculado ao escopo e filtro. Permissões reavaliadas em cada página. Galeria com 12 miniaturas por lote e originais somente sob demanda. Índices adicionais por membro ativo e caso, por cliente e atividade e por coleção e instante.
- Medir com `EXPLAIN (ANALYZE, BUFFERS)` em base sintética. Meta inicial de até seis SELECTs para resumo após autenticação, sem N+1 ao variar de 1 a 25 itens. Registrar p50, p95, queries e bytes. Respeitar CSS inicial de 20 KiB gzip e JS inicial total de 30 KiB gzip. Não replicar imagem, satisfação, diagnóstico ou título de caso em dashboard geral.

## Matriz de testes

Cada linha é um contrato pendente. Escrever o teste que falha pelo motivo esperado antes de implementar. Registrar resultado real por ID, sem transformar esta tabela em evidência de execução.

| ID e teste sugerido | Cenário mínimo e asserção |
|---|---|
| CARE-01 · `TestCareScope` | Duas clínicas e dois casos da mesma pessoa. Tentar listar, abrir fragmento, criar vínculo cruzado e ler anexo fora do escopo. Zero dados revelados e FK rejeita junção inválida. Duplo clique na reserva cria uma visita. |
| CARE-02 · `TestIntakeMultipleConcerns` | Três queixas, duas terapias anteriores, data parcial e desconhecida, dor zero e ausente. Reordenar, remover uma, salvar e recarregar. Revisão antiga mantém as perguntas originais. |
| CARE-03 · `TestImmutableEntry` | Validar autoria, bloqueio prévio, interrupção e evento adverso. Tentativa de mudar texto final falha inclusive via papel SQL da aplicação. Adendo preserva resumo do original. |
| CARE-04 · `TestExperienceSample` | 1 e 5 válidos, 0 e 6 inválidos para satisfação, dor 0 válida, resposta omitida fora da média. Retorno não substitui resposta anterior. |
| CARE-05 · `TestCaseCollaboration` | Duas conexões reais e barreira simultânea. Duas notas independentes persistem, edição concorrente da mesma versão gera um sucesso e um conflito. Revogar com aba aberta, negar próximo salvamento e exportação. Leitor não grava por POST direto. |
| CARE-06 · `TestPrivateMedia` | Vários pares, nomes repetidos, tipo falso, excesso de pixels, EXIF, falha após upload, arquivo órfão, revogação e tentativa de trocar caso. Somente derivado aprovado e autorizado aparece. |
| CARE-07 · `TestTabletHandoff` | Outra aba, botão voltar, restauração pelo navegador, duplo toque, recusa parcial, timeout, documento alterado e troca de cliente. A cliente não vê o shell. Sessão antiga bloqueada. Reautenticação obrigatória. Alterar um byte invalida verificação. |
| CARE-08 · `TestMarketingBoundary` | Inserir marcador sintético em caso e mídia. Busca, CSV, tarefa, WhatsApp e e-mail não contêm o marcador. Alterar só o caso não altera elegibilidade. Opt-out entre fila e envio impede contato. |
| CARE-09 · `TestRetentionHold` | Solicitação autenticada, correção e cópia minimizada. Bloqueio de descarte prevalece sobre prazo. Restaurar backup sem reativar acesso revogado. Simular falha de auditoria e incidente. |
| CARE-10 · `TestContractBillingBoundary` | Aceitar duas vezes, confirmar venda uma vez e simular resposta fiscal incerta. Sem receita duplicada. Nenhuma informação clínica no payload. Troca de vigência não altera versão histórica. |

**Navegador.** Validar o exemplo de Lia com HTMX e navegação HTML, erros 409/422, teclado e reflow, leitor de tela, modo escuro, upload interrompido, rotação durante assinatura e retorno do foco. Tela de assinatura em tablet físico precisa de teste de isolamento do sistema operacional. E-mail futuro inclui robô de pré-visualização, reenvio, expiração e replay. Usar apenas Mailpit ou fake.

**Entrega.** Para cada fase anexar evidências RED, GREEN e refatoração, `go vet ./...`, `go test -race -count=1 -shuffle=on ./...` com PostgreSQL descartável, compilação SCSS, testes Playwright e axe, consultas medidas e pendências. Nunca usar cópia de prontuário real em fixture.
