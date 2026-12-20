# Atendimento · primeira versão local

**Somente para demonstração com dados sintéticos.** A [especificação](ATENDIMENTO.md) descreve o produto pretendido. Esta versão implementa partes de CARE-01 a CARE-07 e auditoria básica. Não usar para atendimento real, coleta de assinatura válida, publicidade ou custódia de prontuários.

## Como testar

1. Subir a aplicação e criar contas fictícias conforme o [README](../README.md). O servidor aplica a migração aditiva 0012 na inicialização mesmo com as rotas desativadas. Usar uma base descartável.
2. Conferir os IDs das contas de demonstração associadas à clínica. No Compose local, executar o comando abaixo.
3. No arquivo local `.env`, preencher `CARE_LOCAL_MEMBERS` com pares de clínica e conta separados por vírgulas, sem espaços. Exemplo para as contas 7 e 9 da clínica 3, `CARE_LOCAL_MEMBERS=3:7,3:9`. Usar os IDs reais da base de teste, não o ID da profissional do catálogo. O Compose define `APP_ENV=local`.
4. Executar `docker compose up -d --build web`. Abrir Clientes, escolher uma cliente fictícia e clicar em Atendimento. Também há um link no detalhe de uma reserva. Para desligar, esvaziar a variável e recriar o serviço. Os registros existentes permanecem no banco.

```sh
docker compose exec db psql -U postgres -d studio -c "SELECT m.clinic_id, m.account_id, a.email FROM memberships m JOIN accounts a ON a.id=m.account_id WHERE m.active ORDER BY 1,2"
```

## Navegação por caso

Abra Atendimento na ficha da cliente e selecione um caso. O endereço base é `/clients/{id}/care?case={caso}`. Cada área consulta apenas os detalhes da seção escolhida, além do contexto da cliente, dos casos autorizados e da autorização atual. A leitura é auditada.

| Área | Parâmetro adicional | Perfil |
|---|---|---|
| Anamnese e plano | Nenhum | Atribuído ou responsável |
| Prontuário e histórico | section=entries | Atribuído ou responsável. Leitura bloqueia escrita. |
| Antes e depois | gallery=1 | Colaboração ou responsável. Envio reservado à responsável. |
| Documentos e assinatura | section=documents | Responsável |
| Equipe do caso | section=team | Responsável |

A restrição é validada no servidor. Uma pessoa sem atribuição não recupera o caso por URL salva. O modo de leitura é adicional às regras do perfil. Para abrir outro caso, selecione o nome na lista e escolha a seção no caso de destino.

## Jornada de verificação

- Registrar duas queixas e selecionar tratamento prévio em uma delas. Com JavaScript, adicionar até 12 queixas e até 12 tratamentos por queixa. Sem JavaScript, o formulário oferece três blocos e um tratamento por bloco. Datas e duração relatadas são livres. Registrar dor zero ou deixar sem avaliação.
- Selecionar o caso, atualizar o plano, abrir Prontuário e incluir evolução com satisfação de 1 a 5 e registrar adendo. Notas anteriores permanecem no histórico. O plano tem controle de versão. Alterar o plano invalida termo pendente. O acompanhamento do mesmo caso usa novas evoluções.
- Em Equipe do caso, a responsável pode conceder leitura ou colaboração e depois revogar. Abrir outra sessão para testar. A pessoa convidada precisa estar na lista local e na clínica. A leitora não recebe fotos ou termos. A colaboradora lê imagens e adiciona evolução. A responsável administra fotos, documentos e acesso. O botão Somente leitura é uma visualização adicional.
- Incluir fotos fictícias em Antes, Durante ou Depois. Enviar até 32 JPEG ou PNG, 16 MiB e 32 MP por foto, 128 MiB por requisição. Aguardar a conversão ou clicar em Atualizar. A galeria mostra 12 itens por página e permite comparar dois na mesma página. O AVIF é uma cópia com perdas e o original é descartado após processamento. Consulte [formatos, fila e benchmark](CARE_MEDIA.md).
- Revisar o nome, texto do termo e plano. Fechar as demais abas e usar um dispositivo de teste dedicado. Passar para assinatura encerra a sessão profissional atual no servidor. A tela isolada recebe uma credencial de uso único por até dez minutos. A cliente fictícia pode assinar com caneta, dedo ou mouse, recusar ou cancelar. Assinar exige JavaScript. Confirmar a decisão entrando novamente na conta. A tela lista os dez documentos mais recentes.
- O sistema não remove conteúdo já exibido em outras abas ou aplicativos do dispositivo. A simulação não autentica a identidade civil, não certifica o documento e não substitui validação jurídica ou profissional.

## Implementação e limites

O servidor usa GET e POST em `/clients/{id}/care`, leitura autenticada em `/clients/{id}/care/media/{asset}` e GET e POST em `/signing`. A consulta carrega uma ficha por vez. Casos e histórico usam páginas de 25 com cursor opaco. A galeria e o desenho da assinatura usam bytea no PostgreSQL local. O módulo JS é restrito às páginas de atendimento e assinatura. Não há serviço externo.

Ainda faltam perfis clínicos independentes do cadastro comercial, aceite de convites e transferência de responsabilidade, formulários versionados, coleta estruturada de todas as datas, associação de várias visitas ao mesmo caso, autosave, documentos regulamentados, cópia segura para a titular, gestão de retenção e descarte, armazenamento cifrado dedicado, testes de restauração e validação em tablet físico. A lista local habilita abertura de casos para clientes da clínica. Não habilita leitura de casos de outras profissionais sem atribuição.

Categorias clínicas ficam separadas de campanhas. Preferências comerciais por finalidade, tarefas assistenciais privadas, convite remoto por e-mail, conciliação de contrato e adaptação fiscal permanecem pendentes. Não há mudança automática em reservas, campanhas ou vendas. Aplicar os [critérios de governança](CARE_GOVERNANCE.md) antes de considerar qualquer piloto.

## Verificação reproduzível

Com PostgreSQL descartável em `TEST_DATABASE_URL`, executar a partir da raiz. A etapa de navegador exige Python com Playwright e Pillow, Chromium em `CHROMIUM_PATH` e, para a auditoria automática, `AXE_CORE_PATH` apontando para axe.min.js. As capturas históricas de [desktop, celular e assinatura](screenshots/care/) anteriores à divisão por seções usam dados sintéticos.

```sh
go vet ./...
go test -tags nodynamic -race -count=1 -shuffle=on ./...
RUN_BROWSER=1 go test -tags nodynamic -count=1 -v ./internal/platform/web -run '^TestCare'
go build -tags nodynamic ./...
```

O teste inicial encontrou 404 na rota ausente. O teste de histórico falhou enquanto o segundo tratamento não persistia. A jornada de navegador também revelou campos repetidos indevidamente pelo fallback HTML. Os testes cobrem isolamento, revogação, escrita concorrente do plano, decisão única, recusa, expiração e assinatura simulada. Não representam aprovação das fases clínicas completas.

## Visitas, plano e evolução · migração 0015

Na agenda, registre uma chegada e abra Atendimento pelo detalhe da reserva. A rota aceita o parâmetro `appointment` para reservas em espera, em atendimento ou concluídas. A clínica e a cliente devem coincidir. Selecionar um caso apenas abre sua ficha. A responsável pode vinculá-lo pelo botão explícito ou iniciar outra anamnese. Cada queixa nova fica ligada à mesma visita. Reabrir a reserva recupera o vínculo acessível mais recente. Se não houver vínculo acessível, a tela oferece os casos que a pessoa pode consultar.

Uma reserva tem no máximo um encontro. A tabela `care_case_visits` permite associar vários casos ao encontro e vários encontros ao caso. A migração copia as associações iniciais com reserva e preserva a origem em `care_cases.encounter_id`. A chave composta impede vínculos repetidos. A consulta de progresso conta apenas reservas concluídas, inclusive se a conclusão ocorrer depois do vínculo. A frequência e a próxima data são previsões manuais. A previsão não cria agendamento. A contagem é cumulativa por caso, inclusive após revisão da meta. O saldo comercial continua independente.

Para testar, vincule uma reserva concluída e outra em espera ao mesmo caso. Defina três sessões e confira uma realizada e duas restantes. Conclua a segunda e reabra a ficha. Verifique duas realizadas e uma restante. Registre uma evolução com lote, validade e satisfação. Confira as últimas cinco avaliações no plano e o histórico paginado no prontuário. Uma nota inserida fora do contexto de reserva continua permitida e não altera a contagem.

Cada evolução salva é definitiva. A correção exige motivo e complemento em um adendo vinculado. Abra o plano em duas abas e salve versões diferentes. A segunda resposta deve devolver HTTP 409, exibir a versão atual e manter a proposta editável para revisão explícita. A nova gravação exige a versão atual. O termo de demonstração incorpora as previsões vigentes. Os termos já decididos continuam imutáveis.

Não usar dados reais. A decisão de ativação clínica, os questionários versionados, os rascunhos e a transferência formal de responsabilidade seguem no [checklist](ROADMAP.md).
