package model

import (
	"encoding/json"
	"errors"
	"time"
)

// EngineVersion is reported by GET /api/v1/health.
const EngineVersion = "1.0.0"

const (
	DefaultLightDownloadLimit int64 = 1_000_000
	DefaultLightUploadLimit   int64 = 200_000
)

// TorrentStatus enumerates the API status values defined in SPEC.md.
type TorrentStatus string

const (
	StatusAwaitingSelection TorrentStatus = "awaiting_selection"
	StatusMoving            TorrentStatus = "moving"
	StatusMetadata          TorrentStatus = "metadata"
	StatusDownloading       TorrentStatus = "downloading"
	StatusSeeding           TorrentStatus = "seeding"
	StatusPaused            TorrentStatus = "paused"
	StatusVerifying         TorrentStatus = "verifying"
	StatusError             TorrentStatus = "error"
)

// TorrentErrorCode enumerates stable machine-readable torrent error codes.
type TorrentErrorCode string

const (
	TorrentErrorMissingFolder TorrentErrorCode = "missing_folder"
	TorrentErrorVolumeOffline TorrentErrorCode = "volume_offline"
	TorrentErrorDiskFull      TorrentErrorCode = "disk_full"
	TorrentErrorOther         TorrentErrorCode = "other"
)

// TorrentError describes an actionable storage or runtime error for a torrent.
type TorrentError struct {
	Code    TorrentErrorCode `json:"code"`
	Message string           `json:"message"`
	Path    string           `json:"path,omitempty"`
}

// FilePriority enumerates per-file download priority values.
type FilePriority string

const (
	FilePriorityNormal FilePriority = "normal"
	FilePriorityHigh   FilePriority = "high"
)

// TorrentFile represents a single file entry inside a torrent.
type TorrentFile struct {
	Index          int          `json:"index"`
	Path           string       `json:"path"`
	Length         int64        `json:"length"`
	CompletedBytes int64        `json:"completedBytes"`
	Progress       float64      `json:"progress"`
	Selected       bool         `json:"selected"`
	Priority       FilePriority `json:"priority"`
}

// Torrent is the public REST & SSE representation of a torrent.
type Torrent struct {
	AwaitingSelection bool          `json:"awaitingSelection"`
	Sequential        bool          `json:"sequential"`
	DownloadPath      string        `json:"downloadPath"`
	LastKnownPath     string        `json:"lastKnownPath"`
	InfoHash          string        `json:"infoHash"`
	Name              string        `json:"name"`
	Status            TorrentStatus `json:"status"`
	Error             *TorrentError `json:"error"`
	IsCompleted       bool          `json:"isCompleted"`
	Progress          float64       `json:"progress"`
	TotalBytes        int64         `json:"totalBytes"`
	DownloadedBytes   int64         `json:"downloadedBytes"`
	ReceivedBytes     int64         `json:"receivedBytes"`
	SentBytes         int64         `json:"sentBytes"`
	Ratio             float64       `json:"ratio"`
	Returned          bool          `json:"returned"`
	ReturnedAt        *string       `json:"returnedAt"`
	DownloadSpeed     int64         `json:"downloadSpeed"`
	UploadSpeed       int64         `json:"uploadSpeed"`
	ETASeconds        *int64        `json:"etaSeconds"`
	ActivePeers       int           `json:"activePeers"`
	TotalPeers        int           `json:"totalPeers"`
	SavePath          string        `json:"savePath"`
	AddedAt           string        `json:"addedAt"`
	HasMetadata       bool          `json:"hasMetadata"`
	Files             []TorrentFile `json:"files"`
}

// SpeedSample represents a 1-second aggregate transfer speed sample.
type SpeedSample struct {
	Timestamp     string `json:"timestamp"`
	DownloadSpeed int64  `json:"downloadSpeed"`
	UploadSpeed   int64  `json:"uploadSpeed"`
}

// SpeedHistoryResponse is returned by GET /api/v1/speed-history.
type SpeedHistoryResponse struct {
	Samples []SpeedSample `json:"samples"`
}

// SnapshotEvent is emitted over SSE (/api/v1/events?mode=full) on connect,
// on state changes, and every 1 second while active.
type SnapshotEvent struct {
	Timestamp             string       `json:"timestamp"`
	TotalDownloadSpeed    int64        `json:"totalDownloadSpeed"`
	TotalUploadSpeed      int64        `json:"totalUploadSpeed"`
	LifetimeReceivedBytes int64        `json:"lifetimeReceivedBytes"`
	LifetimeSentBytes     int64        `json:"lifetimeSentBytes"`
	LatestSpeedSample     *SpeedSample `json:"latestSpeedSample"`
	Torrents              []Torrent    `json:"torrents"`
}

// StatsResponse is returned by GET /api/v1/stats.
type StatsResponse struct {
	LifetimeReceivedBytes int64 `json:"lifetimeReceivedBytes"`
	LifetimeSentBytes     int64 `json:"lifetimeSentBytes"`
}

// CompletedEvent is emitted over SSE (/api/v1/events?mode=lifecycle) when a
// torrent finishes downloading.
type CompletedEvent struct {
	InfoHash string `json:"infoHash"`
	Name     string `json:"name"`
}

// TotalsEvent is emitted over SSE mode=totals when the summed speeds change.
type TotalsEvent struct {
	TotalDownloadSpeed int64 `json:"totalDownloadSpeed"`
	TotalUploadSpeed   int64 `json:"totalUploadSpeed"`
}

// ReturnedEvent is emitted over SSE in both modes when a torrent reaches ratio 1.0.
type ReturnedEvent struct {
	InfoHash string `json:"infoHash"`
	Name     string `json:"name"`
}

// SSEEvent represents a named Server-Sent Event payload.
type SSEEvent struct {
	Name string
	Data any
}

// HealthResponse is returned by GET /api/v1/health.
type HealthResponse struct {
	Status  string `json:"status"`
	Version string `json:"version"`
}

// Settings is returned by GET/PATCH /api/v1/settings.
type Settings struct {
	UseIncompletePath  bool   `json:"useIncompletePath"`
	IncompletePath     string `json:"incompletePath"`
	DefaultSavePath    string `json:"defaultSavePath"`
	ListenPort         int    `json:"listenPort"`
	DownloadLimit      int64  `json:"downloadLimit"`
	UploadLimit        int64  `json:"uploadLimit"`
	LightMode          bool   `json:"lightMode"`
	LightDownloadLimit int64  `json:"lightDownloadLimit"`
	LightUploadLimit   int64  `json:"lightUploadLimit"`
}

// PatchSettingsRequest is the body for PATCH /api/v1/settings.
type PatchSettingsRequest struct {
	UseIncompletePath  *bool   `json:"useIncompletePath,omitempty"`
	IncompletePath     *string `json:"incompletePath,omitempty"`
	DefaultSavePath    *string `json:"defaultSavePath,omitempty"`
	DownloadLimit      *int64  `json:"downloadLimit,omitempty"`
	UploadLimit        *int64  `json:"uploadLimit,omitempty"`
	LightMode          *bool   `json:"lightMode,omitempty"`
	LightDownloadLimit *int64  `json:"lightDownloadLimit,omitempty"`
	LightUploadLimit   *int64  `json:"lightUploadLimit,omitempty"`
}

// TorrentsListResponse is returned by GET /api/v1/torrents.
type TorrentsListResponse struct {
	Torrents []Torrent `json:"torrents"`
}

// AddMagnetRequest is the body for POST /api/v1/torrents/magnet.
type AddMagnetRequest struct {
	AwaitSelection bool   `json:"awaitSelection,omitempty"`
	Sequential     bool   `json:"sequential,omitempty"`
	URI            string `json:"uri"`
	SavePath       string `json:"savePath,omitempty"`
	Paused         bool   `json:"paused,omitempty"`
}

// FileSelectionUpdate specifies selection state and/or priority for one file index.
type FileSelectionUpdate struct {
	Index    *int          `json:"index"`
	Selected *bool         `json:"selected,omitempty"`
	Priority *FilePriority `json:"priority,omitempty"`
}

// FileIndex returns a pointer for FileSelectionUpdate.Index.
func FileIndex(i int) *int { return &i }

// UpdateFilesRequest is the body for PUT /api/v1/torrents/{infoHash}/files.
type UpdateFilesRequest struct {
	Files      []FileSelectionUpdate `json:"files"`
	SavePath   *string               `json:"savePath,omitempty"`
	Sequential *bool                 `json:"sequential,omitempty"`
	Order      FileOrder             `json:"order,omitzero"`
	// SelectAll, só durante a espera pela escolha: baixa todos os arquivos. Antes
	// dos metadados, o pedido fica gravado e vale quando eles chegarem ("Baixar tudo").
	SelectAll bool `json:"selectAll,omitempty"`
}

// FileOrder distingue uma ordem omitida de uma lista vazia que apaga a ordem.
type FileOrder []int

func (o *FileOrder) UnmarshalJSON(data []byte) error {
	var indices []*int
	if err := json.Unmarshal(data, &indices); err != nil {
		return err
	}
	if indices == nil {
		return errors.New("order precisa ser uma lista de índices")
	}
	order := make(FileOrder, len(indices))
	for i, index := range indices {
		if index == nil {
			return errors.New("order não aceita índices nulos")
		}
		order[i] = *index
	}
	*o = order
	return nil
}

// DeleteTorrentResponse is returned by DELETE /api/v1/torrents/{infoHash}.
type DeleteTorrentResponse struct {
	Deleted  bool   `json:"deleted"`
	InfoHash string `json:"infoHash"`
	// TrashFiles são os arquivos do torrent que o motor conferiu, para o app
	// mandar para a Lixeira. O motor não apaga nada.
	TrashFiles []string `json:"trashFiles,omitempty"`
	// TrashDirs são as pastas da árvore do torrent, da mais funda para a mais
	// rasa, que o app tira depois se ficarem vazias ou só com o .DS_Store.
	TrashDirs []string `json:"trashDirs,omitempty"`
	// FilesError explica quando o torrent saiu da lista mas nem todos os
	// arquivos puderam ser conferidos.
	FilesError string `json:"filesError,omitempty"`
}

// ErrorResponse is the standard error payload defined in SPEC.md.
type ErrorResponse struct {
	Error   string `json:"error"`
	Message string `json:"message"`
}

// PersistedTorrent holds durable queue state saved in <data-dir>/state.json.
type PersistedTorrent struct {
	PrivateDirectory  *DiskIdentity        `json:"privateDirectory,omitempty"`
	WaitingDirectory  *DiskIdentity        `json:"waitingDirectory,omitempty"`
	VerifyLocation    bool                 `json:"verifyLocation,omitempty"`
	AwaitingSelection bool                 `json:"awaitingSelection"`
	Sequential        bool                 `json:"sequential"`
	Order             []int                `json:"order,omitempty"`
	DownloadPath      string               `json:"downloadPath"`
	Move              *MovePlan            `json:"move,omitempty"`
	ErrorPath         string               `json:"errorPath,omitempty"`
	InfoHash          string               `json:"infoHash"`
	Name              string               `json:"name"`
	MagnetURI         string               `json:"magnetUri,omitempty"`
	HasTorrentFile    bool                 `json:"hasTorrentFile"`
	SavePath          string               `json:"savePath"`
	Paused            bool                 `json:"paused"`
	AddedAt           time.Time            `json:"addedAt"`
	SelectedFiles     map[int]bool         `json:"selectedFiles,omitempty"`
	FilePriorities    map[int]FilePriority `json:"filePriorities,omitempty"`
	ReceivedBytes     int64                `json:"receivedBytes,omitempty"`
	SentBytes         int64                `json:"sentBytes,omitempty"`
	Returned          bool                 `json:"returned,omitempty"`
	ReturnedAt        *time.Time           `json:"returnedAt,omitempty"`
}

// PersistedState is the root JSON schema for <data-dir>/state.json.
type PersistedState struct {
	UseIncompletePath     *bool              `json:"useIncompletePath,omitempty"`
	IncompletePath        string             `json:"incompletePath"`
	DefaultSavePath       string             `json:"defaultSavePath"`
	ListenPort            int                `json:"listenPort,omitempty"`
	DownloadLimit         int64              `json:"downloadLimit,omitempty"`
	UploadLimit           int64              `json:"uploadLimit,omitempty"`
	LightMode             bool               `json:"lightMode,omitempty"`
	LightDownloadLimit    *int64             `json:"lightDownloadLimit,omitempty"`
	LightUploadLimit      *int64             `json:"lightUploadLimit,omitempty"`
	ArchivedReceivedBytes int64              `json:"archivedReceivedBytes,omitempty"`
	ArchivedSentBytes     int64              `json:"archivedSentBytes,omitempty"`
	Torrents              []PersistedTorrent `json:"torrents"`
}

// MovePlan guarda as identidades antes de publicar qualquer arquivo no destino.
type MovePlan struct {
	Files []MoveFile `json:"files"`
}
type MoveFile struct {
	Index    int           `json:"index"`
	Part     bool          `json:"part,omitempty"`
	Size     int64         `json:"size"`
	Source   DiskIdentity  `json:"source"`
	TempName string        `json:"tempName,omitempty"`
	Copy     *DiskIdentity `json:"copy,omitempty"`
}
type DiskIdentity struct {
	Device uint64 `json:"device"`
	Inode  uint64 `json:"inode"`
}
