# Deploy manual futuro • Oracle Linux ARM64

Este roteiro é uma referência para a etapa de publicação. Nenhum push executa estes passos. O Compose da raiz usa configurações de desenvolvimento e deve permanecer local.

## 1. Preparar o ambiente

- Antes do piloto, revisar permissões por clínica, recuperação de conta e proteção de dados. Validar em homologação primeiro.
- Confirmar arquitetura ARM64 da VM, cotas e preço. Instalar PostgreSQL, systemd e curl. Usar um banco dedicado e um usuário de aplicação sem privilégios de superusuário.
- Criar usuário de serviço studio sem login e diretório /opt/studio controlado por root. Configurar /etc/studio.env com permissão 0600 e proprietário root. Definir DATABASE_URL com a conexão real, fora do Git. Omitir APP_ENV=local para preservar cookies Secure.
- Manter 8080, 9091 e PostgreSQL privados. Usar HTTPS via Cloudflare Tunnel com origem http://127.0.0.1:8080. Preservar o Host original. Desabilitar cache de HTML autenticado. Nunca encaminhar a porta de métricas para o domínio público.

## 2. Gerar a versão

Executar as verificações do README em banco de teste. Com a árvore de trabalho limpa, registrar o commit e compilar na máquina de desenvolvimento.

```bash
git rev-parse HEAD
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -o /tmp/studio-arm64 ./cmd/web
sha256sum /tmp/studio-arm64
scp /tmp/studio-arm64 usuario@servidor:studio.next
```

Substituir o destino por uma conta SSH autorizada. Conferir o hash na VM com `sha256sum ~/studio.next`. Antes de trocar versões, fazer backup externo e testar a restauração do banco.

## 3. Serviço na VM

Na primeira instalação, salvar o exemplo abaixo em /etc/systemd/system/studio.service.

```ini
[Unit]
Description=Estudio CRM
After=network-online.target
[Service]
User=studio
EnvironmentFile=/etc/studio.env
ExecStart=/opt/studio/web
Restart=on-failure
NoNewPrivileges=true
PrivateTmp=true
ProtectSystem=strict
ProtectHome=true
[Install]
WantedBy=multi-user.target
```

Na VM, guardar a versão anterior quando existir e ativar o binário.

```bash
set -e
if sudo test -f /opt/studio/web; then sudo cp -p /opt/studio/web /opt/studio/web.previous; fi
sudo install -m 0755 ~/studio.next /opt/studio/web.new
sudo mv /opt/studio/web.new /opt/studio/web
sudo systemctl daemon-reload
sudo systemctl enable studio
sudo systemctl restart studio
curl --retry 6 --retry-delay 2 --retry-connrefused -fsS http://127.0.0.1:8080/health/ready
```

Na primeira instalação, criar a conta com o comando create-user do README, usando /opt/studio/web com DATABASE_URL carregada em uma sessão administrativa segura. Verificar login, logout e métricas no host antes de abrir o acesso.

## 4. Falha e reversão

Consultar `sudo journalctl -u studio -n 100`. Se a versão anterior for compatível com o banco, restaurar /opt/studio/web.previous em /opt/studio/web e reiniciar a unidade. Repetir a verificação de saúde. Na primeira instalação sem versão anterior, parar a unidade e corrigir a causa. Reverter o binário não desfaz mudanças no banco.

## 5. Automação opcional

Quando a equipe precisar, começar com integração contínua executando os testes do README em PostgreSQL descartável. Considerar entrega automatizada apenas após validar o processo manual, com aprovação do ambiente de produção. A [configuração anterior](https://github.com/Messyas/saas-estetica/tree/cd09b6cef071287922ee37516c84e582e74a4362) ficou no histórico para consulta.

## 6. Proposta econômica e observabilidade (somente planejamento)

A pesquisa anterior apontou Oracle Cloud **Pay As You Go**, VM Ampere A1 e Cloudflare como combinação a avaliar, em vez de depender de uma conta de avaliação ou hospedar toda a aplicação em Workers. Cloudflare Tunnel e cache apenas de assets públicos podem complementar a VPS; não são exigidos para desenvolver. O monólito, PostgreSQL e worker ficam na mesma VM inicialmente. O roteiro systemd acima é a opção documentada para publicar manualmente; Compose permanece local. Relatos de comunidade ([r/SaaS](https://www.reddit.com/r/SaaS/comments/1v4k51v/), [r/microSaaS](https://www.reddit.com/r/microsaas/comments/1qhz3kn/)) são experiências individuais, não garantias.

Antes de contratar, confirmar cotas, capacidade regional, discos/boot volumes, egress e custos específicos da conta PAYG na [tabela Oracle](https://www.oracle.com/cloud/price-list/), [Free Tier](https://docs.oracle.com/pt-br/iaas/Content/FreeTier/freetier_topic-Always_Free_Resources.htm) e [FAQ](https://www.oracle.com/cloud/free/faq/). Exemplo de dimensionamento inicial, sem afirmar gratuidade: 2 OCPUs × 744h = 1.488 OCPU-h e 12 GB × 744h = 8.928 GB-h em mês de 31 dias. Dimensionar após medição. A meta de custo dentro de franquias não é garantia de US$ 0. Configurar [alertas de orçamento](https://docs.oracle.com/en-us/iaas/Content/Billing/Concepts/budgetsoverview.htm), que não são bloqueio de despesas; revisar tarifas antes de aumentar recursos. Avaliar provedor de e-mail com cota gratuita (por exemplo OCI Email Delivery) somente após confirmar limites atuais, sem ativar cobrança automática.

| Operação eventual | Critério proposto |
|---|---|
| Logs | JSON stdout e journalctl no systemd, retenção/rotação limitada para não encher disco; sem PII. |
| Métricas | Prometheus + Node Exporter no host, retenção inicial 7 dias; alertar disco >80%, falhas repetidas e worker/backup atrasado. Porta privada, não expor métricas ao Cloudflare. |
| Disponibilidade | Monitor independente (por exemplo Better Stack ou alternativa com cota validada), readiness sem cache e retorno apenas de status, notificação por e-mail. |
| Backup | PostgreSQL compactado e cifrado fora da VM, intervalo proposto de 6h, alvo de RPO a validar, chave separada. Testar restauração em ambiente isolado mensalmente e antes de piloto. |
| Armazenamento externo | Avaliar Cloudflare R2 [pricing](https://developers.cloudflare.com/r2/pricing/), medir tamanho e operações. 4 cópias/dia × 7 dias × 250 MB ≈ 7 GB; com 500 MB ≈ 14 GB. Retenção e frequência dependem de RPO/RTO e custo. |

Manter [Cloudflare Tunnel](https://developers.cloudflare.com/tunnel/) e cache privado desabilitado como sugestão; confirmar configuração e preços quando a publicação for solicitada. Nenhuma contratação, conta, provisionamento, script novo, integração externa ou CI/CD deve ser executado pelo agente encarregado de concluir o MVP local.
