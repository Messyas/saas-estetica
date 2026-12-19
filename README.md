# Estúdio • base do SaaS em Go

Aplicação Go com PostgreSQL, HTMX 2.0.8 local e HTML embutido. A demonstração em docs/amostra.html usa dados inventados. O servidor entrega login, agenda em estado vazio e conta. Agenda, clientes e faturamento são pontos de expansão. Cada conta pertence a uma clínica identificada por texto nesta etapa. Antes de adicionar dados de negócio, modelar clínica com ID próprio, membros, permissões e testes de isolamento.

## Desenvolvimento com Docker Compose

Na raiz do projeto, gere uma senha aleatória hexadecimal para o banco em .env. Exemplo para Bash com OpenSSL.

```bash
umask 077
test -f .env || printf 'DB_PASSWORD=%s\n' "$(openssl rand -hex 32)" > .env
docker compose up -d --build
docker compose ps
read -rs -p "Senha da profissional (15 caracteres ou mais) " senha
printf '%s\n' "$senha" | docker compose run --rm -T web create-user "Minha clínica" "profissional@example.org"
unset senha
```

Abrir http://127.0.0.1:8080/login com o e-mail usado no comando. Não há conta padrão. Use docker compose logs -f web para diagnóstico e docker compose down para parar preservando o volume. O Compose é para desenvolvimento local e expõe apenas portas de loopback.

## Sem Docker

Use o Go indicado em go.mod e PostgreSQL em banco dedicado, com permissão de criar tabelas. Exporte DATABASE_URL no ambiente, com parâmetros de TLS apropriados e connect_timeout=5. Execute go run ./cmd/web create-user "Minha clínica" "profissional@example.org" recebendo uma senha de uma linha na entrada padrão. Inicie com APP_ENV=local go run ./cmd/web apenas em loopback. A aplicação cria as tabelas iniciais de maneira idempotente. Antes de alterar o modelo, adotar migrações versionadas.

## Acesso e operação

Senhas com Argon2id, sal individual, cookie HttpOnly e SameSite Lax, sessão de oito horas com revogação no logout e limite por e-mail de cinco tentativas em dez minutos. Secure é padrão fora de APP_ENV=local. Usar HTTPS, preservar o Host original no proxy e desabilitar cache de páginas privadas. Não expor métricas ou PostgreSQL no túnel. Não há recuperação de senha, MFA nem cadastro público. Aplicar limitação de tráfego também na borda e revisar segurança antes do piloto.

O endpoint /health/ready verifica o banco. A porta 9091 oferece /metrics em formato Prometheus, com contagem de requisições, tempo acumulado em segundos, erros 5xx e rejeições de login. Exemplo em ops/prometheus.yml para coleta no mesmo host. Logs JSON em stdout contêm rota, status, duração em microssegundos e ID da requisição. Não há rastreamento distribuído, envio externo ou alertas configurados no provedor.

## TDD com agentes

1. Descrever um comportamento observável e exemplos independentes do código. Exemplo — login correto após cinco falhas recebe 429 durante a janela.
2. Pedir à IA apenas o teste e verificar a falha. Distinguir falha de conexão de falha de regra. Em seguida implementar a mudança mínima.
3. Refatorar com os testes passando. Alterar temporariamente o limite para seis e confirmar que o teste detecta a regressão. Reverter a alteração experimental. Não confundir cobertura com qualidade.
4. Em banco descartável vazio e exclusivo, exportar TEST_DATABASE_URL. O teste de integração cria e remove o esquema test_studio. Sem a variável, ele será pulado. Rodar go mod verify, go vet ./... e go test -race -count=1 -shuffle=on -cover -v ./... em ambiente com compilador C. Não executar testes simultâneos no mesmo banco.

Fontes • [Simon Willison sobre TDD com agentes](https://simonwillison.net/guides/agentic-engineering-patterns/red-green-tdd/), [Martin Fowler sobre TDD](https://martinfowler.com/bliki/TestDrivenDevelopment.html), [Go no GitHub Actions](https://docs.github.com/en/actions/tutorials/build-and-test-code/go), [OWASP para senhas](https://cheatsheetseries.owasp.org/cheatsheets/Password_Storage_Cheat_Sheet.html).

## Entrega na Oracle ARM64

O workflow valida formatação, módulos, vet, testes com PostgreSQL, imagem Docker e binário ARM64. A entrega fica desligada até configurar o destino. A infraestrutura da Oracle e o túnel não são criados por este pacote.

Preparar a VM Linux ARM64 com systemd, curl, PostgreSQL e usuários separados studio e deploy. Criar /opt/studio sob controle de root. Instalar ops/studio.service em /etc/systemd/system e ops/studio-release como /usr/local/sbin/studio-release de root com modo 0755. Configurar /etc/studio.env com DATABASE_URL e permissões restritas, sem APP_ENV=local. Habilitar a unidade após systemctl daemon-reload. Permitir ao usuário deploy executar via sudo sem senha somente o comando de release. O binário roda como studio. Criar a primeira conta localmente com o comando create-user.

No ambiente production do GitHub, configurar aprovação, STUDIO_TARGET no formato deploy@host, STUDIO_SSH_KEY e STUDIO_KNOWN_HOSTS com chave de host verificada. O runner precisa de rota SSH autorizada até a VM. Depois, ativar a variável de repositório DEPLOY_ENABLED=true. Push em main aprovado publica o artefato testado. Se a verificação falhar, o script restaura o binário anterior quando existir. Esse procedimento não reverte mudanças no banco. Validar em homologação e testar restauração antes de usar dados reais.
