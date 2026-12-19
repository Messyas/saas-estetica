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
