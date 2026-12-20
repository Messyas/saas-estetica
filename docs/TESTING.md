# Estratégia de testes, TDD e critérios de liberação local

Vincule cada execução ao ID do [checklist](ROADMAP.md) e ao requisito de domínio. Marque a caixa somente após verificar os critérios e anexar a referência do relatório.

**Próxima rodada** · [Cenários de aceitação e exemplos Playwright](INTERACOES.md). A experiência principal usa JS. Para o fallback HTML, concluir operações e verificar persistência. Um GET 200 cobre apenas abertura.

Esta é a especificação de testes da implementação futura, não um relatório de aprovação. Use os IDs do [MVP](MVP.md) para rastrear cada comportamento. A matriz complementar DASH-01/ADM-01/PERF-01 em [DASHBOARDS.md](DASHBOARDS.md) é obrigatória para ambos os painéis, incluindo isolamento global, projeções, concorrência, query-count e carga. [TABLES.md](TABLES.md) acrescenta testes obrigatórios TABLE-01/PAGE-01/LAZY-01 para todas as listagens. Os testes da base continuam obrigatórios. Testes Go com nomes, comentários e falhas em inglês; fixtures de interface pt-BR permitidas.

## 1. Método para trabalhar com IA sem deriva

1. **Antes:** ler a regra, desenhar exemplos independentes (entrada, ação, resultado e efeito persistido). Identificar invariantes e erro esperado. Verificar se o comportamento já existe; nesse caso adicionar teste de caracterização, não fabricar falha com teste inútil.
2. **RED:** criar um teste pequeno, executá-lo isolado e guardar saída. Falha deve demonstrar ausência da regra ou bug, não conexão recusada, fixture inexistente, typo ou compilação quebrada. Para API inexistente, introduzir mínimo contrato compilável sem regra.
3. **GREEN:** implementar o mínimo para passar casos positivos e negativos; executar novamente o alvo. Não alterar expectativas para combinar com implementação. Evitar mock que imite exatamente a função testada.
4. **REFACTOR:** retirar duplicação, manter fronteiras, executar suíte relevante e depois completa. Inspecionar SQL, concorrência, templates e logs. Verificar um erro real que o teste pegaria: mutar temporariamente a condição de isolamento, soma, limite ou transição e observar RED; reverter mutação antes de concluir, nunca usar banco real.
5. **REVIEW:** confronto com critérios deste arquivo, testes de regressão, estado persistido, mensagens de usuário e segurança. Capturar resultado verdadeiro e limitações. Se um requisito mudar, justificar e atualizar docs antes, não relaxar silenciosamente asserções. Não perseguir verde com skip, recover indiscriminado, sleep, globals ou testes que só procuram texto estático.

Fontes já usadas na base: [Simon Willison – Red/Green TDD com agentes](https://simonwillison.net/guides/agentic-engineering-patterns/red-green-tdd/), [Martin Fowler – TDD](https://martinfowler.com/bliki/TestDrivenDevelopment.html), [Go testing](https://pkg.go.dev/testing), [Go fuzzing](https://go.dev/doc/security/fuzz/). Use a documentação da versão fixada se mudar API. Teste não é prova absoluta de ausência de falhas.

TestDependencyBoundaries, TestMigrationBaseline e testes independentes de senha agora integram a suíte; respeitar as fronteiras em [ARCHITECTURE.md](ARCHITECTURE.md).

## 2. Camadas, ambiente e padrões

| Camada | Ferramenta e cobertura exigida |
|---|---|
| Unidade | testing, subtests/table-driven, fake clock e funções puras; cálculo em centavos, filtros, recorrência, estados e validação. Não usar rede/DB. |
| Integração | PostgreSQL REAL em DB exclusivo de testes, migrações e constraints, consultas, locks, idempotência, transações e rollback. Não substituir semântica SQL por SQLite. |
| HTTP | httptest com cookies/sessão real, HTML e fragmentos, status, X-Error-Code, headers, redirects, persistência e autorização. Testar POST repetido, F5 e erros. |
| Comunicação | SMTP fake/Mailpit local, fake provider e relógio; timeout e erro permanente/transitório/ambíguo; nenhuma entrega externa. |
| Concorrência | Goroutines sincronizadas por barreira/canal, conexões distintas, contexto e prazo, resultado e estado final; repetir casos críticos com -race e count. Detectar race no processo e corrida lógica no SQL separadamente. |
| Browser | Browser local disponível (automação de preferência) ou roteiro manual explícito; teclado, zoom, navegação e JS realmente executado. Não confundir parse de HTML com teste de interação. Não instalar runtime frontend de produção. |
| Segurança | Acesso direto e fragmento por outra clínica/role, CSRF, sessão expirada/pending, XSS, log privacy, limite de abuso, casos de OAuth/2FA; revisar dependências. |
| Propriedades/fuzz | Go fuzz para parsing de dinheiro, datas, telefones/URL e templates e propriedades de cálculos; entradas grandes/malformadas, sem pânico, sem negativos/overflow, sem URL arbitrária. |
| Performance | Benchmark reproduzível, carga local com dados sintéticos, paginação, número de queries e tamanho dos assets. Baseline e regressões justificadas, não números inventados. |

Use t.Helper/t.Cleanup, t.TempDir, t.Setenv só em testes não paralelos. Testes de tempo injetam relógio (não time.Sleep nem now fixo da máquina); fixtures de mês, fuso e DST independentes. Para integration tests criar schema/DB próprio por suíte ou teste, configurar search_path em TODAS as conexões via DSN, limpar com t.Cleanup e não rodar suites que compartilhem schema simultaneamente. Usar ao menos duas conexões em corrida lógica, não mascarar com SetMaxOpenConns(1). Banco de produção proibido; verificar/testar guardrail para DSN (DB descartável dedicado, usuário de teste, sem inferir pelo host apenas). Mailpit e dados falsos; Google simulado via endpoint/test keys quando testar OIDC, credenciais reais só opt-in separado. Não depender de internet para suíte local.

### Comandos mínimos

Bash na raiz, Go e compilador C compatíveis, PostgreSQL descartável rodando e variável TEST_DATABASE_URL apontando EXCLUSIVAMENTE para ele:

```bash
set -eu
: "${TEST_DATABASE_URL:?configure PostgreSQL exclusivo e descartável}"
test -z "$(gofmt -l cmd internal)"
go mod verify
go vet ./...
go test -count=1 ./...
go test -race -count=1 -shuffle=on -coverprofile=/tmp/studio-coverage.out -v ./...
go tool cover -func=/tmp/studio-coverage.out
git diff --check
```

Para alterações SCSS/template (Dart Sass no PATH):

```bash
go generate ./internal/platform/web
EXPORT_DEMO=1 go test -count=1 ./internal/platform/web -run '^TestDemo$'
go test -count=1 ./internal/platform/web -run 'TestLayoutContracts|TestDashboardWithoutDemoData|TestDemo'
```

Rodar build `go build -o /tmp/studio-local ./cmd/web`; iniciar via README com DB de desenvolvimento diferente do DB de testes, criar dados sintéticos com fluxo real. Fuzz após criar alvos, por exemplo `go test ./internal/billing -run '^$' -fuzz '^FuzzParseMoney$' -fuzztime=15s` (nome/pacote propostos, não existentes). Usar `go test -race -count=20 -run 'TestConcurrent...' ./caminho` com nome real para casos concorrentes. Guardar sementes/corpus de regressão. Verificar cobertura por pacote e por função de regra: objetivo proposto >= 85% domínio novo; invariantes críticas devem ter todos os ramos de negócio especificados, inclusive rejeições e rollback. Não inflar cobertura nem bloquear por percentual isolado; explicar lacunas e se decisão ainda é segura. Sem TEST_DATABASE_URL, os testes de banco atuais pulam; isso NÃO é aprovação da entrega. Sem browser, escrever BLOCKED para o gate visual. Nenhum workflow CI/CD é necessário.

## 3. Matriz de aceitação e regressão de domínio

Nomes de testes abaixo são sugeridos, não existentes. Cada linha deve virar um ou mais testes; usar dados literais independentes do código testado. Em rejeições, conferir nenhuma mutação indevida. Em concorrência, conferir número de sucessos, conflito e estado final; em HTTP conferir código e operação classificados.

| ID | Cenário | Resultado esperado |
|---|---|---|
| IAM-01 | Senha válida, errada, conta inexistente, limites e expiração | cookie seguro quando HTTPS; senha incorreta/inexistente com mesma resposta; 5 falhas e próxima tentativa 429, janela libera; logout revoga |
| IAM-01 | Troca/reset de senha, e-mail verificado, código expirado/reutilizado; 2FA ativo | códigos single-use; sessões antigas revogadas; reset mantém MFA; tentativa pendente não acessa painel/fragmento/escrita |
| IAM-01 | MFA chave errada, replay TOTP, código reserva usado em paralelo, desativação sem credencial | falha previsível, apenas um consumo, reautenticação exigida; logs não revelam segredo |
| IAM-01 | OAuth falso state, nonce, issuer, audience, expiração, callback replay, sub de outro usuário | rejeitar; sem criação/vínculo automático por e-mail; callback válido com fake OIDC respeita MFA; Google real fica teste externo separado |
| IAM-02 | Contas A/B com clínicas de mesmo nome, ID adulterado em GET, POST e fragmento; busca/indicador de A | dados de B nunca aparecem, inclusive contagens, exportação e e-mail; 404 recurso externo; banco inalterado |
| IAM-02 | Owner/operator/finance, sessão de clínica errada, role removida, membro inativo | permissão conferida a cada operação; arquivo privado e escrita negados; último owner protegido; sem elevação |
| IAM-02 | Migração vazia, upgrade com contas existentes e nomes iguais, tentativa de execução repetida/concorrente | mapa explícito preserva conta; versionamento correto, rollback em falha; dados intactos; CLI funciona |
| CAT-01 | Catálogo preço inválido, duração zero, arquivar item já vendido ou profissional com histórico | rejeita inválidos; história/valor congelado não altera; não permite nova reserva com item/profissional inativo |
| CL-01 | Nome único, acento, telefone internacional válido/inválido, e-mail vazio, duplicado, arquivamento | aceita nome flexível e contato opcional, alerta possível duplicado, valida canal; sem fusão automática, histórico preservado |
| CL-02 | Clientes A veio sem compra, B comprou sem vir, C agendado futuro, D só pagou dívida, E veio e comprou | A/B/E combinam filtros corretos; C não veio, D não comprou; saldo independente; paginar e combinar filtros |
| CL-02 | Venda e chegada exatamente meia-noite local em virada de mês, ano bissexto e zona com DST | período calculado por timezone da clínica, nenhum evento em dois meses; data final exclusiva |
| AG-01 | Criar reserva válida, fim <= início, fora da disponibilidade, sobreposição no mesmo profissional | primeira persiste; inválidas 400, colisão 409; agendas diferentes e slots adjacentes permitidos |
| AG-01 | Duas requisições na mesma vaga em conexões diferentes, inclusive outra clínica | uma por profissional/clínica vence; nenhuma reserva duplicada; clínica independente |
| AG-02 | Transições válidas e proibidas do MVP, falta antes do início, cancelamento após chegada | histórico autor/data; rejeições preservam estado; presença vem da chegada; falta/cancelamento sem chegada não contam presença |
| AG-02 | Reagendar para vaga livre e para vaga ocupada, repetir envio | nova reserva ligada e origem mantida; antiga liberada só se nova criada; conflito rollback; repetição não duplica |
| AG-02 | Finalizar sessão de pacote, finalizar sem cobrança e finalizar com venda explícita | presença e conclusão registradas; sem venda automática; consumo único; com venda soma uma vez |
| FIN-01 | Venda 60000 centavos, baixa 20000 em março, sessão abril, baixa 20000 em abril | 600/200/400 em março; 0 faturado/200 recebido/200 saldo em abril; sem recompra; comprador março uma vez |
| FIN-01 | Venda com 3 parcelas, desconto, valores -1/overflow/mais que bruto, preço editado | soma exata das parcelas = líquido; centavos sem float; valores inválidos rejeitados; snapshot preservado |
| FIN-01 | Consumo do último crédito de pacote por duas ações concorrentes | apenas um sucesso; zero saldo de sessões e nenhum faturamento novo |
| FIN-02 | Parcela 20000, baixa parcial 12000, baixa restante 8000, terceira de 1 | saldo 8000 depois 0, última conflito, nenhuma baixa excedente |
| FIN-02 | Dupla baixa concorrente de 15000 em saldo 20000, replay mesma chave/idempotência | apenas uma distinta efetiva; retry mesma chave retorna resultado anterior sem duplicar |
| FIN-02 | Devolução parcial, reembolso em outro mês, estorno repetido, cancelamento de venda paga | faturamento e caixa por suas datas; excedente negado; histórico de eventos; saldo não negativo |
| FIN-02 | Venda de 60000 paga 20000, devolução/cancelamento 50000, reembolso 10000 | líquido 10000, recebido líquido 10000, saldo 0; não apagar pagamento original |
| FIN-03 | Duas vendas do mesmo cliente; venda zerada, cancelada, outra clínica, filtros profissional/campanha | comprador distinto; ticket sobre vendas positivas válidas; sem venda mostra traço; somas e escopo exatos |
| FIN-03 | Venda anterior, pagamento futuro, vencimento igual ao corte, reembolso após o corte | relatório as-of exclui eventos futuros, vencido só antes do corte; total recebido pelo evento; saldo reconciliável |
| CA-01 | Criar no ano, duplicar, programar, pausar, retomar, encerrar, editar datas inválidas, série mensal dia 31 | status válidos, data local, prévia coerente, mês sem dia tratado conforme MVP; duplicata sem resultados do original |
| CA-02 | Cliente elegível entra na fila, compra/reagenda/opt-out antes de contato | tarefa reavaliada e cancelada/pulada, sem envio, contagem atualiza |
| CA-02 | Dois ticks simultâneos, reinício e pausa antes de envio | uma tarefa por ocorrência/cliente/canal; pausa bloqueia novas; retomar não repete concluídas |
| CA-03 | Origem de campanha herdada da reserva, outra venda sem origem, corrigir origem, cancelada antes de presença | cada venda conta no máximo em uma campanha; total geral inclui sem origem; cancelada sem visita/venda não soma |
| MSG-01 | Variável com acento, desconhecida, campo faltando, texto muito longo, XSS/template injection | prévia correta, rejeita desconhecida/ausente/limite; todo conteúdo escapado, sem execução |
| MSG-02 | Número internacional e texto com &, ?, #, +, quebra de linha, emoji; abrir sem enviar | URL host wa.me, path só dígitos, query decodifica mensagem exata; abertura única registrada e tarefa segue pendente |
| MSG-02 | Enviei manual, clique duplicado, número inválido, opt-out posterior, IDs externos | envio declarado com autor/data e sem entrega/leitura fictícia; repetição não altera; inválidos bloqueados |
| MSG-03 | Lembrete agendado, reagendamento e cancelamento antes do tick | apenas versão atual é elegível; email separado para cada destinatário e correto |
| MSG-03 | Ausente, quota esgotada, provedor falha transitória/permanente, resposta perdida após aceite | pendência/alerta; retry limitado; permanente failed; unknown não reenvia cegamente; sem cobrança |
| MSG-03 | Corrida de claim, restart com lease expirada, parada longa | uma intenção/claim por job, dedup após restart; resultados ambíguos para revisão; sem disparo retroativo em massa |
| AL-01 | Falta, retorno vencido, sem compra, parcela vencida; snooze e resolver condição | registros e responsáveis reais, prazo e motivo; sem duplicação em tick, resolve ao pagar/comprar/reagendar; histórico preservado |
| AL-01 | Pendências de B, contagem A, erro de endereço/provedor | não vaza alertas; falha aparece na central, não mascara como sucesso |
| OBS | DB indisponível, panic, worker travado, sessão rejeitada, tentativa inválida | código/operation/request_id, health 503, métricas privadas e coerentes, sem causa crua/PII; erro não silencioso |
| OBS | Shutdown com job em execução e reinício | stop de novos claims, conclusão/lease recuperável, sem perda da intenção persistida |

## 4. Testes de integração transversais obrigatórios

Para **cada rota de leitura e escrita** (including forms, fragments, searches, counters), parametrizar usuário autorizado, não autenticado, MFA pendente, role insuficiente, recurso de outra clínica e entrada malformada. Comparar dados no banco antes/depois das rejeições; não basta procurar 200 na página. Usar stored HTML malicioso e verificar DOM/texto sem execução. Repetir requisição da mesma chave, nova chave com conflito e requisição simultânea. Testar erro do DB em ponto intermediário (ex.: falhar ao inserir parcela após inserir venda) e provar rollback integral. Validar cabeçalhos de cache, origem, CSP, cookie, request ID e não exposição de PII. Testar IDs existentes e inexistentes com resposta de escopo equivalente.

Testes financeiros também geram pequenas sequências de parcelas/baixas/estornos e checam conservação do saldo e reconciliação com valores esperados, independente de consulta de produção. Testes de campanha usam tempo fixo e variação de fuso; verificar idempotência do worker e contagem final, não apenas número de chamadas ao mock.

## 5. E2E e interface

Executar [DESIGN_SYSTEM.md](DESIGN_SYSTEM.md) para **cada tela nova** com dados sintéticos. Capturar tamanhos 360, 768, 1440 px (e 320 px para refluxo), claro/escuro, estado inicial, cheio, vazio após filtro, loading, validação, falha de rede e sucesso. Teclado, leitor de tela quando disponível, zoom 200%, rótulo visível, contraste e expansão de tradução; WCAG 2.2 AA é meta, não certificação. F5, Voltar, filtro rápido fora de ordem, abertura e fechamento de detalhes, no JS. Testar link WhatsApp somente inspecionando URL/interceptando navegação; não abrir conversa real. Não usar dados reais nas capturas.

Jornadas mínimas:

1. Owner entra, configura clínica, adiciona catálogo e cliente; cria reserva, tenta conflito, reagenda, confirma, registra presença e conclui.
2. Registra pacote de R$ 600, baixa 200; consulta mês, muda período, consome sessão sem nova cobrança, segunda baixa e reembolso de teste; verifica detalhes e indicadores.
3. Cria campanha anual de recompra, vê público, pausa, retoma; cliente novo compra e deixa de ser elegível. Prévia, link WhatsApp interceptado, abandono e marcação manual. Confere origem e resultados.
4. Configura e-mail de lembrete para conta/cliente fictício; captura Mailpit, cancela/reagenda; confirma que não saiu lembrete obsoleto. Simula falha e verifica alerta, adia e resolve condição.
5. Acessa /dashboard, verifica valores/preferências e troca de clínica; prova que owner não acessa /admin/dashboard. Administrador autorizado com MFA abre painel global, valida consolidação e freshness, sem detalhes privados; simula atraso de worker e verifica recuperação.
6. Opera em outra clínica com mesma identificação visual; tenta acessar URL de recurso da primeira, verifica isolamento nas listas e KPIs. Faz logout/MFA e tenta usar sessão antiga e fragmentos.

Baseline inicial proposto: fixture com 1.000 clientes, 5.000 reservas, 2.000 vendas divididas entre duas clínicas; lista paginada (25 linhas padrão, máximo 100 conforme TABLES.md), consultas com índices e sem N+1. Medir p50/p95 local, máquina, concorrência e tamanho comprimido JS/CSS conforme GUIA (30 KiB/20 KiB). Investigar lentidão e regressões, estabelecer limite realista após primeira medição, não afirmar SLA com fixture pequena. Não realizar carga contra produção.

## 6. Gate de conclusão

- [ ] Todos os IDs do MVP com teste positivo, negativo, estado persistido e acesso por clínica/role.
- [ ] Regra crítica testada sob concorrência real; migrations novas e upgrade aprovados.
- [ ] go vet, go mod verify, go test normal e race sem skip obrigatório; gofmt e diff limpo, build local OK.
- [ ] Todas as listas cumprem TABLES.md: cursor e ordenação estáveis, filtros/escopo, primeira página limitada, lazy seletivo, sem N+1, navegação sem JS, query-count e profundidade medidos.
- [ ] Dashboards local/global atendem matriz DASHBOARDS.md, query-count, planos SQL, reconciliação e benchmark justificado; nenhuma reagregação histórica em GET.
- [ ] CSS e demo regenerados; browser nos dois temas, tamanhos, teclado e sem JS; falhas de rede e histórico verificados.
- [ ] Logs/error codes seguros, métricas privadas e worker recuperável; sem contato ou despesa externa.
- [ ] Revisão do diff, licenças, documentação de rotas/pastas/componentes atualizada, nenhuma funcionalidade fake.
- [ ] Pendências e testes externos declarados. Se qualquer portão obrigatório falhar, estado NÃO CONCLUÍDO.

## Registro de evidências

Manter em relatório de fase/PR ou docs de acompanhamento, sem fabricar saída e sem armazenar credenciais. Modelo:

| Campo | Preencher com evidência real |
|---|---|
| Fase / requisitos | IDs, commit inicial/final, condições de aceite |
| RED | nome/comando, motivo de falha, saída resumida |
| GREEN / regressão | comandos, resultado, quantos passaram/falharam/pularam, cobertura por pacote |
| Banco e ambiente | versão Go/Postgres/Sass/browser, fixture descartável, migration nova/upgrade, sem DSN secreto |
| Mutation/check | alteração temporária, teste que detectou, reversão confirmada |
| UI | larguras/temas, jornadas, evidência screenshots por estado, teste sem JS |
| Pendências/riscos | BLOCKED/SKIPPED/MANUAL ou falha, motivo, próximo passo |
| Decisão | DONE apenas com critérios atendidos; caso contrário PARTIAL/BLOCKED |

Não incluir deploy, publicação ou testes com clientes reais no gate local. O que depender de Google, provedor de e-mail e infraestrutura externa deve ficar claramente pendente até autorização.

## Extensão CARE · critérios adicionais

Executar a [matriz CARE-01 a CARE-10](CARE_ENGINEERING.md#matriz-de-testes) por fase. Ela complementa a suíte comercial. Registrar separadamente testes de invasão de escopo entre casos da mesma cliente, concorrência real, sessão de assinatura, retenção e proibição de inferência em marketing. Proibir material clínico real em commits, logs e artefatos de teste. Confira a cobertura existente em [CARE_LOCAL.md](CARE_LOCAL.md) e [CARE_MEDIA.md](CARE_MEDIA.md). Cenários sem evidência permanecem pendentes.

## Perfil e marketing

Para R01.5, R04.9, R09.7 e R09.8 executar os [cenários de aceite](CLIENT_PROFILE.md#exemplos-de-aceite) em cadastro, HTML parcial, exportação, recorrências e workers. Simular revogação após a prévia e entrega concorrente. Verificar que a idade desconhecida não entra em segmentos etários e que dados clínicos ou de identidade não alteram preços ou audiências. Esses testes ainda são propostos.
