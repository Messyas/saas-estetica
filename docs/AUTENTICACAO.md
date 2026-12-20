# Autenticação no desenvolvimento local

Contas são provisionadas pelo comando create-user descrito no README. Entre com e-mail e senha, abra Minha conta e configure os fatores desejados. A amostra HTML isolada continua sem autenticação.

## Configuração

| Variável | Uso |
|---|---|
| MFA_KEY | Chave secreta de 32 bytes em hexadecimal. Gerar uma vez com openssl rand -hex 32. O README automatiza a criação se a variável não existir. Se estiver vazia, preencher manualmente. |
| APP_URL | Origem exata usada no navegador. Exemplo http://localhost:8080 |
| GOOGLE_CLIENT_ID e GOOGLE_CLIENT_SECRET | Credenciais OAuth de aplicação web, fornecidas pelo projeto Google. |
| MAILPIT_ADDR | Apenas para APP_ENV=local. Compose aponta para mailpit:1025. |
| TLS_CERT_FILE e TLS_KEY_FILE | Par opcional para HTTPS direto no processo Go. Sem eles o servidor local usa HTTP. O Compose padrão não monta certificados. |

Manter .env fora do Git. Guardar MFA_KEY em separado do banco e manter cópia segura. A troca da chave sem migração impede validar os fatores já configurados. Omitir a variável impede novas ativações e não libera acesso a contas protegidas. Para rodar sem Docker, exportar as variáveis no ambiente do processo. Reiniciar o servidor após mudanças.

## Senhas, verificação e recuperação

- Nova senha com pelo menos 15 caracteres e até 512 bytes, sem exigência arbitrária de símbolos. O filtro local rejeita repetições simples, e-mail, identificador e alguns exemplos comuns. A lista é limitada. Antes de uso real, incorporar uma lista mantida de credenciais comprometidas.
- Argon2id com 19 MiB, duas iterações, paralelismo 1, sal aleatório individual de 16 bytes. Medir custos na máquina alvo antes de elevar parâmetros. A troca exige senha atual, confirmação da nova senha e segundo fator quando ativo. Invalida sessões anteriores.
- Para confirmar o endereço, solicite o código em Minha conta e abra [Mailpit](http://localhost:8025). Em Esqueci minha senha, somente contas confirmadas recebem o código de redefinição. Validade de 15 minutos, uma utilização. Redefinir a senha preserva o segundo fator.
- Mailpit captura as mensagens localmente. Quem acessar a caixa consegue ler os códigos. Usar somente dados de teste em máquina isolada. Não há serviço transacional em produção. Nunca expor Mailpit na internet.

## Aplicativo autenticador

Em Minha conta, informe a senha e escolha Configurar aplicativo autenticador. Digite a chave apresentada no aplicativo em modo baseado em tempo e confirme com seis dígitos em cinco minutos. Armazene os oito códigos de reserva em um gerenciador de senhas. A lista aparece uma única vez.

A chave TOTP fica cifrada com AES-256-GCM vinculada à conta. Códigos de reserva aleatórios têm somente o resumo armazenado. A validação aceita janela de 30 segundos com tolerância de um passo adjacente e rejeita passos já usados. Mantenha os relógios sincronizados. Após senha ou Google, uma sessão pendente de cinco minutos não dá acesso ao painel. O segundo fator renova o identificador da sessão. Para desativar, fornecer senha e código atual ou reserva. Sem dispositivo e sem reservas, não existe desbloqueio automático. Definir processo de comprovação de identidade antes do piloto.

## Google OpenID Connect

1. No Google Cloud, configurar consentimento, usuários de teste e um cliente OAuth do tipo aplicação web. Cadastrar exatamente http://localhost:8080/google/callback como URI de redirecionamento local.
2. Preencher APP_URL e as duas variáveis GOOGLE no .env e executar docker compose up -d --build. Usar localhost durante todo o fluxo para preservar os cookies.
3. Entrar com senha, confirmar credenciais na área da conta e clicar em Vincular Google. Escolher uma conta com o mesmo e-mail verificado. Sair e testar Entrar com Google.

O fluxo usa Authorization Code com PKCE, state de uso único vinculado ao navegador e nonce. O verificador OIDC confere a assinatura, emissor, audiência e expiração. A associação usa o identificador sub do Google e exige que o e-mail continue coincidindo. Mudanças de endereço exigem novo vínculo. Não cria cadastro nem associa automaticamente pelo e-mail. Não persiste tokens de acesso do Google. O teste local simula a identidade após verificação. Validar consentimento e retorno reais com credenciais próprias.

## Criptografia pós-quântica

O HTTPS direto exige TLS 1.3 e usa os grupos padrão da biblioteca Go. O teste TestHybridTLS restringe o cliente a X25519MLKEM768 e verifica o grupo negociado. Clientes diferentes podem negociar grupos clássicos. A configuração cobre a troca de chaves compatível. Ela não altera o armazenamento de senhas, as assinaturas do provedor ou os certificados existentes. Se um proxy terminar o TLS, verificar cada trecho separadamente.

## Administração da plataforma (requisito futuro)

O [painel administrativo](DASHBOARDS.md) exige role global explícita, MFA configurado e validado em sessão completa, autorização por operação e revogação imediata. A role owner da clínica não concede acesso. Provisionar localmente e auditar; permitir onboarding/recuperação de MFA pelo fluxo de conta protegido, sem acesso a /admin até completar a verificação. Se não houver membership de clínica, limitar sessão de onboarding aos ajustes de segurança e logout. Não criar bypass ou conta padrão; definir e testar recuperação de administrador antes de habilitar o painel global.

## Limites antes do piloto

Testar recuperação de conta, isolamento por clínica, política de MFA obrigatório para perfis administrativos, controle de tráfego na borda, notificações sobre alterações de segurança e passkeys resistentes a phishing. Não habilitar envio externo de dados de teste. Continuar com testes locais sem CI/CD.

## Referências

[NIST SP 800-63B](https://pages.nist.gov/800-63-4/sp800-63b.html) · [OWASP senhas](https://cheatsheetseries.owasp.org/cheatsheets/Password_Storage_Cheat_Sheet.html) · [OWASP MFA](https://cheatsheetseries.owasp.org/cheatsheets/Multifactor_Authentication_Cheat_Sheet.html) · [OWASP recuperação](https://cheatsheetseries.owasp.org/cheatsheets/Forgot_Password_Cheat_Sheet.html) · [Google OIDC](https://developers.google.com/identity/openid-connect/openid-connect) · [Go TLS](https://pkg.go.dev/crypto/tls) · [NIST pós-quântica](https://csrc.nist.gov/News/2024/postquantum-cryptography-fips-approved)
