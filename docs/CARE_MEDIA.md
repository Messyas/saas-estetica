# Fotos do atendimento local

Somente demonstração com imagens fictícias. Veja [ativação](CARE_LOCAL.md) e [limites de governança](CARE_GOVERNANCE.md). A migração 0013 é aditiva. Mantém os JPEG antigos, inclusive como fallback quando não há miniatura. Assinaturas permanecem em PNG sem perdas.

## Decisão de armazenamento

O caminho anterior recodificava em JPEG 88 dentro da requisição e baixava a foto toda na lista. Agora o servidor aceita JPEG e PNG, aplica orientação EXIF, reduz o maior lado para até 2560 px com Lanczos e grava AVIF 70, velocidade 8, 4:2:0. A prévia usa WebP 84, método 4, até 400 px. Sem ampliação. Os encoders recebem pixels sem os metadados originais. Saídas acima de 5 MiB ou 512 KiB respectivamente geram falha visível. A foto completa é carregada ao abrir ou comparar. A lista usa cursor por data e ID, 12 itens por página e carregamento sob demanda. A comparação funciona dentro da página atual. Use navegador com AVIF e WebP.

| Ensaio com três PNG | Total dos arquivos principais | Tempo da imagem 512 × 512 |
|---|---:|---:|
| JPEG 88 | 111.349 B | 6 ms |
| WebP 84 | 71.826 B | 176 ms |
| WebP 88 | 90.958 B | 142 ms |
| AVIF 65 | 53.095 B | 373 ms |
| AVIF 70 | 65.258 B | 315 ms |

A economia observada de 41,4% exclui miniaturas, fila, WAL, índices e backups. O primeiro uso do AVIF também tem custo de inicialização. Amostras do Go (image/testdata/video-001.png), gen2brain/webp v0.6.4 (testdata/test.png) e x/image v0.49.0 (testdata/blue-purple-pink-large.png). PSNR RGB em dB contra cada PNG, decodificação independente com Pillow e cálculo por erro quadrático médio. JPEG 88 obteve 34,05 / 34,45 / 45,95 e AVIF 70 obteve 34,28 / 34,58 / 42,21. AVIF 65 economizou mais, com queda nas três medições em relação ao 70. Os valores de qualidade dos codecs usam escalas distintas.

Amostra pequena, sem validação de textura de pele ou fidelidade de cor. Há perdas de detalhe, resolução e perfis de cor. A imagem resultante não permite recuperar o original. Antes de um piloto, avaliar visualmente amostras representativas, decidir preservação de originais e definir armazenamento privado cifrado, retenção e restauração. Não usar como arquivo clínico.

Implementação Go com [gen2brain/avif](https://github.com/gen2brain/avif), [gen2brain/webp](https://github.com/gen2brain/webp) e [imaging](https://github.com/disintegration/imaging). O Docker usa `CGO_ENABLED=0` e `-tags nodynamic` para dispensar bibliotecas instaladas na máquina.

## Concorrência e recuperação

1. O formulário envia metadados e autorização antes dos arquivos. A rota valida a responsável, lê multipart sequencialmente e admite dois arquivos em leitura por processo. As demais submissões esperam com prazo de leitura de cinco minutos. Até 32 fotos, 16 MiB por arquivo, 128 MiB incluindo multipart, 32 MP e 12 mil pixels por dimensão. O cabeçalho é verificado antes de enfileirar.
2. Cada arquivo entra em `staged` por transação curta. Um bloqueio consultivo serializa a verificação e reserva de espaço no esquema. Até 512 MiB temporários por clínica, 2 GiB e 8192 itens ativos por esquema. HTTP 429 sugere nova tentativa após 15 segundos. Reenviar o lote completo. O limite mede bytes de entrada, não uso físico do disco.
3. Uma transação revalida acesso e ativa o lote inteiro. A mesma chave com os mesmos dados e hashes evita duplicação. Alterar o conteúdo com a mesma chave gera 409. O servidor descarta staging incompleto ou repetido. Uma nova chave representa outra operação.
4. Cada consumidor reivindica uma foto por `FOR UPDATE SKIP LOCKED`. A conversão ocorre fora da transação. Uma concessão expirada após cinco minutos permite retomada. Apenas o detentor atual pode publicar. Falhas do codec permitem até três tentativas. Uma foto corrompida pode falhar após aceite sem cancelar as demais.
5. A publicação verifica vínculos e responsável, audita e remove a entrada em transação. Na falha definitiva o conteúdo é removido e o aviso permanece cerca de 24 horas. Limpeza a cada cinco minutos remove staging abandonado há 15 minutos. Sem consumidores, pendências ficam no banco até retomada. Originais podem conter EXIF e sobreviver no WAL e em backups. Exclusão lógica não garante apagamento físico.

## Operação e testes

Começar com `CARE_MEDIA_WORKERS=1` por processo. Valores de 1 a 4 são aceitos. O limite de memória do Go é flexível. No ensaio sintético 4000 × 3000 em Linux amd64, com três iterações após aquecimento, o pico residente do processo de teste passou de 735 MiB para 533 MiB com `GOMEMLIMIT=384MiB`, padrão do Compose. O tempo médio passou de 2,08 para 3,22 segundos. As medições ocorreram em máquina compartilhada. PNG de 32 MP, várias instâncias, PostgreSQL e uploads simultâneos podem exigir mais memória. Medir na VPS antes de aumentar o paralelismo.

```sh
go test -tags nodynamic -bench BenchmarkPhoto12MP -benchtime=3x ./internal/care
GOMEMLIMIT=384MiB go test -tags nodynamic -bench BenchmarkPhoto12MP -benchtime=3x ./internal/care
# Configure TEST_DATABASE_URL para uma base de teste isolada.
go test -tags nodynamic -race -count=1 -run TestConcurrentCareUploads ./internal/platform/web
```

O teste de seis arquivos falhava com 422 antes da mudança. A regressão cobre dois usuários, reenvios concorrentes, conflito de chave, retomada, dois consumidores, isolamento das duas variantes e descarte de entrada truncada. Para verificar a fila sem expor identificadores, acompanhar volume e idade por estado.

```sql
SELECT state, count(*), sum(octet_length(source)) AS raw_bytes,
       now() - min(created_at) AS oldest
FROM care_media_jobs GROUP BY state;
```

Se a idade aumentar continuamente, verificar consumidores habilitados, CPU, memória, espaço livre, WAL e autovacuum. A cota de entrada não limita o acervo final. Para crescimento sustentado, separar consumidores do processo HTTP e medir armazenamento de objetos privado antes de ampliar cotas.
