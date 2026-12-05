# Correnteza Engine API & Sidecar Specification (`v0.1.0`)

This document defines the exact CLI contract, startup protocol, REST endpoints, SSE real-time stream, JSON payloads, and disk persistence schema for `correnteza-engine` (Go sidecar powered by `github.com/anacrolix/torrent`).

---

## 1. CLI & Startup Protocol

### Binary & Flags

```
correnteza-engine --port <int> --token <string> --data-dir <string> --default-save-path <string> --listen-port <int> --persist-listen-port --exit-on-stdin-eof
```

| Flag | Type | Default | Description |
| --- | --- | --- | --- |
| `--port` | `int` | `8080` | TCP port to listen on `127.0.0.1`. When `0`, binds to an ephemeral OS-assigned port (`127.0.0.1:0`). |
| `--token` | `string` | *(required)* | Shared secret for API authentication. Process exits with non-zero status if empty. |
| `--data-dir` | `string` | `./data` | Directory for engine state (`state.json`), piece completion DB (`piece-completion.db`), and cached `.torrent` files (`torrents/<infoHash>.torrent`). |
| `--default-save-path` | `string` | `""` | Optional initial default download folder used when `state.json` does not define one (defaults to `~/Downloads` when empty). |
| `--listen-port` | `int` | `0` | BitTorrent peer listen port (`0` selects an ephemeral OS-assigned port). |
| `--persist-listen-port` | `bool` | `false` | When `true` and `--listen-port` is `0`, chooses a free port in `49152-65535` on first launch, saves it in `state.json`, and reuses it across restarts (choosing and saving a new free port if occupied). |
| `--exit-on-stdin-eof` | `bool` | `false` | When `true`, triggers clean shutdown if `stdin` closes (EOF), preventing orphan processes if the parent app crashes. |

### Network Binding

- The HTTP server binds **strictly** to `127.0.0.1:<port>`. It never binds to `0.0.0.0` or external interfaces.

### Stdout Readiness Protocol & Logging

- All diagnostic logs are written strictly to **`stderr`**.
- **`stdout`** is reserved exclusively for machine-readable control events. Immediately after the TCP listener binds, the engine writes and flushes a single JSON line to `stdout`:

```json
{"event":"ready","port":51234}
```

### Graceful Shutdown

On `SIGINT` or `SIGTERM`:
1. Persist current state atomically to `<data-dir>/state.json`.
2. Close active SSE subscriber channels and stop the 1-second snapshot ticker.
3. Gracefully shut down the HTTP server (bounded timeout).
4. Close the `anacrolix/torrent` client and piece-completion storage.
5. Exit with code `0`.

---

## 2. Authentication & Error Responses

### Authentication

Every endpoint under `/api/v1/*` requires the HTTP header:

```
Authorization: Bearer <token>
```

The token is validated using constant-time comparison (`crypto/subtle.ConstantTimeCompare`).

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
  "isCompleted": false,
  "progress": 0.425,
  "totalBytes": 6123456789,
  "downloadedBytes": 2602469135,
  "downloadSpeed": 12582912,
  "uploadSpeed": 524288,
  "etaSeconds": 280,
  "activePeers": 18,
  "totalPeers": 64,
  "savePath": "/Users/alice/Downloads",
  "addedAt": "2026-12-04T22:30:00Z",
  "hasMetadata": true,
  "files": [
    {
      "index": 0,
      "path": "ubuntu-24.04.1-desktop-amd64.iso",
      "length": 6123456789,
      "completedBytes": 2602469135,
      "progress": 0.425,
      "selected": true
    }
  ]
}
```

Field definitions:
- `infoHash` (`string`): Lowercase 40-character hex SHA-1 infohash.
- `name` (`string`): Torrent display name (from metadata, magnet `dn`, or fallback infohash).
- `status` (`string`): One of `"metadata" | "downloading" | "seeding" | "paused" | "error"`.
  - `"paused"`: Torrent is paused by user.
  - `"metadata"`: Magnet added and not paused, waiting for torrent info/metadata.
  - `"seeding"`: Metadata present, not paused, and all selected files are completed (`isCompleted == true`).
  - `"downloading"`: Metadata present, not paused, and selected files are still downloading.
  - `"error"`: Unrecoverable torrent error (if applicable).
- `isCompleted` (`bool`): `true` when `hasMetadata == true` and all selected bytes (`totalBytes > 0`) are downloaded (`downloadedBytes >= totalBytes`), or when 0 files are selected and metadata is present? Specifically: `hasMetadata && totalBytes > 0 && downloadedBytes >= totalBytes`.
- `progress` (`float64`): `0.0` to `1.0`, computed as `downloadedBytes / totalBytes` over **selected** files (`0.0` if `totalBytes == 0`).
- `totalBytes` (`int64`): Sum of `length` for all files where `selected == true`.
- `downloadedBytes` (`int64`): Sum of `completedBytes` for all files where `selected == true`.
- `downloadSpeed` (`int64`): Current download rate in bytes/second (computed over 1-second intervals; `0` when paused).
- `uploadSpeed` (`int64`): Current upload rate in bytes/second (computed over 1-second intervals; `0` when paused).
- `etaSeconds` (`int64 | null`): Estimated remaining seconds `(totalBytes - downloadedBytes) / downloadSpeed`. `null` when paused, completed, metadata unavailable, or `downloadSpeed <= 0`.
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

### `GET /api/v1/settings`

Returns current engine settings.

- **Response `200 OK`**:
```json
{
  "defaultSavePath": "/Users/alice/Downloads",
  "listenPort": 54321
}
```

### `PATCH /api/v1/settings`

Updates engine settings (e.g. default destination folder for future torrents). Persists to `state.json`.

- **Request Body**:
```json
{
  "defaultSavePath": "/Users/alice/Downloads/Torrents"
}
```
- **Response `200 OK`**:
```json
{
  "defaultSavePath": "/Users/alice/Downloads/Torrents",
  "listenPort": 54321
}
```
- **Errors**: `400 bad_request` if `defaultSavePath` is empty or cannot be created/resolved as a directory.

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
  "paused": false
}
```
  - `uri` (`string`, required): Must be a valid `magnet:` URI.
  - `savePath` (`string`, optional): Defaults to `settings.defaultSavePath`.
  - `paused` (`bool`, optional): Defaults to `false`.
- **Response `201 Created`**: `<Torrent>`
- **Errors**: `400 bad_request` if `uri` is missing or invalid.

### `POST /api/v1/torrents/file`

Adds a torrent from an uploaded `.torrent` file via `multipart/form-data`.

- **Form Fields**:
  - `file` (required): Binary `.torrent` file (max 16 MiB).
  - `savePath` (optional string): Defaults to `settings.defaultSavePath`.
  - `paused` (optional string `"true"` / `"false"`): Defaults to `"false"`.
- **Response `201 Created`**: `<Torrent>`
- **Errors**: `400 bad_request` if `file` is missing, exceeds size limit, or is not valid bencoded metainfo.

### `POST /api/v1/torrents/{infoHash}/pause`

Pauses downloading and uploading for the specified torrent and persists paused state.

- **Response `200 OK`**: `<Torrent>`
- **Errors**: `404 not_found` if `infoHash` is unknown.

### `POST /api/v1/torrents/{infoHash}/resume`

Resumes downloading/uploading for the specified torrent, re-applying file priorities for selected files, and persists state.

- **Response `200 OK`**: `<Torrent>`
- **Errors**: `404 not_found` if `infoHash` is unknown.

### `PUT /api/v1/torrents/{infoHash}/files`

Updates file selection inside a torrent (sets `PiecePriorityNormal` for selected files and `PiecePriorityNone` for unselected files when unpaused).

- **Request Body**:
```json
{
  "files": [
    { "index": 0, "selected": true },
    { "index": 1, "selected": false }
  ]
}
```
- **Response `200 OK`**: `<Torrent>`
- **Errors**:
  - `404 not_found` if `infoHash` is unknown.
  - `400 bad_request` if metadata is not yet available or any file `index` is out of bounds.

### `DELETE /api/v1/torrents/{infoHash}?deleteFiles=false`

Removes a torrent from the engine and persistent queue.

- **Query Parameters**:
  - `deleteFiles` (`bool`, optional, default `false`): When `true`, deletes the torrent's downloaded data inside `savePath` (never deleting `savePath` itself; validated to be strictly inside `savePath`).
- **Response `200 OK`**:
```json
{
  "deleted": true,
  "infoHash": "0123456789abcdef0123456789abcdef01234567",
  "deletedFiles": false
}
```
- **Errors**: `404 not_found` if `infoHash` is unknown.

---

## 5. Real-Time Stream (SSE)

### `GET /api/v1/events?mode=full|lifecycle`

Server-Sent Events stream with demand-driven emission:

- **Query Parameters**:
  - `mode` (`string`, optional, default `"full"`):
    - `"full"`: Used while the app window is open. Sends an initial `snapshot` immediately on connect, emits `snapshot` whenever queue state changes, and runs the 1-second `snapshot` ticker **only while at least one torrent is active** (`downloading`, `metadata`, or `seeding` with `activePeers > 0`). With no active torrents, no periodic ticks occur.
    - `"lifecycle"`: Used when the window is closed and at least one torrent is downloading. Sends zero periodic snapshots; emits `event: completed` only when a torrent transitions to `isCompleted == true`.
  - Invalid `mode` values return `400 bad_request`.

- **Response Headers**:
  - `Content-Type: text/event-stream`
  - `Cache-Control: no-cache`
  - `Connection: keep-alive`
- **Event Formats**:

```
event: snapshot
data: {"timestamp":"2026-12-04T22:31:00Z","totalDownloadSpeed":12582912,"totalUploadSpeed":524288,"torrents":[...]}

```

```
event: completed
data: {"infoHash":"0123456789abcdef0123456789abcdef01234567","name":"ubuntu-24.04.1-desktop-amd64.iso"}

```

### `SnapshotEvent` Payload

- `timestamp` (`string`): RFC 3339 UTC timestamp.
- `totalDownloadSpeed` (`int64`): Sum of `downloadSpeed` across all torrents (bytes/sec).
- `totalUploadSpeed` (`int64`): Sum of `uploadSpeed` across all torrents (bytes/sec).
- `torrents` (`Torrent[]`): Current snapshot of all torrents.

### `CompletedEvent` Payload

- `infoHash` (`string`): Lowercase 40-char hex infohash.
- `name` (`string`): Torrent display name.

---

## 6. Disk Persistence (`<data-dir>/state.json`)

The engine persists queue state atomically (`state.json.tmp` -> `state.json`) whenever torrents are added, paused, resumed, removed, updated (file selection or metadata resolved), or settings change, coalesced with a 300 ms debounce timer and flushed synchronously on shutdown.

```json
{
  "defaultSavePath": "/Users/alice/Downloads",
  "listenPort": 54321,
  "torrents": [
    {
      "infoHash": "0123456789abcdef0123456789abcdef01234567",
      "name": "ubuntu-24.04.1-desktop-amd64.iso",
      "magnetUri": "magnet:?xt=urn:btih:...",
      "hasTorrentFile": true,
      "savePath": "/Users/alice/Downloads",
      "paused": false,
      "addedAt": "2026-12-04T22:30:00Z",
      "selectedFiles": {
        "0": true
      }
    }
  ]
}
```

When `hasTorrentFile` is `true` (either uploaded as `.torrent` or resolved from a magnet link), the raw metainfo is cached at `<data-dir>/torrents/<infoHash>.torrent` so restarts restore immediately without waiting for DHT/peer metadata lookup.
