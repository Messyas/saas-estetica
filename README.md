# Estúdio • base do SaaS em Go

**Próxima entrega de interface** · [Guia de implementação com exemplos](docs/INTERACOES.md) · [Prompt para continuar](docs/PROMPT_CONTINUACAO.md)

Aplicação Go com PostgreSQL, HTMX 2.0.8 local e HTML embutido. A demonstração em docs/amostra.html usa dados inventados. O servidor entrega login, agenda em estado vazio e conta. Agenda, clientes e faturamento são pontos de expansão. Cada conta pertence a uma clínica identificada por texto nesta etapa. Antes de adicionar dados de negócio, modelar clínica com ID próprio, membros, permissões e testes de isolamento.

## Para assumir e terminar o projeto (humano ou IA)

A base é funcional para autenticação e demonstração visual; **os módulos comerciais ainda precisam ser implementados**. A documentação abaixo é o contrato de trabalho, não uma lista de funcionalidades já entregues.

| Documento | Finalidade |
|---|---|
| [ARCHITECTURE.md](docs/ARCHITECTURE.md) | Fronteiras Go, SOLID, estilo Google, persistência separada e desempenho medido |
| [IMPLEMENTATION.md](docs/IMPLEMENTATION.md) | Inventário real, arquitetura, modelo lógico, rotas e fases de entrega |
| [MVP.md](docs/MVP.md) | Requisitos e regras de agenda, clientes, campanhas anuais, mensagens, alertas, faturamento, identidade e catálogo |
| [Atendimento e prontuário](docs/ATENDIMENTO.md) | Extensão planejada para anamnese, colaboração, imagens e assinatura. [Engenharia e testes](docs/CARE_ENGINEERING.md) · [Governança e fontes oficiais](docs/CARE_GOVERNANCE.md) |
| [TESTING.md](docs/TESTING.md) | TDD Red/Green/Refactor, testes unitários, integração, race, segurança, browser e critérios de aceite por requisito |
| [TABLES.md](docs/TABLES.md) | Tabelas responsivas, paginação por cursor, busca, filtros e lazy loading seletivo com testes |
| [DASHBOARDS.md](docs/DASHBOARDS.md) | Painel da clínica e admin global, consolidação incremental, segurança, SQL e benchmarks |
| [DESIGN_SYSTEM.md](docs/DESIGN_SYSTEM.md) | Identidade crimson, light/dark, tokens, componentes, wireframes por tela, UI responsiva e acessível |
| [GUIA.md](docs/GUIA.md) e [COMPONENTES.md](docs/COMPONENTES.md) | Padrões HTMX e referências de código com links GitHub fixados por commit |
| [AUTENTICACAO.md](docs/AUTENTICACAO.md) e [ERROR_HANDLING.md](docs/ERROR_HANDLING.md) | Segurança existente, limitações, erros tipados e logs seguros |
| [ESTRUTURA.md](docs/ESTRUTURA.md) | Caminhos locais, Sass e geração da demo |
| [DEPLOY.md](docs/DEPLOY.md) | Infraestrutura futura manual, sem execução nesta tarefa |

**Prompt para delegar:** Leia AGENTS.md e todos os documentos acima. Faça primeiro a fase 0 de IMPLEMENTATION.md. Prossiga por fatias verticais usando os IDs de MVP.md e os testes de TESTING.md. Registre RED/GREEN reais, implemente fluxos completos com autorização, UI reutilizável e dados persistidos. Não substitua testes por mocks que ocultem regras, não declare módulos fake como prontos, não introduza dependências sem justificativa e não publique/deploy. Ao concluir cada fase, relate commit, testes, evidências e pendências.

## Estrutura e interface

Consulte o [mapa das pastas e wireframes](docs/ESTRUTURA.md) e o [catálogo de componentes](docs/COMPONENTES.md). Os templates são HTML do Go e os estilos usam Sass/SCSS. O CSS já vem compilado. Ao editar SCSS, execute `go generate ./internal/platform/web` com Dart Sass no PATH e reconstrua o aplicativo.

## Convenções técnicas

Código, identificadores, comentários, rotas, estados internos, mensagens de diagnóstico e logs seguem inglês. O texto da interface continua em português. Consulte [ERROR_HANDLING.md](docs/ERROR_HANDLING.md).

## Desenvolvimento com Docker Compose

Na raiz do projeto, gere uma senha aleatória hexadecimal para o banco em .env. Exemplo para Bash com OpenSSL.

```bash
umask 077
test -f .env || printf 'DB_PASSWORD=%s\n' "$(openssl rand -hex 32)" > .env
grep -q '^MFA_KEY=' .env || printf 'MFA_KEY=%s\n' "$(openssl rand -hex 32)" >> .env
docker compose up -d --build
docker compose ps
read -rs -p "Senha da profissional (15 caracteres ou mais) " senha
printf '%s\n' "$senha" | docker compose run --rm -T web create-user "Minha clínica" "profissional@example.org"
unset senha
```

Abrir http://localhost:8080/login com o e-mail usado no comando. Não há conta padrão. Use docker compose logs -f web para diagnóstico e docker compose down para parar preservando o volume. O Compose é para desenvolvimento local e expõe apenas portas de loopback.

## Sem Docker

Use o Go indicado em go.mod e PostgreSQL em banco dedicado, com permissão de criar tabelas. Exporte DATABASE_URL no ambiente, com parâmetros de TLS apropriados e connect_timeout=5. Execute go run ./cmd/web create-user "Minha clínica" "profissional@example.org" recebendo uma senha de uma linha na entrada padrão. Inicie com APP_ENV=local go run ./cmd/web apenas em loopback. A aplicação aplica a baseline SQL versionada em internal/platform/database/migrations, com ledger transacional. Novas alterações entram em novas versões; não editar uma migração já aplicada.

## Acesso e operação

Senhas com Argon2id, sal individual, cookie HttpOnly e SameSite Lax, sessão de oito horas com revogação no logout e limite por e-mail de cinco tentativas em dez minutos. Secure é padrão fora de APP_ENV=local. Usar HTTPS, preservar o Host original no proxy e desabilitar cache de páginas privadas. Não expor métricas ou PostgreSQL no túnel. Há 2FA opcional, vínculo Google e recuperação via caixa local de testes. Não há cadastro público. Consulte [Autenticação](docs/AUTENTICACAO.md) para configuração e limites. Aplicar limitação de tráfego também na borda e revisar segurança antes do piloto.

O endpoint /health/ready verifica o banco. A porta 9091 oferece /metrics em formato Prometheus, com contagem de requisições, tempo acumulado em segundos, erros 5xx e rejeições de login. Exemplo em ops/prometheus.yml para coleta no mesmo host. Logs JSON em stdout contêm rota, status, duração em microssegundos e ID da requisição. Não há rastreamento distribuído, envio externo ou alertas configurados no provedor.

## TDD com agentes

1. Descrever um comportamento observável e exemplos independentes do código. Exemplo — login correto após cinco falhas recebe 429 durante a janela.
2. Pedir à IA apenas o teste e verificar a falha. Distinguir falha de conexão de falha de regra. Em seguida implementar a mudança mínima.
3. Refatorar com os testes passando. Alterar temporariamente o limite para seis e confirmar que o teste detecta a regressão. Reverter a alteração experimental. Não confundir cobertura com qualidade.
4. Em banco descartável vazio e exclusivo, exportar TEST_DATABASE_URL. O teste de integração cria e remove o esquema test_studio. Sem a variável, ele será pulado. Rodar go mod verify, go vet ./... e go test -race -count=1 -shuffle=on -cover -v ./... em ambiente com compilador C. Não executar testes simultâneos no mesmo banco.

Fontes • [Simon Willison sobre TDD com agentes](https://simonwillison.net/guides/agentic-engineering-patterns/red-green-tdd/), [Martin Fowler sobre TDD](https://martinfowler.com/bliki/TestDrivenDevelopment.html), [OWASP para senhas](https://cheatsheetseries.owasp.org/cheatsheets/Password_Storage_Cheat_Sheet.html).

## Verificação local

Não há workflows ativos neste projeto. Para conferir o código antes de um commit, defina TEST_DATABASE_URL para o banco descartável conforme indicado acima. Execute em Bash na raiz do projeto.

```bash
(
  set -eu
  : "${TEST_DATABASE_URL:?indique um banco PostgreSQL exclusivo para testes}"
  test -z "$(gofmt -l cmd internal)"
  go mod verify
  go vet ./...
  go test -race -count=1 -shuffle=on -cover -v ./...
)
```

A verificação de formatação falha se houver arquivos fora do padrão; use gofmt -l cmd internal para listá-los. Para corrigir, use `gofmt -w` apenas nos arquivos alterados.

## Quando chegar a hora de publicar

Consulte [Deploy manual na Oracle](docs/DEPLOY.md). O desenvolvimento local dispensa VPS, acesso SSH e secrets do GitHub.
