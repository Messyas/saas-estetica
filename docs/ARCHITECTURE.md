# Arquitetura e princípios de engenharia

Contrato para agentes e desenvolvedores. A prioridade é um **monólito modular Go, legível, testável e eficiente**, sem hierarquias artificiais, frameworks de injeção ou mudança de linguagem. Os princípios SOLID são adaptados aos tipos, métodos, composição e interfaces implícitas de Go, não reproduzidos como classes/Java/C++. A referência adotada para estilo é o [Google Go Style Guide](https://google.github.io/styleguide/go/guide), suas [decisões](https://google.github.io/styleguide/go/decisions) e [boas práticas](https://google.github.io/styleguide/go/best-practices): privilegiar clareza, simplicidade, concisão, manutenção e consistência. Não há padrão "C20" assumido como requisito técnico; confirmar se houver referência específica.

## 1. Fronteiras e direção de dependências

```mermaid
flowchart TD
  A["cmd/web: composição"] --> B["web: HTTP e UI"]
  A --> D["database: migrations"]
  B --> C["identity e domínios"]
  C --> E["PostgreSQL"]
  D --> E
```

| Camada | Responsabilidade | Não faz |
|---|---|---|
| cmd/web | Configuração, lifecycle, DB pool, composição explícita | Regras, consulta de tela, HTML |
| platform/database | Migrações SQL versionadas, infraestrutura de conexão quando necessária | UI, handler, regra de negócio |
| platform/web/app.go | Registrar rotas e conectar dependências | SQL e DDL, implementação de layout |
| platform/web/render.go | Embed, templates, compilação SCSS via go generate, view model e output HTML | Consultar banco e decidir autorização |
| platform/web/middleware.go | Fronteira HTTP, proteção de origem, request ID, logs, recovery | Regra de agendamento, billing |
| platform/web/metrics.go | Métricas HTTP privadas | Consultas de negócio e estatística pesada |
| platform/web/auth.go, panel.go, security.go, google.go, mail.go | Adaptação HTTP, formulários, status/redirects e orquestração dos fluxos existentes | Instruções SQL diretas, DDL |
| internal/identity | Store concreto de identidade, consultas tipadas, transações, política de senha e criação de conta, hash | net/http, template, acesso a sessão via cookie |
| internal/platform/fault | Erros tipados, contexto, diagnóstico seguro | Tradução de UI ou payload privado |
| templates/ e scss/ | HTML semântico, layout, componentes/tokens, estilos | SQL, permissão de negócio, persistência |

Em fase futura, novos módulos (appointments, billing, clients, campaigns, dashboard etc.) terão regras de domínio independentes de HTTP, métodos de aplicação que coordenam casos de uso/transações e stores/query objects específicos. Começar com poucos arquivos no pacote por módulo (model.go, service.go, store.go, testes conforme necessidade), sem criar uma árvore de pastas vazias só por convenção. A autenticação legada ainda orquestra multifator, OAuth e e-mail nos handlers; extrair para services quando ampliar identidade e membership, preservando invariantes, transações e testes. Não afirmar que todos os aspectos do domínio já estão desacoplados.

## 2. SOLID em Go sem sobreengenharia

| Princípio | Regra de implementação |
|---|---|
| S — Single Responsibility | Uma razão coesa para modificar um componente. O SQL de identidade fica no store, migrations no database, render no web. Fatiar app.go antes de acumular handlers. Não exigir um arquivo por função. |
| O — Open/Closed | Adicionar estratégia somente quando existir uma variação real, ex. novos canais de comunicação ou seleção de campanha. Usar composição, functions ou interfaces pequenas; não gerar factories e registries de possibilidades hipotéticas. |
| L — Liskov Substitution | Implementações/fakes de uma interface cumprem o mesmo contrato, incluindo erros, atomicidade, idempotência e cancelamento. Testes de contrato, não apenas tipos compilando. |
| I — Interface Segregation | Definir interfaces no consumidor, com métodos mínimos (Clock, Sender, leitura específica). Não criar IRepository genérico, IService universal ou interfaces para todo struct. Usar tipo concreto se uma implementação basta e teste com PostgreSQL é adequado. |
| D — Dependency Inversion | Injetar dependências no ponto de composição e não usar singleton global DB/client. Domínio usa contratos necessários; adapters dependem do domínio, nunca o contrário. Dependências explícitas e ciclos de importação proibidos. |

Encapsular invariantes em structs e métodos; campos privados por padrão quando protegerem estado; preferir composição a herança simulada/embedding só para compartilhar código. Não usar getters/setters mecânicos, reflexão, virtual dispatch forçado ou coleção de objetos para representar simples valores. Para resultados multi-campo de casos de uso, preferir structs com nomes claros, evitando tuplas extensas. Manter os testes perto do código e nomes técnicos em inglês. KISS, DRY (somente quando duplicação tiver a mesma regra de mudança), YAGNI. Evitar classes/padrões de arquitetura que introduzam dependências e camadas sem benefício.

## 3. Persistência, transações e evolução do esquema

- SQL parametrizado explícito em stores/query objects. Handlers não chamam Exec/Query/QueryRow diretamente; templates nunca consultam banco. Converter resultados do store em view models, não passar entidade inteira ao template.
- Não adotar ORM ou abstração de CRUD genérica apenas por SOLID. Usar database/sql e tipos concretos, queries pequenas com nomes de intenção. Contexto de operação propagado ao I/O. A transação de escrita pertence ao caso de uso; manter lock e atualização dentro da mesma transação e devolver erro tipado. Na base atual, identity.Tx expõe operações nomeadas e commit/rollback; ao separar services, manter escopo e comportamento.
- Migrações em internal/platform/database/migrations, embutidas no binário, lista ordenada em migrate.go. 0001_auth.sql é baseline compatível com as tabelas legadas conhecidas, sem apagar contas. schema_migrations registra versão aplicada na mesma transação; lock de migração evita concorrência dentro do esquema. Nunca alterar arquivo de versão já aplicada; criar nova versão e registrar no runner. Executar em banco novo e upgrade representativo; não assumir suporte a schema arbitrário adulterado. Se histórico divergente, parar e revisar; não fazer drop para aprovar migração.
- Para tenancy, seguir IAM-02, clinic_id em todos os recursos de negócio, consultas e constraints; a base ainda tem clínica textual. Nenhum trabalho de UI pode conceder permissão. Para dashboard e listas seguir [DASHBOARDS.md](DASHBOARDS.md) e [TABLES.md](TABLES.md).

## 4. Desempenho orientado por evidência

O objetivo não é usar C/C++ nem imitar o nível de abstração de outra linguagem. Go já entrega binário compilado e pool de conexões; o custo dominante deve ser identificado por dados.

- Medir primeiro: `go test -bench . -benchmem ./caminho` (em pacotes que tenham benchmarks), CPU/heap/block/mutex profiles com pprof, trace somente se necessário e EXPLAIN para SQL. Registrar ambiente, carga, fixture, p50/p95, allocs/op, bytes/op e regressão. Nunca expor pprof ou métricas na internet. [Go Diagnostics](https://go.dev/doc/diagnostics).
- Priorizar menos round-trips SQL, paginação, índices úteis, read models incrementais, limitar query/resultados, evitar N+1, alocação e goroutines sem limite. Não otimizar loops trivialmente sem medição ou reduzir Argon2/segurança para atingir latência. Templates parseados uma vez, assets embutidos, nenhum estado global mutável sem justificativa e sincronização.
- Reutilizar pool e clientes de rede quando apropriado. Context timeouts, shutdown limpo, backpressure e limites de concorrência. Não usar unsafe, caching global de auth, pools manuais, CGO, Redis ou outros serviços sem profiling que justifique e decisão registrada.
- Regras mensuráveis de dashboard/tabelas prevalecem; métricas são metas propostas até comprovação em carga. Não trocar clareza e correção por micro-otimizações.

## 5. Revisão, TDD e guardrails

- TestDependencyBoundaries (internal/architecture_test.go) analisa árvores Go de produção e rejeita operações SQL diretas em web e importações HTTP/template/web em identity/database. É uma proteção estrutural simples, não prova completa de arquitetura; revisar dependências e transações no diff.
- TestMigrationBaseline usa PostgreSQL real com esquema novo, legado, falha e repetição, conferindo ledger, preservação de conta e rollback. TestPasswordPolicy e TestPasswordDerivation verificam política e derivação independentemente da UI. Os testes HTTP existentes cobrem os stores via integração.
- RED observado para a fronteira: teste falhou com SQL em app/auth/google/mail/security antes da extração. GREEN após mover queries. Não relaxar guardrail para adicionar funcionalidade.
- Para cobertura entre pacotes, usar também `go test -race -count=1 -shuffle=on -coverpkg=./... -coverprofile=/tmp/studio.cover ./...` com TEST_DATABASE_URL descartável, seguido de `go tool cover -func=/tmp/studio.cover`. Cobertura padrão por pacote não conta código executado por integração em outro pacote.
- Cada fase começa com testes de regra, falha esperada, GREEN, refatoração, segurança/evidência de [TESTING.md](TESTING.md). Manter erro formal, logs em inglês, documentação de pastas atualizada, sem CI/CD ou deploy.

## Extensão clínica proposta

O [diagrama de componentes](ATENDIMENTO.md#diagrama-de-componentes) delimita o módulo CARE dentro do monólito. Seguir o [modelo relacional e limites de pacote](CARE_ENGINEERING.md). Atribuição ativa por caso é adicional ao vínculo de clínica. A sessão do cliente no tablet é isolada. Campanhas, métricas globais e financeiro não importam prontuário. Incluir o módulo no teste arquitetural quando criado.
