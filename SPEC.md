# Maré Engine API & Sidecar Specification (`v0.1.0`)

This document defines the exact CLI contract, startup protocol, REST endpoints, SSE real-time stream, JSON payloads, and disk persistence schema for `mare-engine` (Go sidecar powered by `github.com/anacrolix/torrent`).

---

## 1. CLI & Startup Protocol

### Binary & Flags

```
mare-engine --port <int> --data-dir <string> --default-save-path <string> --listen-port <int> --persist-listen-port --exit-on-stdin-eof
```

| Flag | Type | Default | Description |
| --- | --- | --- | --- |
| `--port` | `int` | `8080` | TCP port to listen on `127.0.0.1`. When `0`, binds to an ephemeral OS-assigned port (`127.0.0.1:0`). |
| `--data-dir` | `string` | `./data` | Directory for engine state (`state.json`), piece completion DB (`piece-completion.db`), and cached `.torrent` files (`torrents/<infoHash>.torrent`). |
| `--default-save-path` | `string` | `""` | Optional initial default download folder used when `state.json` does not define one (defaults to `~/Downloads` when empty). |
| `--listen-port` | `int` | `0` | BitTorrent peer listen port (`0` selects an ephemeral OS-assigned port). |
| `--persist-listen-port` | `bool` | `false` | When `true` and `--listen-port` is `0`, chooses a free port in `49152-65535` on first launch, saves it in `state.json`, and reuses it across restarts (choosing and saving a new free port if occupied). |
| `--exit-on-stdin-eof` | `bool` | `false` | Após a leitura do token, o motor consome o restante do `stdin` até EOF e encerra de forma limpa. Isso evita que o motor continue em execução se o app cair. |

### Entrada pelo `stdin`

Antes de abrir o servidor HTTP, o motor lê o token como a primeira linha do `stdin`. A linha contém de 1 a 256 bytes de token seguidos de `\n`. Se a linha estiver vazia, exceder o limite ou o `stdin` fechar antes do `\n`, o motor sai com código diferente de zero e emite um diagnóstico em `stderr` sem revelar o token. Com `--exit-on-stdin-eof`, o app mantém o pipe aberto após enviar a linha.

### Network Binding

- The HTTP server binds **strictly** to `127.0.0.1:<port>`. It never binds to `0.0.0.0` or external interfaces.

### Stdout Readiness Protocol & Logging

- All diagnostic logs are written strictly to **`stderr`**.
- **`stdout`** is reserved exclusively for machine-readable control events. Immediately after the TCP listener binds, the engine writes and flushes a single JSON line to `stdout`:

```json
{"event":"ready","port":51234}
```

### Graceful Shutdown

Ao receber `SIGINT`, `SIGTERM` ou EOF após a linha do token com `--exit-on-stdin-eof`:
1. Persist current state atomically to `<data-dir>/state.json`.
2. Close active SSE subscriber channels and stop the 1-second snapshot ticker.
3. Gracefully shut down the HTTP server (bounded timeout).
4. Close the `anacrolix/torrent` client and piece-completion storage.
5. Exit with code `0`.

---

## 2. Authentication & Error Responses

### Authentication

O app gera o token de sessão e o envia pelo `stdin` ao iniciar o motor. O token fica fora dos argumentos e do ambiente do processo.

Every endpoint under `/api/v1/*` requires the HTTP header:

```
Authorization: Bearer <token>
```

The token is validated using constant-time comparison (`crypto/subtle.ConstantTimeCompare`).

Before the token, the engine refuses any request that carries an `Origin` header, even an empty one (browsers send it; the app never does), and any request whose `Host` is not `127.0.0.1`, `localhost` or `::1`, with any port. Both answer `403 forbidden`, even with a valid token, so a web page reaching the port by DNS rebinding cannot use the API.

If the header is missing, malformed, or the token does not match:
- Status: `401 Unauthorized`
- Content-Type: `application/json`
- Body:

```json
{
  "error": "unauthorized",
  "message": "invalid or missing auth token"
}
```

### Standard Error Payload

All `4xx` / `5xx` error responses return JSON matching:

```json
{
  "error": "<code_slug>",
  "message": "<human_readable>"
}
```

Common error codes:
- `unauthorized` (`401`)
- `bad_request` (`400`)
- `not_found` (`404`)
- `conflict` (`409`), quando a ação depende de outro estado do torrent.
- `method_not_allowed` (`405`)
- `internal_error` (`500`)

---

## 3. Data Models

### `Torrent`

```json
{
  "infoHash": "0123456789abcdef0123456789abcdef01234567",
  "name": "ubuntu-24.04.1-desktop-amd64.iso",
  "status": "downloading",
  "error": null,
  "isCompleted": false,
  "progress": 0.425,
  "totalBytes": 6123456789,
  "downloadedBytes": 2602469135,
  "receivedBytes": 2602469135,
  "sentBytes": 52428800,
  "ratio": 0.0201,
  "returned": false,
  "returnedAt": null,
  "downloadSpeed": 12582912,
  "uploadSpeed": 524288,
  "etaSeconds": 280,
  "activePeers": 18,
  "totalPeers": 64,
  "savePath": "/Users/alice/Downloads",
  "downloadPath": "",
  "lastKnownPath": "/Users/alice/Downloads",
  "awaitingSelection": false,
  "sequential": false,
  "addedAt": "2026-12-04T22:30:00Z",
  "hasMetadata": true,
  "files": [
    {
      "index": 0,
      "path": "ubuntu-24.04.1-desktop-amd64.iso",
      "length": 6123456789,
      "completedBytes": 2602469135,
      "progress": 0.425,
      "selected": true,
      "priority": "normal"
    }
  ]
}
```

Field definitions:
- `infoHash` (`string`): Lowercase 40-character hex SHA-1 infohash.
- `name` (`string`): Torrent display name (from metadata, magnet `dn`, or fallback infohash).
- `status` (`string`): One of `"metadata" | "awaiting_selection" | "moving" | "downloading" | "seeding" | "paused" | "verifying" | "error"`.
  - `"awaiting_selection"` indica que os metadados chegaram e o motor aguarda a primeira seleção. Durante a busca, o estado é `"metadata"` e `awaitingSelection` já vale `true`. A espera tem precedência sobre a pausa.
  - `"moving"` indica a transferência dos arquivos conferidos ao destino final. O envio a peers fica suspenso durante a mudança.
  - `"verifying"`: Engine is re-hashing pieces (`progress` reflects verification progress `0.0` to `1.0`).
  - `"error"`: Actionable storage or runtime error (`error` is non-null; download and upload are halted until resolved).
  - `"paused"`: Torrent is paused by user.
  - `"metadata"`: O magnet aguarda metadados. Com `awaitSelection`, a busca antecede a escolha mesmo quando o item foi incluído pausado.
  - `"seeding"`: Metadata present, not paused, and all selected files are completed (`isCompleted == true`).
  - `"downloading"`: Metadata present, not paused, and selected files are still downloading.
- `error` (`TorrentError | null`): `null` quando o torrent está sem erro. Quando há erro, contém `code` (`missing_folder`, `volume_offline`, `disk_full` ou `other`), `message` em português e `path` com a pasta base afetada (`savePath` ou `downloadPath`).
- `isCompleted` (`bool`) indica que há seleção concluída no destino final. Durante a espera ou a mudança vale `false`.
- `awaitingSelection` (`bool`) aparece em todas as respostas, inclusive nos snapshots SSE.
- `sequential` (`bool`) indica se o download segue a sequência descrita em `PUT /files`. Aparece em todas as respostas com o torrent, inclusive nos snapshots SSE.
- `downloadPath` (`string`) identifica a subpasta exclusiva em Incompletos. A string vazia indica que o armazenamento usa `savePath`, o destino final.
- `lastKnownPath` (`string`) indica onde abrir o Finder. Em erro, vale `error.path`, inclusive se o disco do destino final sumiu com os arquivos ainda em Incompletos. Sem erro, vale `downloadPath` quando preenchido e `savePath` nos demais casos.
- `progress` (`float64`): `0.0` to `1.0`, computed as `downloadedBytes / totalBytes` over **selected** files (`0.0` if `totalBytes == 0`), or piece verification progress while `status == "verifying"`.
- `totalBytes` (`int64`): Sum of `length` for all files where `selected == true`.
- `downloadedBytes` (`int64`): Sum of `completedBytes` for all files where `selected == true`.
- `receivedBytes` (`int64`): Cumulative useful payload bytes received across sessions (persisted base + current session `BytesReadUsefulData`).
- `sentBytes` (`int64`): Cumulative useful payload bytes sent across sessions (persisted base + current session `BytesWrittenData`).
- `ratio` (`float64`): `sentBytes / max(receivedBytes, downloadedBytes)` (`0.0` when denominator is `0`).
- `returned` (`bool`): `true` once `ratio >= 1.0`. Sticky once set (remains `true` even if file selection later changes).
- `returnedAt` (`string | null`): RFC 3339 UTC timestamp when `returned` became `true`, or `null`.
- `downloadSpeed` (`int64`): Current download rate in bytes/second (computed over 1-second intervals; `0` when paused, verifying, or in error).
- `uploadSpeed` (`int64`): Current upload rate in bytes/second (computed over 1-second intervals; `0` when paused, verifying, or in error).
- `etaSeconds` (`int64 | null`): Estimated remaining seconds `(totalBytes - downloadedBytes) / downloadSpeed`. `null` when paused, verifying, in error, completed, metadata unavailable, or `downloadSpeed <= 0`.
- `activePeers` (`int`): Number of currently connected active peers.
- `totalPeers` (`int`): Total known peers (active + half-open + pending).
- `savePath` (`string`): Destination directory path for this torrent.
- `addedAt` (`string`): RFC 3339 UTC timestamp when the torrent was added.
- `hasMetadata` (`bool`): Whether torrent metainfo (`Info`) has been resolved.
- `files` (`TorrentFile[]`): Array of files inside the torrent (`[]` when `hasMetadata == false`).

### `TorrentFile`

- `index` (`int`): Zero-based file index in `info.UpvertedFiles()`.
- `path` (`string`): Relative file path inside the torrent (slash-separated).
- `length` (`int64`): Total file size in bytes.
- `completedBytes` (`int64`): Completed bytes for this file.
- `progress` (`float64`): `0.0` to `1.0` (`1.0` if `length == 0`).
- `selected` (`bool`): Whether this file is selected for download.
- `priority` (`string`) admite `"normal"` e `"high"`. Um arquivo desmarcado fica com `PiecePriorityNone`. Uma peça compartilhada segue a maior prioridade dos arquivos selecionados que atende. O motor baixa a peça inteira e pode gravar a parte que corresponde a um arquivo desmarcado no `.part` desse arquivo.

### `SpeedSample`

- `timestamp` (`string`): RFC 3339 UTC timestamp.
- `downloadSpeed` (`int64`): Aggregate download speed across all torrents (bytes/sec).
- `uploadSpeed` (`int64`): Aggregate upload speed across all torrents (bytes/sec).

---

## 4. REST Endpoints

All JSON responses use `Content-Type: application/json`.

### `GET /api/v1/health`

Health check.

- **Response `200 OK`**:
```json
{
  "status": "ok",
  "version": "0.1.0"
}
```

### `GET /api/v1/stats`

Returns cumulative lifetime transfer totals (current torrents plus archived totals from removed torrents).

- **Response `200 OK`**:
```json
{
  "lifetimeReceivedBytes": 12884901888,
  "lifetimeSentBytes": 6442450944
}
```

### `GET /api/v1/speed-history`

Retorna até 600 amostras agregadas de velocidade em memória, da mais antiga para a mais recente. O amostrador registra em intervalos de um segundo enquanto há trabalho. Quando o laço para por ociosidade, o intervalo aparece como um salto entre os instantes das amostras adjacentes, sem preencher a lacuna com amostras artificiais.

- **Response `200 OK`**:
```json
{
  "samples": [
    {
      "timestamp": "2026-12-05T15:00:00Z",
      "downloadSpeed": 12582912,
      "uploadSpeed": 524288
    }
  ]
}
```

### `GET /api/v1/settings`

Returns current engine settings.

- **Response `200 OK`**:
```json
{
  "defaultSavePath": "/Users/alice/Downloads",
  "useIncompletePath": true,
  "incompletePath": "/Users/alice/Downloads/Maré incompletos",
  "listenPort": 54321,
  "downloadLimit": 0,
  "uploadLimit": 0,
  "lightMode": false,
  "lightDownloadLimit": 1000000,
  "lightUploadLimit": 200000
}
```

### `PATCH /api/v1/settings`

Atualiza os campos enviados e grava as configurações em `state.json`. Os limites normais e do modo leve usam bytes por segundo. O motor arredonda qualquer valor de 1 a 63.999 B/s para 64.000 B/s (64 KB/s). O valor `0` significa sem limite. O máximo aceito em cada um dos quatro campos é 1.000.000.000 B/s (1 GB/s).

A resposta já contém os valores arredondados. O motor muda os limites sem reiniciar o cliente e mantém os torrents carregados. Mudar um limite ou ligar ou desligar o modo leve pode levar até cerca de 5 s para surtir efeito na transferência, enquanto as esperas já agendadas terminam. Em testes locais, o primeiro avanço ao passar do mínimo para ilimitado apareceu perto de 0,25 s no recebimento por peer, de 0,5 s no recebimento por web seed e de 4 s no envio ao peer, dentro do prazo de até cerca de 5 s.

- **Request Body**:
```json
{
  "defaultSavePath": "/Users/alice/Downloads/Torrents",
  "incompletePath": "/Users/alice/Downloads/Parciais",
  "useIncompletePath": true,
  "downloadLimit": 5000000,
  "uploadLimit": 0,
  "lightMode": true,
  "lightDownloadLimit": 1000000,
  "lightUploadLimit": 200000
}
```
- **Response `200 OK`**: `<Settings>`
- **Erros**. O PATCH devolve `400 bad_request` se algum limite for negativo ou exceder 1.000.000.000 B/s, ou se `defaultSavePath` estiver vazio ou não puder ser resolvido ou criado como pasta. Nenhuma configuração muda quando o PATCH é rejeitado.
- **`defaultSavePath`**. Uma pasta existente é aceita; uma pasta ausente só é criada quando a pasta acima dela existe (o motor cria só a última parte). Um caminho sob um volume desconectado em `/Volumes` é recusado sem criar nada. O motor reconhece as pastas pela identidade no disco (dispositivo e inode), e não pelo texto: um link, outra grafia de maiúsculas e o firmlink do APFS (`/System/Volumes/Data/Volumes`) contam como `/Volumes`, e o mesmo vale para a pasta de dados. Uma pasta que sobrou em `/Volumes/<nome>` sem disco montado conta como volume desconectado. A pasta de dados do motor e o pacote `.app` do Maré, e qualquer pasta dentro deles, são recusados. Um caminho com uma parte longa demais ou inválida para o sistema de arquivos é recusado com `400`.

A opção `useIncompletePath` começa ligada. A raiz `incompletePath` começa em `~/Downloads/Maré incompletos`. Com `--default-save-path` explícito, a raiz começa em `<pasta inicial>/Maré incompletos`, inclusive no Debug isolado. O PATCH aceita esses dois campos independentemente. A validação de `incompletePath` segue as mesmas regras de `defaultSavePath`, inclusive identidade no disco, pastas protegidas e criação apenas do último componente. Uma mudança vale para inclusões futuras. Cada torrent conserva seus próprios caminhos.

### `GET /api/v1/torrents`

Lists all torrents sorted by `addedAt` ascending (stable order).

- **Response `200 OK`**:
```json
{
  "torrents": [ ... ]
}
```

### `GET /api/v1/torrents/{infoHash}`

Fetches a single torrent with full file list.

- **Response `200 OK`**: `<Torrent>`
- **Errors**: `404 not_found` if `infoHash` is unknown.

### `POST /api/v1/torrents/magnet`

Adds a torrent from a `magnet:` URI. If the torrent already exists, returns `200` or `201` with the existing/updated torrent.

- **Request Body**:
```json
{
  "uri": "magnet:?xt=urn:btih:...",
  "savePath": "/optional/custom/folder",
  "paused": false,
  "awaitSelection": true,
  "sequential": false
}
```
  - `uri` (`string`, required): Must be a valid `magnet:` URI.
  - `savePath` (`string`, optional): Defaults to `settings.defaultSavePath`.
  - `paused` (`bool`, optional): Defaults to `false`.
  - `awaitSelection` (booleano opcional, padrão `false`) adia a abertura do armazenamento de dados até a escolha. Os metadados continuam sendo obtidos e guardados no cache privado do motor.
  - `sequential` (booleano opcional, padrão `false`) ativa a ordem descrita em `PUT /files`.
- **Response `201 Created`**: `<Torrent>`
- **Errors**: `400 bad_request` if `uri` is missing or invalid, including a magnet without a usable info hash: no `xt`, an all-zero `btmh`, or a `btih` equal to the first 20 bytes of the `btmh` (an absent hash counts as zero, so an all-zero `btih` without `btmh`, or a `btmh` whose first 20 bytes are zero without `btih`, is refused), or if `savePath` is inside the engine data folder or the app bundle.

### `POST /api/v1/torrents/file`

Adds a torrent from an uploaded `.torrent` file via `multipart/form-data`.

- **Form Fields**:
  - `awaitSelection` (texto opcional `"true"` ou `"false"`, padrão `"false"`) tem a mesma regra do magnet. Com `"true"`, a resposta de inclusão já contém a lista desmarcada. O motor pode reservar uma pasta vazia, e só cria arquivos de conteúdo depois da escolha.
  - `file` (required): Binary `.torrent` file (max 16 MiB).
  - `savePath` (optional string): Defaults to `settings.defaultSavePath`.
  - `paused` (optional string `"true"` / `"false"`): Defaults to `"false"`.
  - `sequential` (texto opcional `"true"` ou `"false"`, padrão `"false"`) ativa a ordem descrita em `PUT /files`. Outro valor não vazio retorna `400 bad_request`.
- **Response `201 Created`**: `<Torrent>`
- **Errors**: `400 bad_request` if `file` is missing, exceeds size limit, is not valid bencoded metainfo, or is rejected by the torrent client; if `savePath` is inside the engine data folder or the app bundle; if any of the torrent's file paths, or the `.part` path the storage writes to, would fall inside the engine data folder or the app bundle (a destination above one of them, a symbolic link to a file there, or a hard link to one of its files); if any of those paths is a file with more than one hard link (the engine cannot find every name of an inode, so it refuses any shared one); if a link among those paths leads outside the destination; or if the destination is present but the storage refuses the torrent's paths (for example a symbolic link that leaves the destination). In those cases the torrent does not enter the queue, the client releases it and nothing is cached. The decision comes from the cause of the opening failure, without a second look at the disk: a missing or disconnected destination, or a read or write error from the disk, keeps the torrent in the queue with its `error` set, as below. An error that reconnecting the disk cannot fix (a name too long or invalid for the file system, a loop of links, a file in place of a folder of the path) is a `400`, for an explicit `savePath` and for the default one. Paths are checked as the system opens them: links are followed part by part, also inside a link's target, and a link that leads to another volume counts for that volume. The single file without a usable name is checked under the hash the library hands to the storage.
- **Opening refused after restore or late metadata**: a restored torrent, or a magnet whose metadata arrives later, whose storage the engine refuses to open (path rules, protected folder, volume) stays in the queue with its `error` set and transfer blocked; `resume` checks again and keeps the error while the refusal holds. `resume` opens the storage of an already open torrent again, with the same checks (protected folders, links that leave the destination, shared hard links, volume), and closes the previous one with its open files and mappings, since the destination may have changed during the pause. Every write after `resume` goes through the storage that was just checked.
- **Destination unavailable**: with a disconnected volume, for the destination or for any file path of the torrent and its `.part`, or a missing destination folder (subfolders of the torrent are created by the storage on a present volume), the torrent enters the queue with its `error` set and the storage stays closed, so no folder or empty file is created until `resume` finds the destination again. The check runs right before the storage opens; if the disk leaves after the check and before the storage creates the empty files, the library may create their folders on the internal disk (open item in `docs/a-construir.md`).

### `POST /api/v1/torrents/{infoHash}/pause`

Pauses downloading and uploading for the specified torrent and persists paused state.

- **Response `200 OK`**: `<Torrent>`
- **Errors**: `404 not_found` if `infoHash` is unknown.

### `POST /api/v1/torrents/{infoHash}/resume`

Resumes downloading/uploading for the specified torrent, checks destination folder/volume availability (clearing any resolved storage error), re-applies file priorities for selected files, and persists state.

- **Response `200 OK`**: `<Torrent>` (may remain in `status: "error"` if the destination folder/volume is still unavailable)
- **Errors**: `404 not_found` if `infoHash` is unknown.

### `POST /api/v1/torrents/{infoHash}/verify`

Triggers background piece re-hashing (`status: "verifying"` with `progress` from `0.0` to `1.0`). Upon completion, restores `seeding`, `downloading`, `paused`, or `error` depending on verified data and storage health.

- **Response `200 OK`**: `<Torrent>`
- **Errors**:
  - `404 not_found` if `infoHash` is unknown.
  - `400 bad_request` if metadata is not yet available.

### `PUT /api/v1/torrents/{infoHash}/files`

Atualiza a seleção, a prioridade ou a ordem de download. Durante a espera pela escolha, aceita também o destino final. Cada campo é opcional. Quando presente, `files` aceita `selected` e `priority` juntos ou separados para cada índice.

**Corpo da requisição**

```json
{
  "savePath": "/Users/alice/Downloads/Séries",
  "sequential": true,
  "order": [1, 0],
  "files": [
    { "index": 0, "selected": true, "priority": "high" },
    { "index": 1, "selected": true }
  ]
}
```
- **Resposta `200 OK`** com `<Torrent>`.
- **Erros**
  - `404 not_found` quando o `infoHash` é desconhecido.
  - `400 bad_request` quando uma edição de arquivos chega antes dos metadados, quando um `index` está ausente, é `null` ou está fora da lista, ou quando `priority`, `savePath` ou `order` é inválido. Antes dos metadados, a requisição precisa conter `savePath`, `sequential`, `order: []` ou `selectAll: true` e pode omitir `files` ou mandar a lista vazia. Uma requisição rejeitada preserva o estado do torrent.
  - `409 conflict` quando a requisição inclui `savePath` ou `selectAll` depois da primeira escolha ou quando há uma mudança de Incompletos em andamento ou pendente.

`selectAll: true` ("Baixar tudo" da janela de escolha) só vale durante a espera. Com a lista conhecida, marca todos os arquivos e confirma a escolha como um PUT comum. Antes dos metadados, encerra a espera na hora e grava o pedido: o item segue em `metadata` com `awaitingSelection: false`, e quando os metadados chegam todos os arquivos entram selecionados e o armazenamento abre, como num magnet incluído sem `awaitSelection`. O pedido sobrevive a reabrir o motor.

Com `awaitingSelection: true`, uma lista vazia, mudanças apenas de prioridade ou uma seleção inteiramente desmarcada mantêm a espera. O primeiro PUT que deixa um arquivo selecionado grava a escolha antes de abrir o armazenamento. Um torrent pausado aguarda `resume` para transferir. Desmarcar tudo depois da primeira escolha conserva as regras de seleção existentes.

`savePath` segue as conferências da inclusão. Texto vazio usa a pasta padrão. Um destino indisponível fica registrado no torrent com seu erro. Com Incompletos, `downloadPath` continua apontando para a subpasta reservada e o novo destino é usado na publicação. No download direto, o armazenamento abre na pasta nova quando a seleção é confirmada. Ao trocar a pasta direta, o motor tenta liberar a reserva anterior se ela estiver vazia, tiver sido criada por essa espera e continuar sem uso pelos demais itens ou ajustes. A troca é gravada antes de liberar a reserva.

`order` é a lista opcional de índices na ordem em que os arquivos aparecem na folha do app. Só este PUT atualiza a lista. Omitir o campo preserva a ordem guardada. Enviar `[]` apaga a ordem. O motor rejeita `null` no campo ou em um elemento, índices repetidos e índices fora da lista de arquivos.

`sequential: true` baixa um arquivo selecionado por vez. Se `order` cobrir todos os arquivos selecionados, o motor segue essa ordem. Sem uma lista completa para a seleção, segue a ordem lexicográfica do campo `files[].path` completo, sensível a maiúsculas, com desempate pelo índice. Arquivos de tamanho zero ficam fora da sequência. O arquivo atual só dá lugar ao próximo depois da verificação de todas as suas peças. A primeira peça pendente recebe a maior prioridade da biblioteca, e as demais peças do mesmo arquivo podem ser pedidas em paralelo. Uma peça compartilhada pode adiantar bytes de outro arquivo. As prioridades manuais ficam guardadas e voltam a valer com `sequential: false`. Omitir `sequential` preserva a opção atual.

#### Mudança ao concluir

Com Incompletos ligado, cada inclusão recebe sua própria subpasta em `incompletePath`, inclusive quando dois torrents têm arquivos homônimos. Com a opção desligada os dados vão direto ao destino final. Quando passam pelo hash todas as peças que cobrem a seleção, o motor bloqueia a transferência e fecha o armazenamento dos incompletos. Os arquivos conferidos seguem para `savePath`, inclusive o parcial que contém o outro lado de uma peça compartilhada. O motor aplica as conferências de caminhos e de propriedade dos arquivos à mudança.

No mesmo volume o motor usa rename sem substituição. Entre volumes, grava em temporários no destino e confere o tamanho antes da publicação. Todas as cópias precisam terminar antes da remoção de qualquer origem. O nome final recebe apenas arquivos completos da mudança. Um conflito com arquivo existente mantém o conteúdo do destino e identifica o arquivo na mensagem do erro `other`. Falta de espaço ou cota resulta em `disk_full`. Volume ausente resulta em `volume_offline` e pasta ausente em `missing_folder`. As demais falhas usam `other`. O campo `error.message` traz a explicação em português. `resume` permite repetir a operação depois de corrigir a causa.

Ao concluir, o motor limpa `downloadPath` e reabre o armazenamento no destino. As seleções posteriores baixam diretamente nessa pasta. Durante `moving`, as ações de pausa, retomada, verificação, seleção, localização e remoção respondem com `409 conflict`. Com um diário de mudança ainda pendente, a seleção e a verificação também respondem com `409 conflict`. Durante a espera pela escolha, `verify` responde com `409 conflict`.

### `PUT /api/v1/torrents/{infoHash}/location`

Recebe `{"savePath": "/caminho/escolhido/no/Finder"}`. A pasta escolhida é a base da árvore do torrent. Em `missing_folder` ou `volume_offline`, o motor valida essa base pelas regras de `savePath`, inclusive os caminhos dos metadados conhecidos. Substitui o caminho indicado em `error.path`. Fora de uma mudança pendente, reabre o armazenamento na pasta ativa e verifica as peças antes de retomar. A escolha de arquivos continua necessária se o torrent estava em espera.

Se a pasta que sumiu é o destino final de uma mudança, o motor atualiza `savePath` e retoma com o mesmo diário de Incompletos. Usa as identidades registradas no diário, sem reabrir o armazenamento da origem ou verificar novamente o hash das peças. O motor preserva o destino anterior se a mudança tiver arquivos já publicados que ele não encontra na origem nem na pasta escolhida.

A resposta `200 OK` contém o torrent atualizado. Durante a retomada da mudança, o estado é `moving` e `lastKnownPath` volta a apontar para Incompletos até os arquivos chegarem a `savePath`. Quando a ação inicia uma verificação, o estado é `verifying`. Pasta inválida retorna `400 bad_request`. Fora dos dois erros de pasta, ou se o diário não puder ser retomado com o novo destino, retorna `409 conflict`. Hash ausente na fila retorna `404 not_found`.

### `DELETE /api/v1/torrents/{infoHash}?deleteFiles=false`

Remove o torrent da fila persistida. Nesta rota, a pasta base dos arquivos é `downloadPath` quando preenchido e `savePath` nos demais casos.

- **Query Parameters**:
  - `deleteFiles` (`bool`, optional, default `false`): When `true`, the engine lists the torrent's own files for the app to move to the macOS Trash (decision of 09/12). This route leaves the files on disk; the app calls `FileManager.trashItem` on each listed path, so anything sent there can be recovered. The engine walks the torrent's file list with the same path rule as the storage (name as first part when present, infohash for a single file without a usable name) and considers, for each file, the final file and its `.part`. If the file list is one the storage refuses (two files on the same path, a file on another file's `.part` path or on a folder another file needs, a path that leaves the base directory), nothing is listed. If the torrent's storage did not open since the engine started (refused at opening, by the path rules or, with the local API checks, by a protected folder or a disconnected volume), nothing is listed. With the storage open, the source is the piece-completion record of this torrent: a final file enters only when it is a regular file with the exact length and every piece it spans is complete; a `.part` only when it is a regular file no larger than the file and at least one piece it spans is complete; a zero-length file only when it is empty. No path used by another torrent in the queue enters, including one whose removal is still pending (by name ignoring case and Unicode normalization, and by device and inode, also through a link in the other torrent's file), and nothing below a symbolic link inside the base directory enters, file or folder. If the metadata of a pending removal (this one or another in the queue) cannot be read or belongs to another infohash, nothing is listed and `filesError` says so. The base directory itself never enters.
- **Response `200 OK`**:
```json
{
  "deleted": true,
  "infoHash": "0123456789abcdef0123456789abcdef01234567",
  "trashFiles": ["/Users/gui/Downloads/Album/cd1/a.flac"],
  "trashDirs": ["/Users/gui/Downloads/Album/cd1", "/Users/gui/Downloads/Album"]
}
```
- `trashFiles` lists the files to move to the Trash. `trashDirs` lists the folders of the torrent's tree, deepest first, that the app removes afterwards only if empty (by `rmdir`) or holding only a regular `.DS_Store` (the folder goes to the Trash). A folder that holds a file the engine kept is not listed. Both are absent with `deleteFiles=false`. When the torrent left the queue but some file could not be checked, the response also carries `"filesError": "<mensagem para o usuário>"`; the app adds to it the files and folders that did not reach the Trash. A file the app cannot inspect (no permission, for example) counts as not moved; only a file that is already gone is skipped silently.
- With `deleteFiles=true`, the engine checks the destination before touching the queue, including an actual read of the folder, and the volume of each file of the torrent and of its `.part`, following a symbolic link to its target. A missing folder on a present disk passes (there is nothing to delete), after a second check that the volume is still mounted. A broken symbolic link in the destination path counts as a disconnected disk. A disconnected volume, for the destination or for any file, an unreadable destination, or a file or link the engine cannot inspect (no permission on a subfolder, for example) refuses the call and keeps the torrent in the queue and in `state.json`.
- **Errors**:
  - `404 not_found` if `infoHash` is unknown.
  - `409 files_unreachable` with `deleteFiles=true` when the destination disk, or the disk of any file of the torrent, is disconnected, or the destination is unreadable. The torrent stays in the queue; the message is ready to show to the user.

---

## 5. Real-Time Stream (SSE)

### `GET /api/v1/events?mode=full|lifecycle|totals`

Server-Sent Events stream with demand-driven emission:

- **Query Parameters**:
  - `mode` (`string`, optional, default `"full"`):
    - `"full"`: Used while the app window is open. Sends an initial `snapshot` immediately on connect, emits `snapshot` whenever queue state changes, forwards periodic 1-second `snapshot` ticks from the engine sampler when active, and emits `event: returned` when a torrent reaches `ratio >= 1.0`.
    - `"lifecycle"`: Used when the window is closed and at least one torrent is downloading. Sends zero periodic snapshots; emits `event: completed` when a torrent transitions to `isCompleted == true` and `event: returned` when a torrent reaches `ratio >= 1.0`.
    - `"totals"`: usado pelo app com a janela fechada, para o selo do Dock e a barra de menus. Manda um `event: totals` com o par atual ao conectar e outro só quando a soma das velocidades muda. Os totais vêm do amostrador que já roda durante a transferência; o modo não liga o amostrador nem a observação de peças. Quando o amostrador para, chega um último `totals` zerado. Sem transferência, nada é enviado. Não manda `snapshot`, `completed` nem `returned`.
  - Invalid `mode` values return `400 bad_request`.

Para decidir se mantém `lifecycle`, o app desconsidera os torrents com `awaitingSelection: true`, mesmo em `metadata`. A espera com metadados e a mudança de pasta dispensam amostragem de velocidade e observação de peças. O evento de conclusão de um torrent em Incompletos aguarda a publicação no destino final.

O motor observa as conclusões de peças de downloads em ordem mesmo sem inscrição SSE. A assinatura é usada só enquanto há peças pendentes e o torrent pode baixar.

Se a entrega ao cliente atrasar, snapshots periódicos e discretos consecutivos na fila dão lugar ao mais recente, e o mesmo vale para `totals` consecutivos. O snapshot inicial é preservado. As transições são entregues na ordem em que entraram na fila.

- **Response Headers**:
  - `Content-Type: text/event-stream`
  - `Cache-Control: no-cache`
  - `Connection: keep-alive`
- **Event Formats**:

```
event: snapshot
data: {"timestamp":"2026-12-04T22:31:00Z","totalDownloadSpeed":12582912,"totalUploadSpeed":524288,"lifetimeReceivedBytes":12884901888,"lifetimeSentBytes":6442450944,"latestSpeedSample":{"timestamp":"2026-12-04T22:31:00Z","downloadSpeed":12582912,"uploadSpeed":524288},"torrents":[...]}

```

```
event: totals
data: {"totalDownloadSpeed":9800000,"totalUploadSpeed":1100000}

```

```
event: completed
data: {"infoHash":"0123456789abcdef0123456789abcdef01234567","name":"ubuntu-24.04.1-desktop-amd64.iso"}

```

```
event: returned
data: {"infoHash":"0123456789abcdef0123456789abcdef01234567","name":"ubuntu-24.04.1-desktop-amd64.iso"}

```

### `SnapshotEvent` Payload

- `timestamp` (`string`): RFC 3339 UTC timestamp.
- `totalDownloadSpeed` (`int64`): Sum of `downloadSpeed` across all torrents (bytes/sec).
- `totalUploadSpeed` (`int64`): Sum of `uploadSpeed` across all torrents (bytes/sec).
- `lifetimeReceivedBytes` (`int64`): Cumulative lifetime bytes received across active and removed torrents.
- `lifetimeSentBytes` (`int64`): Cumulative lifetime bytes sent across active and removed torrents.
- `latestSpeedSample` (`SpeedSample | null`): Most recent 1-second sample from the speed history ring, or `null` when empty.
- `torrents` (`Torrent[]`): Current snapshot of all torrents.

### `CompletedEvent` & `ReturnedEvent` Payloads

- `infoHash` (`string`): Lowercase 40-char hex infohash.
- `name` (`string`): Torrent display name.

---

## 6. Disk Persistence (`<data-dir>/state.json`)

O motor grava a fila de forma atômica, trocando `state.json.tmp` por `state.json`. A pasta de dados e `torrents/` ficam com `0700`, e `state.json` e os `.torrent` em cache com `0600`, porque guardam URLs de tracker que podem ser privadas. O motor restringe ao abrir as pastas que já existiam com permissão ampla. O debounce de 300 ms agrupa inclusões, pausas e retomadas, além de mudanças na seleção de arquivos, na prioridade, nos metadados, em `returned` e nas configurações. Uma remoção confirmada grava a saída da fila e o acumulado na mesma troca de arquivo, antes de apagar o cache do torrent. A gravação periódica dos contadores ocorre no máximo uma vez a cada 5 minutos. Se o amostrador parar com bytes pendentes, o motor aguarda o próximo prazo para gravá-los. O encerramento grava o estado de forma síncrona.

Na abertura, o motor eleva limites salvos entre 1 e 63.999 B/s para 64.000 B/s e reduz valores acima de 1.000.000.000 B/s para esse máximo, nos quatro campos. O motor agenda a gravação quando corrige algum valor. Zero continua sem limite.

```json
{
  "defaultSavePath": "/Users/alice/Downloads",
  "useIncompletePath": true,
  "incompletePath": "/Users/alice/Downloads/Maré incompletos",
  "listenPort": 54321,
  "lightDownloadLimit": 1000000,
  "lightUploadLimit": 200000,
  "torrents": [
    {
      "infoHash": "0123456789abcdef0123456789abcdef01234567",
      "name": "ubuntu-24.04.1-desktop-amd64.iso",
      "magnetUri": "magnet:?xt=urn:btih:...",
      "hasTorrentFile": true,
      "savePath": "/Users/alice/Downloads",
      "downloadPath": "",
      "awaitingSelection": false,
      "sequential": false,
      "order": [0],
      "paused": false,
      "addedAt": "2026-12-04T22:30:00Z",
      "selectedFiles": {
        "0": true
      },
      "filePriorities": {
        "0": "normal"
      },
      "receivedBytes": 2602469135,
      "sentBytes": 2602469135,
      "returned": true,
      "returnedAt": "2026-12-05T15:00:00Z"
    }
  ]
}
```

Campos omitidos quando não têm valor:

- Na raiz, `listenPort` aparece quando há porta fixa salva. `downloadLimit`, `uploadLimit`, `archivedReceivedBytes` e `archivedSentBytes` aparecem quando são diferentes de zero. `lightMode` aparece quando está ativo. Arquivos de versões anteriores podem omitir `lightDownloadLimit` e `lightUploadLimit`; nesse caso o motor usa os padrões. Uma gravação atual guarda ambos, inclusive quando valem zero.
- Em cada torrent, `magnetUri` aparece quando há um link. `selectedFiles` e `filePriorities` aparecem quando os mapas têm entradas. `order` aparece quando há uma lista de índices guardada. `receivedBytes` e `sentBytes` aparecem quando diferentes de zero. `returned` aparece quando verdadeiro, e `returnedAt` quando existe um instante registrado. Um estado antigo pode ter `returned` sem `returnedAt`.

Quando `hasTorrentFile` é verdadeiro, o cache em `<data-dir>/torrents/<infoHash>.torrent` guarda os metadados do arquivo importado ou do magnet resolvido. O motor restaura esses torrents sem esperar uma nova busca de metadados.

A raiz conserva `incompletePath` e `useIncompletePath`, inclusive quando a opção vale `false`. A ausência desses campos em um estado antigo ativa os padrões para novas inclusões. Cada item antigo continua baixando diretamente em seu `savePath`. A ausência de `awaitingSelection` ou `sequential` equivale a `false` e a ausência de `downloadPath` equivale a `""`. O motor calcula `lastKnownPath` na resposta. Ao restaurar um download em ordem, o motor encontra o primeiro arquivo selecionado com peça pendente a partir da conclusão das peças no armazenamento.

As alterações de `sequential` e `order` usam o mesmo debounce da seleção. Ao reiniciar, o motor restaura a ordem guardada. A troca de destino durante a espera e a primeira confirmação da seleção são gravadas antes da resposta. O campo opcional `waitingDirectory` guarda o dispositivo e o inode da pasta de destino criada pelo motor durante a espera de um download direto. A identidade permite conferir a reserva antes de removê-la vazia após a troca de destino, inclusive depois de reiniciar.

O campo opcional `errorPath` registra a pasta associada ao erro do item. Na abertura, o motor confere a disponibilidade das pastas. Quando uma mudança pendente registrou erro na origem e ela continua indisponível, o erro continua apontando para a origem.

Durante a mudança o item guarda `move.files`. Cada entrada registra `index`, o indicador opcional `part`, o tamanho `size` e `source: {"device": N, "inode": N}`. Uma cópia entre volumes registra também `tempName` e a identidade `copy` no mesmo formato. Os caminhos dos arquivos vêm dos metadados. O diário entra na gravação atômica antes da publicação, inclusive quando a pasta de destino já está indisponível, e sai junto com a limpeza de `downloadPath`. Ao reabrir, o motor reconhece os arquivos publicados pela identidade registrada e refaz cópias interrompidas a partir da origem. A identidade opcional `privateDirectory` registra o dispositivo e o inode da subpasta criada pelo motor. Uma identidade zerada reserva o caminho até o volume voltar. A limpeza tenta remover apenas pastas vazias sob a raiz própria. O indicador opcional `verifyLocation` mantém a conferência da pasta localizada pendente até o fim da verificação.
