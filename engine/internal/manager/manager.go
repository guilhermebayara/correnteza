package manager

import (
	"bytes"
	"context"
	cryptorand "crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math/rand/v2"
	"net"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/anacrolix/torrent"
	"github.com/anacrolix/torrent/metainfo"
	"github.com/anacrolix/torrent/storage"
	infohash_v2 "github.com/anacrolix/torrent/types/infohash-v2"
	"golang.org/x/time/rate"

	"correnteza/engine/internal/model"
)

var (
	ErrConflict       = errors.New("a operação não está disponível no estado atual do torrent")
	ErrNotFound       = errors.New("torrent not found")
	ErrBadRequest     = errors.New("bad request")
	ErrNoMetadata     = errors.New("torrent metadata not yet available")
	ErrInvalidIndices = errors.New("invalid file index")
	// ErrFilesUnreachable recusa apagar com os arquivos quando o disco ou a
	// pasta de destino não responde: o torrent fica na lista e nada some calado.
	ErrFilesUnreachable = errors.New("torrent files unreachable")
)

// FilesUnreachableError carrega a explicação mostrada ao usuário.
type FilesUnreachableError struct {
	Message string
}

func (e *FilesUnreachableError) Error() string { return e.Message }

func (e *FilesUnreachableError) Unwrap() error { return ErrFilesUnreachable }

const (
	stateSaveDebounce    = 300 * time.Millisecond
	counterFlushInterval = 5 * time.Minute
	minFixedListenPort   = 49152
	maxFixedListenPort   = 65535
	minTransferRate      = 64_000
	maxTransferRate      = 1_000_000_000
	// A biblioteca limita a leitura ao burst. O decodificador de peers usa
	// um buffer de 128 KiB, e web seeds usam o mesmo limitador.
	downloadRateBurst = 128 << 10
	// O escritor reserva o bloco inteiro. Use o mesmo teto na alocação de
	// pedidos por conexão, inclusive quando o limite de velocidade for zero.
	uploadRateBurst          = 256 << 10
	speedHistoryCapacity     = 600
	defaultIdleZeroThreshold = 60
)

// nonClosingPieceCompletion prevents per-torrent storage instances from closing
// the shared BoltDB piece-completion database when a single torrent is dropped.
type nonClosingPieceCompletion struct {
	storage.PieceCompletion
}

func (nonClosingPieceCompletion) Close() error { return nil }

type entry struct {
	privateDirectory  *model.DiskIdentity
	waitingDirectory  *model.DiskIdentity
	t                 *torrent.Torrent
	infoHash          string
	name              string
	magnetURI         string
	hasTorrent        bool
	savePath          string
	downloadPath      string
	awaitingSelection bool
	sequential        bool
	fileOrder         []int
	sequence          *downloadSequence
	moving            bool
	moveSourceOpened  bool
	move              *model.MovePlan
	metadataReady     bool
	deferredStorage   bool
	verifyLocation    bool
	paused            bool
	wasCompleted      bool
	cancelWatch       context.CancelFunc
	addedAt           time.Time
	selectedFiles     map[int]bool
	filePriorities    map[int]model.FilePriority
	selectedBytes     int64
	selectedFileCount int
	selectedProgress  *selectedProgress

	baseReceivedBytes int64
	baseSentBytes     int64
	returned          bool
	returnedAt        *time.Time

	err            *model.TorrentError
	verifying      bool
	verifyProgress float64
	cancelVerify   context.CancelFunc
	verifyDone     chan struct{}
	storageRef     *managedStorage

	lastReadBytes    int64
	lastWrittenBytes int64
	lastSampleAt     time.Time
	downloadSpeed    int64
	uploadSpeed      int64

	cancelWait context.CancelFunc
}

// Options configures optional Manager behavior at startup.
type Options struct {
	newClient            func(*torrent.ClientConfig) (*torrent.Client, error)
	DefaultSavePath      string
	UseIncompletePath    *bool
	ListenPort           int
	PersistListenPort    bool
	TickerInterval       time.Duration
	CounterFlushInterval time.Duration
	IdleZeroThreshold    int
	VolumesRoot          string
	WrapStorage          func(storage.ClientImplCloser) storage.ClientImplCloser
}

// Manager coordinates the anacrolix/torrent client, persistent state, speed
// sampling, and demand-driven SSE broadcasting.
type Manager struct {
	moveIO            moveIO
	mu                sync.Mutex
	client            *torrent.Client
	pieceCompletion   storage.PieceCompletion
	dataDir           string
	torrentsDir       string
	statePath         string
	defaultSavePath   string
	useIncompletePath bool
	incompletePath    string
	restoring         bool
	saveAfterRestore  bool
	volumesRoot       string
	protectedRoots    []string
	wrapStorage       func(storage.ClientImplCloser) storage.ClientImplCloser
	persistListenPort bool
	listenPort        int
	logger            *log.Logger

	downloadLimit      int64
	uploadLimit        int64
	downloadLimiter    *rate.Limiter
	uploadLimiter      *rate.Limiter
	lightMode          bool
	lightDownloadLimit int64
	lightUploadLimit   int64

	// queueMu serializes add/remove/close across library calls without holding mu during Drop.
	queueMu         sync.Mutex
	entries         map[string]*entry
	pendingRemovals map[string]model.PersistedTorrent
	// removalOpened guarda, para a remoção pendente, se o storage do item
	// tinha aberto antes de o cliente soltar o torrent.
	removalOpened map[string]bool

	archivedReceivedBytes int64
	archivedSentBytes     int64

	saveTimer              *time.Timer
	counterSaveTimer       *time.Timer
	counterFlushInterval   time.Duration
	lastCounterSaveAt      time.Time
	lastSavedTotalTransfer int64

	tickerCancel         context.CancelFunc
	tickerStopping       bool
	tickerInterval       time.Duration
	idleZeroThreshold    int
	consecutiveZeroTicks int
	samplerIdlePaused    bool
	activityArmed        atomic.Bool
	activeTickers        atomic.Int32
	maxConcurrentTickers atomic.Int32
	activeWatchers       atomic.Int32

	speedHistory      [speedHistoryCapacity]model.SpeedSample
	speedHistoryStart int
	speedHistoryCount int

	sseMu                sync.Mutex
	fullSubscribers      map[*sseSubscriber]struct{}
	lifecycleSubscribers map[*sseSubscriber]struct{}
	totalsSubscribers    map[*sseSubscriber]struct{}
	// lastTotals guarda o último par enviado em mode=totals, para só avisar quando muda.
	lastTotals model.TotalsEvent
	sseStopped bool

	closeMu sync.RWMutex
	closed  bool
	ctx     context.Context
	cancel  context.CancelFunc
	wg      sync.WaitGroup
}

// New initializes the torrent manager with default options.
func New(dataDir string, logger *log.Logger) (*Manager, error) {
	return NewWithOptions(dataDir, Options{}, logger)
}

// NewWithOptions initializes the torrent manager with explicit startup options.
func NewWithOptions(dataDir string, opts Options, logger *log.Logger) (*Manager, error) {
	if logger == nil {
		logger = log.New(os.Stderr, "[manager] ", log.LstdFlags)
	}
	absDataDir, err := filepath.Abs(dataDir)
	if err != nil {
		return nil, fmt.Errorf("resolve data-dir: %w", err)
	}
	torrentsDir := filepath.Join(absDataDir, "torrents")
	if err := os.MkdirAll(torrentsDir, 0o700); err != nil {
		return nil, fmt.Errorf("create data directories: %w", err)
	}
	// A fila e o cache guardam URLs de tracker que podem ser privadas: só o
	// dono lê, inclusive numa pasta que já existia com permissão ampla.
	for _, dir := range []string{absDataDir, torrentsDir} {
		if err := os.Chmod(dir, 0o700); err != nil {
			return nil, fmt.Errorf("restrict data directories: %w", err)
		}
	}
	// A pasta já fica só do dono; uma falha aqui não impede abrir a fila, mas
	// fica no log para não passar calada.
	if err := os.Chmod(filepath.Join(absDataDir, "state.json"), 0o600); err != nil && !errors.Is(err, os.ErrNotExist) {
		logger.Printf("warning: não deu para restringir o state.json: %v", err)
	}

	pc, err := storage.NewDefaultPieceCompletionForDir(absDataDir)
	if err != nil {
		return nil, fmt.Errorf("open piece completion db: %w", err)
	}

	volumesRoot := opts.VolumesRoot
	if strings.TrimSpace(volumesRoot) == "" {
		volumesRoot = "/Volumes"
	}
	volumesRoot = filepath.Clean(volumesRoot)
	protected := protectedRoots(absDataDir)
	defaultSave := resolveInitialSavePath(absDataDir, opts.DefaultSavePath, volumesRoot, protected)
	statePath := filepath.Join(absDataDir, "state.json")

	downloadLimiter := rate.NewLimiter(rate.Inf, downloadRateBurst)
	uploadLimiter := rate.NewLimiter(rate.Inf, uploadRateBurst)
	client, persistedPort, needsSavePort, err := openTorrentClient(absDataDir, defaultSave, statePath, opts, pc, downloadLimiter, uploadLimiter, logger)
	if err != nil {
		_ = pc.Close()
		return nil, fmt.Errorf("start torrent client: %w", err)
	}

	interval := opts.TickerInterval
	if interval <= 0 {
		interval = 1 * time.Second
	}
	flushInterval := opts.CounterFlushInterval
	if flushInterval <= 0 {
		flushInterval = counterFlushInterval
	}
	idleZeroThreshold := opts.IdleZeroThreshold
	if idleZeroThreshold <= 0 {
		idleZeroThreshold = defaultIdleZeroThreshold
	}

	ctx, cancel := context.WithCancel(context.Background())
	m := &Manager{
		moveIO:               moveIO{device: directoryDevice, copy: io.Copy},
		client:               client,
		downloadLimiter:      downloadLimiter,
		uploadLimiter:        uploadLimiter,
		pieceCompletion:      pc,
		dataDir:              absDataDir,
		torrentsDir:          torrentsDir,
		statePath:            statePath,
		defaultSavePath:      defaultSave,
		incompletePath:       filepath.Join(defaultSave, "Maré incompletos"),
		useIncompletePath:    opts.UseIncompletePath == nil || *opts.UseIncompletePath,
		restoring:            true,
		volumesRoot:          volumesRoot,
		protectedRoots:       protected,
		wrapStorage:          opts.WrapStorage,
		persistListenPort:    opts.PersistListenPort && opts.ListenPort == 0,
		listenPort:           persistedPort,
		logger:               logger,
		lightDownloadLimit:   model.DefaultLightDownloadLimit,
		lightUploadLimit:     model.DefaultLightUploadLimit,
		entries:              make(map[string]*entry),
		pendingRemovals:      make(map[string]model.PersistedTorrent),
		removalOpened:        make(map[string]bool),
		counterFlushInterval: flushInterval,
		lastCounterSaveAt:    time.Now(),
		tickerInterval:       interval,
		idleZeroThreshold:    idleZeroThreshold,
		fullSubscribers:      make(map[*sseSubscriber]struct{}),
		lifecycleSubscribers: make(map[*sseSubscriber]struct{}),
		totalsSubscribers:    make(map[*sseSubscriber]struct{}),
		ctx:                  ctx,
		cancel:               cancel,
	}

	if err := m.loadState(); err != nil {
		logger.Printf("warning: failed to load persisted state: %v", err)
	}

	m.mu.Lock()
	m.restoring = false
	if m.saveAfterRestore {
		m.scheduleSaveLocked()
	}
	for _, e := range m.entries {
		if e.move != nil && e.err == nil && e.metadataReady {
			m.startMoveLocked(e)
		}
	}
	m.syncTickerLocked()
	m.mu.Unlock()

	if m.persistListenPort && needsSavePort {
		m.mu.Lock()
		if err := m.saveStateLocked(); err != nil {
			logger.Printf("warning: failed persisting listen port %d: %v", m.listenPort, err)
		}
		m.mu.Unlock()
	}

	return m, nil
}

func openTorrentClient(
	absDataDir string,
	defaultSave string,
	statePath string,
	opts Options,
	pc storage.PieceCompletion,
	downloadLimiter, uploadLimiter *rate.Limiter,
	logger *log.Logger,
) (*torrent.Client, int, bool, error) {
	newConfig := func(port int) *torrent.ClientConfig {
		cfg := torrent.NewDefaultClientConfig()
		cfg.DataDir = absDataDir
		cfg.ListenPort = port
		cfg.NoDefaultPortForwarding = false
		cfg.DefaultStorage = storage.NewFileOpts(storage.NewFileClientOpts{
			ClientBaseDir:   defaultSave,
			PieceCompletion: nonClosingPieceCompletion{pc},
		})
		cfg.Seed = true
		cfg.DownloadRateLimiter = downloadLimiter
		cfg.UploadRateLimiter = uploadLimiter
		cfg.MaxAllocPeerRequestDataPerConn = uploadLimiter.Burst()
		return cfg
	}

	newClient := opts.newClient
	if newClient == nil {
		newClient = torrent.NewClient
	}
	if !opts.PersistListenPort || opts.ListenPort != 0 {
		client, err := newClient(newConfig(opts.ListenPort))
		if err != nil {
			return nil, 0, false, err
		}
		return client, 0, false, nil
	}

	savedPort := readSavedListenPort(statePath)
	if savedPort >= minFixedListenPort && savedPort <= maxFixedListenPort {
		client, err := newClient(newConfig(savedPort))
		if err == nil {
			return client, savedPort, false, nil
		}
		logger.Printf("warning: saved BitTorrent listen port %d unavailable (%v); selecting a new free port", savedPort, err)
	}

	var lastErr error
	for range 16 {
		port, err := pickFreeHighPort()
		if err != nil {
			lastErr = err
			continue
		}
		client, err := newClient(newConfig(port))
		if err != nil {
			lastErr = err
			continue
		}
		return client, client.LocalPort(), true, nil
	}
	return nil, 0, false, fmt.Errorf("select free listen port in [%d, %d]: %w", minFixedListenPort, maxFixedListenPort, lastErr)
}

func readSavedListenPort(statePath string) int {
	raw, err := os.ReadFile(statePath)
	if err != nil {
		return 0
	}
	var state model.PersistedState
	if err := json.Unmarshal(raw, &state); err != nil {
		return 0
	}
	return state.ListenPort
}

func pickFreeHighPort() (int, error) {
	span := maxFixedListenPort - minFixedListenPort + 1
	start := rand.IntN(span)
	for offset := range 128 {
		port := minFixedListenPort + ((start + offset) % span)
		addr := fmt.Sprintf(":%d", port)
		ln, err := net.Listen("tcp", addr)
		if err != nil {
			continue
		}
		_ = ln.Close()
		pc, err := net.ListenPacket("udp", addr)
		if err != nil {
			continue
		}
		_ = pc.Close()
		return port, nil
	}
	return 0, fmt.Errorf("no free TCP/UDP port found in [%d, %d]", minFixedListenPort, maxFixedListenPort)
}

// LocalPort returns the TCP/UDP port the BitTorrent client is listening on.
func (m *Manager) LocalPort() int {
	return m.client.LocalPort()
}

func resolveInitialSavePath(dataDir, requested, volumesRoot string, protected []string) string {
	if strings.TrimSpace(requested) != "" {
		if cleaned, err := validateAndEnsureDir(requested, volumesRoot, protected); err == nil {
			return cleaned
		}
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		downloads := filepath.Join(home, "Downloads")
		if err := os.MkdirAll(downloads, 0o755); err == nil {
			return downloads
		}
	}
	fallback := filepath.Join(dataDir, "downloads")
	_ = os.MkdirAll(fallback, 0o755)
	return fallback
}

func (m *Manager) storageFor(infoHash, savePath, finalPath string) *managedStorage {
	base := storage.NewFileOpts(storage.NewFileClientOpts{
		ClientBaseDir:   savePath,
		PieceCompletion: nonClosingPieceCompletion{m.pieceCompletion},
	})
	var inner storage.ClientImplCloser = base
	if m.wrapStorage != nil {
		inner = m.wrapStorage(base)
	}
	volumesRoot := m.volumesRoot
	protected := m.protectedRoots
	s := &managedStorage{
		inner:      inner,
		infoHash:   infoHash,
		onActivity: m.onStorageActivity,
		// A biblioteca cria pastas e arquivos vazios ao abrir. Com o destino
		// fora do ar, isso gravaria no disco interno sob o caminho do volume.
		// Com os metadados, confere também se algum arquivo do torrent cairia
		// dentro de uma pasta do próprio Maré (destino acima dela).
		precheck: func(info *metainfo.Info, openHash metainfo.Hash) error {
			if finalPath != savePath {
				if err := checkStoragePaths(volumesRoot, protected, finalPath, info, openHash.HexString()); err != nil {
					return err
				}
			}
			return checkStoragePaths(volumesRoot, protected, savePath, info, openHash.HexString())
		},
	}
	s.onIOErr = func(_ string, readErr error) {
		if verification := s.verification.Load(); verification != nil {
			if !errors.Is(readErr, os.ErrNotExist) && !errors.Is(readErr, io.ErrUnexpectedEOF) {
				verification.err.CompareAndSwap(nil, &readErr)
			}
			return
		}
		if pathErr := checkSavePath(m.volumesRoot, savePath); pathErr != nil {
			// Hashing holds storage open until this callback returns. Report asynchronously
			// so a concurrent Drop cannot wait for the manager lock via the callback.
			m.closeMu.RLock()
			if !m.closed {
				m.wg.Add(1)
				go func() {
					defer m.wg.Done()
					m.handleStorageError(s, readErr)
				}()
			}
			m.closeMu.RUnlock()
		}
	}
	return s
}

type verificationReadFault struct {
	err atomic.Pointer[error]
}

type managedStorage struct {
	closeError atomic.Pointer[error]
	inner      storage.ClientImplCloser
	infoHash   string
	onIOErr    func(infoHash string, err error)
	onActivity func()
	precheck   func(*metainfo.Info, metainfo.Hash) error

	mu           sync.Mutex
	torrents     []*managedTorrent
	verification atomic.Pointer[verificationReadFault]
	pieceChanges atomic.Pointer[pieceChanges]
}

func (s *managedStorage) Close() error {
	return s.inner.Close()
}

func (s *managedStorage) OpenTorrent(ctx context.Context, info *metainfo.Info, infoHash metainfo.Hash) (storage.TorrentImpl, error) {
	mt := &managedTorrent{
		openFn: func() (storage.TorrentImpl, error) {
			if s.precheck != nil {
				if err := s.precheck(info, infoHash); err != nil {
					return storage.TorrentImpl{}, err
				}
			}
			return s.inner.OpenTorrent(ctx, info, infoHash)
		},
		infoHash:     s.infoHash,
		onIOErr:      s.onIOErr,
		onActivity:   s.onActivity,
		pieceChanges: &s.pieceChanges,
	}
	if err := mt.tryOpen(); err != nil {
		mt.lastOpenErr = err
	}
	s.mu.Lock()
	s.torrents = append(s.torrents, mt)
	s.mu.Unlock()
	return storage.TorrentImpl{
		Piece: mt.Piece,
		Close: func() error {
			err := mt.Close()
			if err != nil {
				s.closeError.CompareAndSwap(nil, &err)
			}
			return err
		},
		CloseWriters: mt.CloseWriters,
	}, nil
}

// openErr devolve a falha da última tentativa de abrir o armazenamento.
func (s *managedStorage) openErr() error {
	s.mu.Lock()
	list := append([]*managedTorrent(nil), s.torrents...)
	s.mu.Unlock()
	for _, mt := range list {
		mt.mu.Lock()
		err := mt.lastOpenErr
		mt.mu.Unlock()
		if err != nil {
			return err
		}
	}
	return nil
}

func (s *managedStorage) ensureOpen() error {
	s.mu.Lock()
	list := append([]*managedTorrent(nil), s.torrents...)
	s.mu.Unlock()
	for _, mt := range list {
		mt.mu.Lock()
		opened := mt.opened
		mt.mu.Unlock()
		// Já aberto: o destino pode ter mudado durante a pausa (pasta trocada
		// por link, arquivo movido, disco que saiu). Conferir só os nomes não
		// basta, porque o storage aberto guarda arquivos e mapeamentos do
		// inode antigo; então abre de novo, com a conferência, e fecha o
		// anterior. Toda gravação depois de retomar passa pelo que acabou de
		// ser conferido.
		if opened {
			if err := mt.reopen(); err != nil {
				return err
			}
			continue
		}
		if err := mt.tryOpen(); err != nil {
			return err
		}
	}
	return nil
}

type managedTorrent struct {
	pieceChanges *atomic.Pointer[pieceChanges]
	mu           sync.Mutex
	openFn       func() (storage.TorrentImpl, error)
	opened       bool
	inner        storage.TorrentImpl
	lastOpenErr  error
	infoHash     string
	onIOErr      func(infoHash string, err error)
	onActivity   func()
}

func (mt *managedTorrent) tryOpen() error {
	mt.mu.Lock()
	defer mt.mu.Unlock()
	if mt.opened {
		return nil
	}
	ti, err := mt.openFn()
	if err != nil {
		mt.lastOpenErr = err
		return err
	}
	mt.inner = ti
	mt.opened = true
	mt.lastOpenErr = nil
	return nil
}

// reopen troca o storage aberto por um novo, aberto com a conferência, e
// fecha o anterior com os arquivos e mapeamentos dele. Se a conferência
// recusar, o anterior fica (o torrent segue sem gravar, com o erro).
func (mt *managedTorrent) reopen() error {
	mt.mu.Lock()
	ti, err := mt.openFn()
	if err != nil {
		mt.lastOpenErr = err
		mt.mu.Unlock()
		return err
	}
	old := mt.inner
	mt.inner = ti
	mt.opened = true
	mt.lastOpenErr = nil
	mt.mu.Unlock()
	if old.Close != nil {
		return old.Close()
	}
	return nil
}

func (mt *managedTorrent) wrapPiece(p storage.PieceImpl, index int) storage.PieceImpl {
	mp := &managedPiece{
		PieceImpl:    p,
		infoHash:     mt.infoHash,
		onIOErr:      mt.onIOErr,
		onActivity:   mt.onActivity,
		pieceChanges: mt.pieceChanges,
		index:        index,
	}
	if _, ok := p.(io.WriterTo); ok {
		return &managedPieceWriterTo{mp}
	}
	return mp
}

func (mt *managedTorrent) Piece(p metainfo.Piece) storage.PieceImpl {
	mt.mu.Lock()
	opened := mt.opened
	ti := mt.inner
	err := mt.lastOpenErr
	mt.mu.Unlock()
	if !opened || ti.Piece == nil {
		if err == nil {
			err = os.ErrNotExist
		}
		return &unopenedPiece{err: err, infoHash: mt.infoHash, onIOErr: mt.onIOErr}
	}
	return mt.wrapPiece(ti.Piece(p), p.Index())
}

func (mt *managedTorrent) Close() error {
	mt.mu.Lock()
	opened := mt.opened
	ti := mt.inner
	mt.mu.Unlock()
	if opened && ti.Close != nil {
		return ti.Close()
	}
	return nil
}

func (mt *managedTorrent) CloseWriters() error {
	mt.mu.Lock()
	opened := mt.opened
	ti := mt.inner
	mt.mu.Unlock()
	if opened && ti.CloseWriters != nil {
		return ti.CloseWriters()
	}
	return nil
}

type managedPiece struct {
	storage.PieceImpl
	pieceChanges *atomic.Pointer[pieceChanges]
	index        int
	infoHash     string
	onIOErr      func(infoHash string, err error)
	onActivity   func()
}

func (mp *managedPiece) ReadAt(p []byte, off int64) (int, error) {
	if mp.onActivity != nil {
		mp.onActivity()
	}
	n, err := mp.PieceImpl.ReadAt(p, off)
	if err != nil && !errors.Is(err, io.EOF) && mp.onIOErr != nil {
		mp.onIOErr(mp.infoHash, err)
	}
	return n, err
}

func (mp *managedPiece) WriteAt(p []byte, off int64) (int, error) {
	if mp.onActivity != nil {
		mp.onActivity()
	}
	mp.recordChange()
	n, err := mp.PieceImpl.WriteAt(p, off)
	if err != nil {
		err = &pieceWriteError{index: mp.index, cause: err}
	}
	return n, err
}

func (mp *managedPiece) Completion() storage.Completion {
	mp.recordChange()
	return mp.PieceImpl.Completion()
}

func (mp *managedPiece) MarkComplete() error {
	err := mp.PieceImpl.MarkComplete()
	mp.recordChange()
	return err
}

func (mp *managedPiece) MarkNotComplete() error {
	err := mp.PieceImpl.MarkNotComplete()
	mp.recordChange()
	return err
}

func (mp *managedPiece) recordChange() {
	if changes := mp.pieceChanges.Load(); changes != nil {
		changes.add(mp.index)
	}
}

type pieceWriteError struct {
	index int
	cause error
}

func (err *pieceWriteError) Error() string { return err.cause.Error() }
func (err *pieceWriteError) Unwrap() error { return err.cause }

type managedPieceWriterTo struct {
	*managedPiece
}

func (mp *managedPieceWriterTo) WriteTo(w io.Writer) (int64, error) {
	if mp.onActivity != nil {
		mp.onActivity()
	}
	n, err := mp.PieceImpl.(io.WriterTo).WriteTo(w)
	if err != nil && !errors.Is(err, io.EOF) && mp.onIOErr != nil {
		mp.onIOErr(mp.infoHash, err)
	}
	return n, err
}

type unopenedPiece struct {
	err      error
	infoHash string
	onIOErr  func(infoHash string, err error)
}

func (u *unopenedPiece) ReadAt([]byte, int64) (int, error) {
	if u.onIOErr != nil {
		u.onIOErr(u.infoHash, u.err)
	}
	return 0, u.err
}

func (u *unopenedPiece) WriteAt([]byte, int64) (int, error) {
	return 0, u.err
}

func (u *unopenedPiece) MarkComplete() error            { return u.err }
func (u *unopenedPiece) MarkNotComplete() error         { return nil }
func (u *unopenedPiece) Completion() storage.Completion { return storage.Completion{} }

// ActiveTickers returns the number of currently running ticker goroutines.
func (m *Manager) ActiveTickers() int32 {
	return m.activeTickers.Load()
}

// MaxConcurrentTickers returns the peak number of concurrent ticker goroutines observed.
func (m *Manager) MaxConcurrentTickers() int32 {
	return m.maxConcurrentTickers.Load()
}

// ActiveCompletionWatchers returns the number of active piece-completion watcher goroutines.
func (m *Manager) ActiveCompletionWatchers() int32 {
	return m.activeWatchers.Load()
}

// Close flushes pending state, stops background goroutines, and closes the torrent client and DB.
func (m *Manager) Close() error {
	m.queueMu.Lock()
	defer m.queueMu.Unlock()
	m.closeMu.Lock()
	if m.closed {
		m.closeMu.Unlock()
		return nil
	}
	m.closed = true
	m.cancel()
	m.closeMu.Unlock()

	m.mu.Lock()
	if m.tickerCancel != nil {
		m.tickerStopping = true
		m.tickerCancel()
	}
	m.cancelActionSaveLocked()
	m.cancelCounterSaveLocked()
	for _, e := range m.entries {
		if e.cancelWait != nil {
			e.cancelWait()
		}
		if e.cancelWatch != nil {
			e.cancelWatch()
			e.cancelWatch = nil
		}
		if e.cancelVerify != nil {
			e.cancelVerify()
			e.cancelVerify = nil
		}
	}
	if err := m.saveStateLocked(); err != nil {
		m.logger.Printf("warning: failed saving state on close: %v", err)
	}
	m.mu.Unlock()

	m.wg.Wait()
	m.StopSSE()

	m.client.Close()
	return m.pieceCompletion.Close()
}

func (m *Manager) hasFullSubscribers() bool {
	m.sseMu.Lock()
	defer m.sseMu.Unlock()
	return !m.sseStopped && len(m.fullSubscribers) > 0
}

func (m *Manager) hasLifecycleSubscribers() bool {
	m.sseMu.Lock()
	defer m.sseMu.Unlock()
	return !m.sseStopped && len(m.lifecycleSubscribers) > 0
}

func (m *Manager) needsCompletionWatchLocked() bool {
	if m.ctx.Err() != nil {
		return false
	}
	if m.hasLifecycleSubscribers() {
		return true
	}
	return m.hasFullSubscribers() && (m.tickerCancel == nil || m.tickerStopping)
}

func (m *Manager) syncCompletionWatchersLocked() {
	watchForSSE := m.needsCompletionWatchLocked()
	closed := m.ctx.Err() != nil
	for _, e := range m.entries {
		eligible := e.metadataReady && !e.awaitingSelection && !e.moving && !e.verifyLocation &&
			e.selectedFileCount > 0 && !e.paused && e.err == nil && !e.verifying
		if closed || !eligible || e.sequence == nil && (!watchForSSE || e.wasCompleted) {
			if e.cancelWatch != nil {
				e.cancelWatch()
				e.cancelWatch = nil
			}
			continue
		}
		if e.sequence == nil && isEntryCompleted(e) && (e.downloadPath == "" || e.selectedVerified()) {
			m.markCompletedLocked(e)
			continue
		}
		if e.cancelWatch == nil {
			watchCtx, cancelWatch := context.WithCancel(m.ctx)
			e.cancelWatch = cancelWatch
			m.wg.Add(1)
			go m.watchCompletion(watchCtx, e.infoHash, e.t)
		}
	}
}

func (m *Manager) hasTransferWorkLocked() bool {
	if m.ctx.Err() != nil || m.restoring {
		return false
	}
	for _, e := range m.entries {
		if e.verifying && m.hasFullSubscribers() {
			return true
		}
		if e.paused || e.err != nil || e.verifying || e.moving || (e.awaitingSelection && e.metadataReady) {
			continue
		}
		if e.t.Info() == nil {
			return true
		}
		if e.downloadPath != "" && e.selectedFileCount > 0 || e.selectedBytes > 0 && !isEntryCompleted(e) {
			return true
		}
		stats := e.t.Stats()
		if e.selectedBytes > 0 && !m.samplerIdlePaused && stats.ActivePeers > 0 ||
			stats.BytesWrittenData.Int64() > e.lastWrittenBytes {
			return true
		}
		m.activityArmed.Store(true)
	}
	return false
}

// syncTickerLocked starts or stops sampling in response to queue and subscriber changes.
func (m *Manager) syncTickerLocked() {
	if m.hasTransferWorkLocked() {
		if m.tickerCancel == nil {
			m.startSamplerLocked()
		}
	} else if m.tickerCancel != nil && !m.tickerStopping {
		m.tickerStopping = true
		m.tickerCancel()
		for _, e := range m.entries {
			e.downloadSpeed = 0
			e.uploadSpeed = 0
		}
		m.broadcastTotalsLocked(0, 0)
	}
	m.syncCompletionWatchersLocked()
}

func (m *Manager) startSamplerLocked() {
	m.activityArmed.Store(false)
	now := time.Now()
	for _, e := range m.entries {
		if e.lastSampleAt.IsZero() {
			stats := e.t.Stats()
			e.lastReadBytes = stats.BytesReadData.Int64()
			e.lastWrittenBytes = stats.BytesWrittenData.Int64()
			e.lastSampleAt = now
		} else if now.Sub(e.lastSampleAt) > 2*m.tickerInterval {
			// Cap the idle gap so the first tick after wake reflects the new burst.
			e.lastSampleAt = now.Add(-m.tickerInterval)
		}
	}
	tCtx, tCancel := context.WithCancel(m.ctx)
	m.tickerCancel = tCancel
	m.tickerStopping = false
	m.wg.Add(1)
	go m.samplerLoop(tCtx)
}

// Roda sozinho: amostra a cada segundo enquanto há trabalho, mesmo com a janela fechada.
// A espera com metadados e a mudança de pasta não mantêm o timer ligado.
// O anel guarda 600 amostras. Só há snapshots periódicos com inscrição full.
// Em semeadura ociosa, o sampler para após 60 s em 0 B/s e volta na próxima atividade do storage.
func (m *Manager) samplerLoop(ctx context.Context) {
	cur := m.activeTickers.Add(1)
	for {
		prev := m.maxConcurrentTickers.Load()
		if cur <= prev || m.maxConcurrentTickers.CompareAndSwap(prev, cur) {
			break
		}
	}
	defer func() {
		m.activeTickers.Add(-1)
		m.mu.Lock()
		m.tickerCancel = nil
		m.tickerStopping = false
		m.scheduleFinalCounterSaveLocked()
		m.syncTickerLocked()
		m.mu.Unlock()
		m.wg.Done()
	}()

	ticker := time.NewTicker(m.tickerInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			m.mu.Lock()
			if ctx.Err() != nil {
				m.mu.Unlock()
				return
			}
			keepRunning := m.sampleTickLocked(now)
			m.mu.Unlock()
			if !keepRunning {
				return
			}
		}
	}
}

func (m *Manager) onStorageActivity() {
	m.closeMu.RLock()
	defer m.closeMu.RUnlock()
	if m.closed {
		return
	}
	if m.activityArmed.Load() && m.activityArmed.CompareAndSwap(true, false) {
		m.wg.Add(1)
		go func() {
			defer m.wg.Done()
			m.wakeSamplerOnActivity()
		}()
	}
}

func (m *Manager) wakeSamplerOnActivity() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.ctx.Err() != nil {
		return
	}
	m.samplerIdlePaused = false
	m.consecutiveZeroTicks = 0
	if m.tickerCancel == nil {
		m.startSamplerLocked()
	}
	m.syncCompletionWatchersLocked()
}

func (m *Manager) emitSnapshotIfSubscribedLocked() {
	m.syncTickerLocked()
	if !m.hasFullSubscribers() {
		return
	}
	snap := m.buildSnapshotLocked(time.Now().UTC())
	m.broadcastSnapshot(snap)
}

func (m *Manager) sampleTickLocked(now time.Time) bool {
	full := m.hasFullSubscribers()
	var list []model.Torrent
	if full {
		list = make([]model.Torrent, 0, len(m.entries))
	}
	var down, up int64
	rec, sent := m.archivedReceivedBytes, m.archivedSentBytes
	for _, pending := range m.pendingRemovals {
		rec += pending.ReceivedBytes
		sent += pending.SentBytes
	}
	var downloading, seeding, verifying, uploading bool
	for _, e := range m.entries {
		stats := e.t.Stats()
		readBytes := stats.BytesReadData.Int64()
		writtenBytes := stats.BytesWrittenData.Int64()
		active := !e.paused && !e.verifying && e.err == nil && !e.moving && !(e.awaitingSelection && e.metadataReady)
		uploadingNow := active && writtenBytes > e.lastWrittenBytes
		if !active {
			e.downloadSpeed, e.uploadSpeed = 0, 0
		} else if elapsed := now.Sub(e.lastSampleAt).Seconds(); elapsed > 0.1 && !e.lastSampleAt.IsZero() {
			e.downloadSpeed = int64(float64(max(0, readBytes-e.lastReadBytes)) / elapsed)
			e.uploadSpeed = int64(float64(max(0, writtenBytes-e.lastWrittenBytes)) / elapsed)
		}
		e.lastReadBytes, e.lastWrittenBytes, e.lastSampleAt = readBytes, writtenBytes, now
		down += e.downloadSpeed
		up += e.uploadSpeed

		eRec, eSent := entryTransferTotals(e, stats)
		rec += eRec
		sent += eSent
		var tm model.Torrent
		var downloaded int64
		if full {
			tm = buildTorrentModelWithStats(e, stats)
			downloaded = tm.DownloadedBytes
		} else if e.selectedBytes > 0 {
			downloaded = selectedBytesCompleted(e)
		}
		completed := e.selectedBytes > 0 && downloaded >= e.selectedBytes
		if !e.returned && eSent > 0 && computeTorrentRatio(eSent, eRec, downloaded) >= 1 {
			m.markReturnedLocked(e, now)
			if full {
				tm.Returned = true
				tm.ReturnedAt = returnedTimestamp(e)
			}
		}
		if (completed || e.selectedFileCount > 0 && e.selectedBytes == 0) && !e.wasCompleted && active {
			m.markCompletedLocked(e)
			if full {
				tm = buildTorrentModelWithStats(e, stats)
			}
		}
		if full {
			list = append(list, tm)
		}
		verifying = verifying || (e.verifying && full)
		uploading = uploading || uploadingNow
		if active {
			downloading = downloading || e.t.Info() == nil || e.selectedBytes > 0 && !completed || e.downloadPath != "" && e.selectedFileCount > 0 && !e.moving && e.err == nil
			seeding = seeding || (completed && stats.ActivePeers > 0)
		}
	}
	keepRunning := downloading || seeding || verifying || uploading
	// Record the last tick when it has real traffic or started with work available.
	if keepRunning || down != 0 || up != 0 {
		m.pushSpeedSampleLocked(model.SpeedSample{
			Timestamp: now.UTC().Format(time.RFC3339), DownloadSpeed: down, UploadSpeed: up,
		})
	}
	if m.saveTimer == nil && now.Sub(m.lastCounterSaveAt) >= m.counterFlushInterval {
		m.flushCountersLocked(rec + sent)
	}

	if seeding && !downloading && !verifying && down == 0 && up == 0 && !uploading {
		m.consecutiveZeroTicks++
		if m.consecutiveZeroTicks >= m.idleZeroThreshold {
			m.samplerIdlePaused = true
			keepRunning = false
		}
	} else {
		m.consecutiveZeroTicks = 0
	}
	if !keepRunning {
		for _, e := range m.entries {
			e.downloadSpeed, e.uploadSpeed = 0, 0
		}
		m.broadcastTotalsLocked(0, 0)
	} else {
		m.broadcastTotalsLocked(down, up)
	}
	if full {
		sort.Slice(list, func(i, j int) bool {
			return entryBefore(m.entries[list[i].InfoHash], m.entries[list[j].InfoHash])
		})
		m.broadcastSnapshot(model.SnapshotEvent{
			Timestamp: now.UTC().Format(time.RFC3339), TotalDownloadSpeed: down, TotalUploadSpeed: up,
			LifetimeReceivedBytes: rec, LifetimeSentBytes: sent,
			LatestSpeedSample: m.latestSpeedSampleLocked(), Torrents: list,
		})
	}
	return keepRunning
}

func (m *Manager) pushSpeedSampleLocked(sample model.SpeedSample) {
	if m.speedHistoryCount < speedHistoryCapacity {
		idx := (m.speedHistoryStart + m.speedHistoryCount) % speedHistoryCapacity
		m.speedHistory[idx] = sample
		m.speedHistoryCount++
		return
	}
	m.speedHistory[m.speedHistoryStart] = sample
	m.speedHistoryStart = (m.speedHistoryStart + 1) % speedHistoryCapacity
}

func (m *Manager) latestSpeedSampleLocked() *model.SpeedSample {
	if m.speedHistoryCount == 0 {
		return nil
	}
	idx := (m.speedHistoryStart + m.speedHistoryCount - 1) % speedHistoryCapacity
	s := m.speedHistory[idx]
	return &s
}

// GetSpeedHistory returns up to the last 600 1-second speed samples, oldest first.
func (m *Manager) GetSpeedHistory() model.SpeedHistoryResponse {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]model.SpeedSample, m.speedHistoryCount)
	for i := range m.speedHistoryCount {
		idx := (m.speedHistoryStart + i) % speedHistoryCapacity
		out[i] = m.speedHistory[idx]
	}
	return model.SpeedHistoryResponse{Samples: out}
}

// Snapshot builds a point-in-time SnapshotEvent without altering speed counters.
func (m *Manager) Snapshot() model.SnapshotEvent {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.buildSnapshotLocked(time.Now().UTC())
}

func (m *Manager) buildSnapshotLocked(now time.Time) model.SnapshotEvent {
	list := m.listLocked()
	var totalDown, totalUp int64
	lifetimeRec := m.archivedReceivedBytes
	lifetimeSent := m.archivedSentBytes
	for _, pending := range m.pendingRemovals {
		lifetimeRec += pending.ReceivedBytes
		lifetimeSent += pending.SentBytes
	}
	for _, t := range list {
		totalDown += t.DownloadSpeed
		totalUp += t.UploadSpeed
		lifetimeRec += t.ReceivedBytes
		lifetimeSent += t.SentBytes
	}
	return model.SnapshotEvent{
		Timestamp:             now.UTC().Format(time.RFC3339),
		TotalDownloadSpeed:    totalDown,
		TotalUploadSpeed:      totalUp,
		LifetimeReceivedBytes: lifetimeRec,
		LifetimeSentBytes:     lifetimeSent,
		LatestSpeedSample:     m.latestSpeedSampleLocked(),
		Torrents:              list,
	}
}

// GetStats returns lifetime received and sent byte totals across active and removed torrents.
func (m *Manager) GetStats() model.StatsResponse {
	m.mu.Lock()
	defer m.mu.Unlock()
	rec := m.archivedReceivedBytes
	sent := m.archivedSentBytes
	for _, pending := range m.pendingRemovals {
		rec += pending.ReceivedBytes
		sent += pending.SentBytes
	}
	for _, e := range m.entries {
		eRec, eSent := entryTransferTotals(e, e.t.Stats())
		rec += eRec
		sent += eSent
	}
	return model.StatsResponse{
		LifetimeReceivedBytes: rec,
		LifetimeSentBytes:     sent,
	}
}

// GetSettings returns the current engine settings.
func (m *Manager) GetSettings() model.Settings {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.settingsLocked()
}

func (m *Manager) settingsLocked() model.Settings {
	return model.Settings{
		DefaultSavePath:    m.defaultSavePath,
		UseIncompletePath:  m.useIncompletePath,
		IncompletePath:     m.incompletePath,
		ListenPort:         m.client.LocalPort(),
		DownloadLimit:      m.downloadLimit,
		UploadLimit:        m.uploadLimit,
		LightMode:          m.lightMode,
		LightDownloadLimit: m.lightDownloadLimit,
		LightUploadLimit:   m.lightUploadLimit,
	}
}

// UpdateSettings updates engine settings and rate limiters and schedules persistence.
func (m *Manager) UpdateSettings(req model.PatchSettingsRequest) (model.Settings, error) {
	for _, field := range []struct {
		name  string
		value *int64
	}{
		{"downloadLimit", req.DownloadLimit},
		{"uploadLimit", req.UploadLimit},
		{"lightDownloadLimit", req.LightDownloadLimit},
		{"lightUploadLimit", req.LightUploadLimit},
	} {
		if field.value != nil && (*field.value < 0 || *field.value > maxTransferRate) {
			return model.Settings{}, fmt.Errorf("%w: %s must be between 0 and %d B/s", ErrBadRequest, field.name, maxTransferRate)
		}
	}
	var incomplete string
	if req.IncompletePath != nil {
		var err error
		incomplete, err = validateAndEnsureDir(*req.IncompletePath, m.volumesRoot, m.protectedRoots)
		if err != nil {
			return model.Settings{}, fmt.Errorf("%w: %v", ErrBadRequest, err)
		}
	}
	var cleanedSavePath *string
	if req.DefaultSavePath != nil {
		cleaned, err := validateAndEnsureDir(*req.DefaultSavePath, m.volumesRoot, m.protectedRoots)
		if err != nil {
			return model.Settings{}, fmt.Errorf("%w: %v", ErrBadRequest, err)
		}
		cleanedSavePath = &cleaned
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if incomplete != "" {
		m.incompletePath = incomplete
	}
	if req.UseIncompletePath != nil {
		m.useIncompletePath = *req.UseIncompletePath
	}
	if cleanedSavePath != nil {
		m.defaultSavePath = *cleanedSavePath
	}
	if req.DownloadLimit != nil {
		m.downloadLimit = normalizeRateLimit(*req.DownloadLimit)
	}
	if req.UploadLimit != nil {
		m.uploadLimit = normalizeRateLimit(*req.UploadLimit)
	}
	if req.LightMode != nil {
		m.lightMode = *req.LightMode
	}
	if req.LightDownloadLimit != nil {
		m.lightDownloadLimit = normalizeRateLimit(*req.LightDownloadLimit)
	}
	if req.LightUploadLimit != nil {
		m.lightUploadLimit = normalizeRateLimit(*req.LightUploadLimit)
	}
	m.applyRateLimitersLocked()
	m.scheduleSaveLocked()
	return m.settingsLocked(), nil
}

func (m *Manager) applyRateLimitersLocked() {
	effDown := m.downloadLimit
	effUp := m.uploadLimit
	if m.lightMode {
		effDown = effectiveLightLimit(m.downloadLimit, m.lightDownloadLimit)
		effUp = effectiveLightLimit(m.uploadLimit, m.lightUploadLimit)
	}
	m.downloadLimiter.SetLimit(rateLimit(effDown))
	m.uploadLimiter.SetLimit(rateLimit(effUp))
}

func effectiveLightLimit(normalLimit, lightLimit int64) int64 {
	if lightLimit == 0 {
		return normalLimit
	}
	if normalLimit > 0 && normalLimit < lightLimit {
		return normalLimit
	}
	return lightLimit
}

func rateLimit(bytesPerSec int64) rate.Limit {
	if bytesPerSec == 0 {
		return rate.Inf
	}
	return rate.Limit(bytesPerSec)
}

func normalizeRateLimit(bytesPerSec int64) int64 {
	if bytesPerSec > 0 {
		return min(max(bytesPerSec, minTransferRate), maxTransferRate)
	}
	return bytesPerSec
}

// validateAndEnsureDir aceita uma pasta existente ou cria só a última parte
// dela. Recusa disco desconectado e as pastas do próprio Maré, para nunca
// criar pastas no disco interno sob o caminho de um volume ausente.
func validateAndEnsureDir(p, volumesRoot string, protected []string) (string, error) {
	trimmed := strings.TrimSpace(p)
	if trimmed == "" {
		return "", errors.New("path cannot be empty")
	}
	abs, err := filepath.Abs(trimmed)
	if err != nil {
		return "", err
	}
	if volErr := checkVolumePath(volumesRoot, abs); volErr != nil {
		return "", errors.New(volErr.Message)
	}
	if insideProtected(abs, protected) {
		return "", errors.New(protectedPathMessage)
	}
	if _, statErr := os.Stat(abs); errors.Is(statErr, os.ErrNotExist) {
		if err := os.Mkdir(abs, 0o755); err != nil {
			return "", err
		}
	}
	info, err := os.Stat(abs)
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "", errors.New("path is not a directory")
	}
	return abs, nil
}

// ListTorrents returns all torrents ordered stably by addedAt ascending.
func (m *Manager) ListTorrents() []model.Torrent {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.listLocked()
}

func (m *Manager) listLocked() []model.Torrent {
	entries := make([]*entry, 0, len(m.entries))
	for _, e := range m.entries {
		entries = append(entries, e)
	}
	sort.Slice(entries, func(i, j int) bool { return entryBefore(entries[i], entries[j]) })
	out := make([]model.Torrent, 0, len(entries))
	now := time.Now().UTC()
	for _, e := range entries {
		out = append(out, m.buildAndTrackTorrentLocked(e, now))
	}
	return out
}

func entryBefore(a, b *entry) bool {
	if a.addedAt.Equal(b.addedAt) {
		return a.infoHash < b.infoHash
	}
	return a.addedAt.Before(b.addedAt)
}

// GetTorrent returns a single torrent by infoHash.
func (m *Manager) GetTorrent(infoHash string) (model.Torrent, error) {
	key := strings.ToLower(strings.TrimSpace(infoHash))
	m.mu.Lock()
	defer m.mu.Unlock()
	e, ok := m.entries[key]
	if !ok {
		return model.Torrent{}, ErrNotFound
	}
	return m.buildAndTrackTorrentLocked(e, time.Now().UTC()), nil
}

// usableInfoHashes repete a condição que faz a biblioteca entrar em pânico
// (torrent.go, eachShortInfohash): o v1 igual aos 20 primeiros bytes do v2,
// contando o valor zero de um hash ausente. O pânico acontece com a trava do
// cliente presa, então a conferência vem antes de chamar a biblioteca.
func usableInfoHashes(spec *torrent.TorrentSpec) bool {
	var v2Short metainfo.Hash
	if spec.InfoHashV2.Ok {
		if spec.InfoHashV2.Value == (infohash_v2.T{}) {
			return false
		}
		v2Short = *spec.InfoHashV2.Value.ToShort()
	}
	return spec.InfoHash != v2Short
}

// AddOptions configura a seleção inicial e a ordem de download.
type AddOptions struct {
	AwaitSelection bool
	Sequential     bool
}

// AddMagnet adds a torrent from a magnet URI.
func (m *Manager) AddMagnet(uri, savePath string, paused bool, opts ...AddOptions) (model.Torrent, error) {
	trimmed := strings.TrimSpace(uri)
	if trimmed == "" || !strings.HasPrefix(strings.ToLower(trimmed), "magnet:") {
		return model.Torrent{}, fmt.Errorf("%w: invalid magnet URI", ErrBadRequest)
	}
	spec, err := torrent.TorrentSpecFromMagnetUri(trimmed)
	if err != nil {
		return model.Torrent{}, fmt.Errorf("%w: %v", ErrBadRequest, err)
	}
	if !usableInfoHashes(spec) {
		return model.Torrent{}, fmt.Errorf("%w: invalid magnet URI: unusable info hash", ErrBadRequest)
	}
	pt := model.PersistedTorrent{MagnetURI: trimmed, SavePath: savePath, Paused: paused, AddedAt: time.Now().UTC()}
	if len(opts) > 0 {
		pt.AwaitingSelection, pt.Sequential = opts[0].AwaitSelection, opts[0].Sequential
	}
	return m.addSpec(spec, nil, pt, false)
}

// AddTorrentBytes adds a torrent from raw .torrent file bytes.
func (m *Manager) AddTorrentBytes(data []byte, savePath string, paused bool, opts ...AddOptions) (model.Torrent, error) {
	mi, err := metainfo.Load(bytes.NewReader(data))
	if err != nil {
		return model.Torrent{}, fmt.Errorf("%w: invalid .torrent file: %v", ErrBadRequest, err)
	}
	spec, err := torrent.TorrentSpecFromMetaInfoErr(mi)
	if err != nil {
		return model.Torrent{}, fmt.Errorf("%w: %v", ErrBadRequest, err)
	}
	pt := model.PersistedTorrent{SavePath: savePath, Paused: paused, AddedAt: time.Now().UTC()}
	if len(opts) > 0 {
		pt.AwaitingSelection, pt.Sequential = opts[0].AwaitSelection, opts[0].Sequential
	}
	return m.addSpec(spec, data, pt, false)
}

func (m *Manager) addSpec(
	spec *torrent.TorrentSpec,
	rawTorrent []byte, pt model.PersistedTorrent, fromRestore bool,
) (model.Torrent, error) {
	m.queueMu.Lock()
	defer m.queueMu.Unlock()

	savePath := pt.SavePath
	m.mu.Lock()
	targetDir := savePath
	if strings.TrimSpace(targetDir) == "" {
		targetDir = m.defaultSavePath
	}
	volumesRoot := m.volumesRoot
	protected := m.protectedRoots
	incomplete, useIncomplete := m.incompletePath, m.useIncompletePath
	m.mu.Unlock()

	cleanedDir, pathErr, created, err := prepareTorrentSavePath(volumesRoot, protected, targetDir, strings.TrimSpace(savePath) != "", fromRestore)
	if err != nil {
		return model.Torrent{}, fmt.Errorf("%w: invalid savePath: %v", ErrBadRequest, err)
	}
	pathErr = errorAt(pathErr, cleanedDir)

	if !usableInfoHashes(spec) {
		return model.Torrent{}, fmt.Errorf("%w: unusable info hash", ErrBadRequest)
	}
	ih := strings.ToLower(spec.InfoHash.HexString())
	if spec.InfoHash.IsZero() {
		ih = spec.InfoHashV2.Value.ToShort().HexString()
	}
	m.mu.Lock()
	if existing := m.entries[ih]; existing != nil {
		// Preserve os pares e metadados trazidos por uma segunda entrada.
		if err := existing.t.MergeSpec(spec); err != nil {
			m.mu.Unlock()
			return model.Torrent{}, fmt.Errorf("%w: %v", ErrBadRequest, err)
		}
		if !existing.metadataReady && existing.t.Info() != nil && len(rawTorrent) > 0 {
			if err := m.writeTorrentCache(ih, rawTorrent); err != nil {
				m.mu.Unlock()
				return model.Torrent{}, err
			}
			existing.hasTorrent = true
			m.onMetadataReadyLocked(existing)
			m.scheduleSaveLocked()
			m.emitSnapshotIfSubscribedLocked()
		}
		res := buildTorrentModel(existing)
		m.mu.Unlock()
		return res, nil
	}
	_, removalPending := m.pendingRemovals[ih]
	m.mu.Unlock()
	if removalPending {
		return model.Torrent{}, errors.New("a remoção anterior ainda precisa ser gravada")
	}
	if m.ctx.Err() != nil {
		return model.Torrent{}, m.ctx.Err()
	}
	pt.SavePath = cleanedDir
	if created && pt.AwaitingSelection && !useIncomplete {
		pt.WaitingDirectory = directoryIdentity(cleanedDir)
	}
	createdDir := ""
	keepDir := false
	defer func() {
		if createdDir != "" && !keepDir {
			_ = syscall.Rmdir(createdDir)
		}
		if !fromRestore && !keepDir && pt.WaitingDirectory != nil {
			m.mu.Lock()
			m.releaseSelectionPathLocked(cleanedDir, pt.WaitingDirectory)
			m.mu.Unlock()
		}
	}()
	if !fromRestore && useIncomplete {
		pt.DownloadPath = filepath.Join(incomplete, ih+"-"+cryptorand.Text())
		id, makeErr := m.createPrivateDirectory(pt.DownloadPath)
		if makeErr != nil {
			te := retryableOpenError(volumesRoot, incomplete, makeErr)
			if te == nil {
				return model.Torrent{}, fmt.Errorf("%w: %v", ErrBadRequest, makeErr)
			}
			if pathErr == nil {
				pathErr = errorAt(te, pt.DownloadPath)
			}
			pt.PrivateDirectory = &model.DiskIdentity{}
		} else {
			pt.PrivateDirectory = id
			createdDir = pt.DownloadPath
		}
	} else if fromRestore && pt.PrivateDirectory != nil && pt.PrivateDirectory.Inode == 0 {
		// Se o volume voltou entre sessões, a primeira abertura pode criar a subpasta.
		id, err := m.recoverPrivateDirectory(pt.DownloadPath)
		if err != nil {
			pathErr = m.storageError(pt.DownloadPath, err)
		} else {
			pt.PrivateDirectory = id
			if id != nil {
				createdDir = pt.DownloadPath
			}
		}
	}

	activeDir := activePath(pt.DownloadPath, pt.SavePath)
	if pt.Move != nil && activeDir != cleanedDir && pt.ErrorPath == activeDir {
		// Se as duas pastas sumiram, preserve a origem que já estava
		// indicada no erro enquanto ela continuar indisponível.
		if te := checkSavePath(volumesRoot, activeDir); te != nil {
			pathErr = errorAt(te, activeDir)
		}
	}
	managedStor := m.storageFor(ih, activeDir, cleanedDir)
	spec.DeferStorageOpen = pt.AwaitingSelection || pt.Move != nil || pt.VerifyLocation
	if pt.DownloadPath != "" && pt.Move == nil {
		spec.IgnoreUnverifiedPieceCompletion = true
	}

	spec.Storage = managedStor
	spec.DisallowDataDownload = pt.Paused || pathErr != nil || spec.DeferStorageOpen
	spec.DisallowDataUpload = pt.Paused || pathErr != nil || spec.DeferStorageOpen

	t, isNew, err := m.client.AddTorrentSpec(spec)
	if err != nil {
		if len(rawTorrent) > 0 {
			return model.Torrent{}, fmt.Errorf("%w: invalid .torrent file: %v", ErrBadRequest, err)
		}
		return model.Torrent{}, fmt.Errorf("add torrent spec: %w", err)
	}
	if isNew && !fromRestore && pathErr == nil && t.Info() != nil {
		// Destino presente e a biblioteca recusou os caminhos do .torrent
		// (fora da pasta, link para fora): não entra na fila.
		openErr := managedStor.openErr()
		if spec.DeferStorageOpen {
			openErr = managedStor.precheck(t.Info(), t.InfoHash())
		}
		if openErr != nil {
			// A causa da falha decide: destino fora do ar ou erro de disco
			// deixam a inclusão na fila com o erro, para retomar depois; a
			// recusa dos caminhos não entra na fila.
			if te := retryableOpenError(volumesRoot, activeDir, openErr); te != nil {
				pathErr = te
				t.DisallowDataDownload()
				t.DisallowDataUpload()
			} else {
				t.Drop()
				return model.Torrent{}, fmt.Errorf("%w: os arquivos deste torrent não podem ser gravados no destino: %v", ErrBadRequest, openErr)
			}
		}
	}

	ih = strings.ToLower(t.InfoHash().HexString())
	m.mu.Lock()
	if existing, ok := m.entries[ih]; ok {
		res := buildTorrentModel(existing)
		m.mu.Unlock()
		return res, nil
	}

	m.bindWriteErrors(t, managedStor)

	hasTorrentFile := len(rawTorrent) > 0
	if hasTorrentFile {
		if !fromRestore {
			if err := m.writeTorrentCache(ih, rawTorrent); err != nil {
				m.mu.Unlock()
				t.Drop()
				return model.Torrent{}, fmt.Errorf("não foi possível guardar os metadados: %w", err)
			}
		}
	}

	waitCtx, cancelWait := context.WithCancel(m.ctx)
	name := spec.DisplayName
	if name == "" {
		name = t.Name()
	}
	if name == "" {
		name = ih
	}

	initStats := t.Stats()
	e := &entry{
		t:                 t,
		infoHash:          ih,
		name:              name,
		magnetURI:         pt.MagnetURI,
		hasTorrent:        hasTorrentFile,
		savePath:          cleanedDir,
		paused:            pt.Paused,
		awaitingSelection: pt.AwaitingSelection,
		sequential:        pt.Sequential,
		fileOrder:         pt.Order,
		downloadPath:      pt.DownloadPath,
		move:              pt.Move,
		deferredStorage:   spec.DeferStorageOpen,
		verifyLocation:    pt.VerifyLocation,
		privateDirectory:  pt.PrivateDirectory,
		waitingDirectory:  pt.WaitingDirectory,
		addedAt:           pt.AddedAt,
		selectedFiles:     copySelectedMap(pt.SelectedFiles),
		filePriorities:    copyPriorityMap(pt.FilePriorities),
		baseReceivedBytes: pt.ReceivedBytes,
		baseSentBytes:     pt.SentBytes,
		returned:          pt.Returned,
		returnedAt:        copyTimePtr(pt.ReturnedAt),
		err:               pathErr,
		storageRef:        managedStor,
		lastReadBytes:     initStats.BytesReadData.Int64(),
		lastWrittenBytes:  initStats.BytesWrittenData.Int64(),
		lastSampleAt:      time.Now(),
		cancelWait:        cancelWait,
	}

	m.entries[ih] = e
	keepDir = true
	m.samplerIdlePaused = false
	m.consecutiveZeroTicks = 0

	if t.Info() != nil {
		m.onMetadataReadyLocked(e)
	} else {
		m.wg.Add(1)
		go m.waitForMetadata(waitCtx, ih, t)
	}

	if !fromRestore || createdDir != "" {
		m.scheduleSaveLocked()
	}
	res := buildTorrentModel(e)
	m.emitSnapshotIfSubscribedLocked()
	m.mu.Unlock()
	return res, nil
}

func (m *Manager) waitForMetadata(ctx context.Context, infoHash string, t *torrent.Torrent) {
	defer m.wg.Done()
	select {
	case <-ctx.Done():
		return
	case <-t.GotInfo():
	}

	var rawBuf bytes.Buffer
	mi := t.Metainfo()
	if err := mi.Write(&rawBuf); err != nil {
		m.logger.Printf("warning: failed serializing metainfo for %s: %v", infoHash, err)
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	e, ok := m.entries[infoHash]
	if !ok || e.t != t || ctx.Err() != nil {
		return
	}
	if rawBuf.Len() > 0 && !e.hasTorrent {
		if err := m.writeTorrentCache(infoHash, rawBuf.Bytes()); err != nil {
			m.logger.Printf("warning: failed caching torrent %s: %v", infoHash, err)
		} else {
			e.hasTorrent = true
		}
	}
	m.onMetadataReadyLocked(e)
	m.scheduleSaveLocked()
	m.emitSnapshotIfSubscribedLocked()
}

func (m *Manager) onMetadataReadyLocked(e *entry) {
	if e.metadataReady {
		return
	}
	e.metadataReady = true
	// Item restaurado ou magnet com metadados tardios: a abertura recusada
	// aparece como erro do item, em vez de um torrent parado sem motivo.
	if e.err == nil && e.storageRef != nil {
		openErr := e.storageRef.openErr()
		if e.awaitingSelection {
			openErr = e.storageRef.precheck(e.t.Info(), e.t.InfoHash())
		}
		if openErr != nil {
			te := retryableOpenError(m.volumesRoot, e.activePath(), openErr)
			if te == nil {
				te = &model.TorrentError{
					Code:    model.TorrentErrorOther,
					Message: "Os arquivos deste torrent não podem ser gravados no destino: " + openErr.Error(),
				}
			}
			e.err = te
			e.downloadSpeed = 0
			e.uploadSpeed = 0
			e.t.DisallowDataDownload()
			e.t.DisallowDataUpload()
		}
	}
	if e.t.Name() != "" {
		e.name = e.t.Name()
	}
	files := e.t.Files()
	if e.selectedFiles == nil {
		e.selectedFiles = make(map[int]bool, len(files))
	}
	if e.filePriorities == nil {
		e.filePriorities = make(map[int]model.FilePriority, len(files))
	}
	for i := range files {
		if _, exists := e.selectedFiles[i]; !exists {
			e.selectedFiles[i] = !e.awaitingSelection
		}
		if _, exists := e.filePriorities[i]; !exists {
			e.filePriorities[i] = model.FilePriorityNormal
		}
	}
	for i, f := range files {
		if isFileSelected(e.selectedFiles, i) {
			e.selectedFileCount++
			e.selectedBytes += f.Length()
		}
	}
	if e.deferredStorage && !e.awaitingSelection && e.move == nil && e.err == nil {
		e.err = m.prepareReservedDirectory(e)
		if e.err == nil {
			e.err = m.openDeferredLocked(e)
		}
	}
	e.syncSelectedProgress(files)
	if e.verifyLocation && !e.awaitingSelection && !e.verifying && e.err == nil {
		_, _ = m.beginVerifyLocked(e)
	} else {
		applyFilePriorities(e)
		if !e.deferredStorage && e.move == nil && e.err == nil && !e.paused && !e.awaitingSelection {
			e.t.AllowDataDownload()
			e.t.AllowDataUpload()
		}
	}

	e.wasCompleted = e.downloadPath == "" && e.sequence == nil && isEntryCompleted(e)
	if e.move != nil && !m.restoring && e.err == nil {
		m.startMoveLocked(e)
	}
	m.syncCompletionWatchersLocked()
}

// Roda sozinho: reage à conclusão de peças para avançar downloads em ordem,
// inclusive com a janela fechada e sem SSE. Nos demais downloads, acompanha a
// conclusão para lifecycle ou full sem amostrador. Para ao concluir ou quando
// o download fica impedido, inclusive durante a espera e a mudança de pasta.
func (m *Manager) watchCompletion(ctx context.Context, infoHash string, t *torrent.Torrent) {
	m.activeWatchers.Add(1)
	defer func() {
		m.activeWatchers.Add(-1)
		m.wg.Done()
	}()
	psc := t.SubscribePieceStateChanges()
	defer psc.Close()

	// Depois de assinar, confira também o progresso feito entre a aplicação
	// das prioridades e a assinatura.
	if m.observeCompletion(ctx, infoHash, t, -1) {
		return
	}
	for {
		select {
		case <-ctx.Done():
			return
		case change, ok := <-psc.Values:
			if !ok || change.Complete && m.observeCompletion(ctx, infoHash, t, change.Index) {
				return
			}
		}
	}
}

func (m *Manager) observeCompletion(ctx context.Context, infoHash string, t *torrent.Torrent, index int) (stop bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	e := m.entries[infoHash]
	if ctx.Err() != nil || e == nil || e.t != t {
		return true
	}
	if e.sequence != nil {
		if index != -1 && index != e.sequence.piece {
			return false
		}
		e.advanceSequence()
		if e.sequence != nil {
			return false
		}
		if !e.selectedVerified() {
			// Uma peça anterior pode ter sido invalidada no disco.
			e.startSequence(t.Files())
			return false
		}
	} else if e.wasCompleted || !isEntryCompleted(e) || e.downloadPath != "" && !e.selectedVerified() {
		return false
	}
	m.markCompletedLocked(e)
	m.emitSnapshotIfSubscribedLocked()
	return true
}

func (m *Manager) markCompletedLocked(e *entry) {
	if e.sequence != nil {
		return
	}
	if e.downloadPath != "" {
		if !m.restoring && !e.moving && e.err == nil && e.selectedVerified() {
			m.startMoveLocked(e)
		}
		return
	}
	e.wasCompleted = true
	if e.cancelWatch != nil {
		e.cancelWatch()
		e.cancelWatch = nil
	}
	if m.hasLifecycleSubscribers() {
		m.broadcastCompleted(model.CompletedEvent{InfoHash: e.infoHash, Name: entryDisplayName(e)})
	}
}

func isEntryCompleted(e *entry) bool {
	return e.selectedFileCount > 0 && selectedBytesCompleted(e) >= e.selectedBytes
}

func selectedBytesCompleted(e *entry) int64 {
	if e.selectedProgress != nil {
		return e.selectedProgress.refresh(e)
	}
	if e.selectedBytes > 0 {
		return e.t.BytesCompleted()
	}
	return 0
}

func entryDisplayName(e *entry) string {
	if tName := e.t.Name(); tName != "" {
		return tName
	}
	if e.name != "" {
		return e.name
	}
	return e.infoHash
}

func applyFilePriorities(e *entry) {
	if e.t.Info() == nil {
		return
	}
	files := e.t.Files()
	e.clearSequence()
	blocked := e.paused || e.err != nil || e.verifying || e.awaitingSelection || e.moving || e.verifyLocation
	if blocked || e.sequential {
		for _, f := range files {
			f.SetPriority(torrent.PiecePriorityNone)
		}
		if !blocked {
			e.startSequence(files)
		}
		return
	}
	// Three passes ensure boundary pieces shared between files keep the highest priority
	// and unselected-only pieces stay PiecePriorityNone regardless of file priority.
	for i, f := range files {
		if !isFileSelected(e.selectedFiles, i) {
			f.SetPriority(torrent.PiecePriorityNone)
		}
	}
	for i, f := range files {
		if isFileSelected(e.selectedFiles, i) && filePriority(e.filePriorities, i) == model.FilePriorityNormal {
			f.SetPriority(torrent.PiecePriorityNormal)
		}
	}
	for i, f := range files {
		if isFileSelected(e.selectedFiles, i) && filePriority(e.filePriorities, i) == model.FilePriorityHigh {
			f.SetPriority(torrent.PiecePriorityHigh)
		}
	}
}

func filePriority(priorities map[int]model.FilePriority, idx int) model.FilePriority {
	if priorities != nil && priorities[idx] == model.FilePriorityHigh {
		return model.FilePriorityHigh
	}
	return model.FilePriorityNormal
}

func isFileSelected(selected map[int]bool, idx int) bool {
	if selected == nil {
		return true
	}
	v, ok := selected[idx]
	if !ok {
		return true
	}
	return v
}

// Pause pauses a torrent and schedules state persistence.
func (m *Manager) Pause(infoHash string) (model.Torrent, error) {
	key := strings.ToLower(strings.TrimSpace(infoHash))
	m.mu.Lock()
	defer m.mu.Unlock()

	e, ok := m.entries[key]
	if !ok {
		return model.Torrent{}, ErrNotFound
	}
	if e.moving {
		return model.Torrent{}, ErrConflict
	}
	e.paused = true
	e.downloadSpeed = 0
	e.uploadSpeed = 0
	pauseStats := e.t.Stats()
	e.lastReadBytes = pauseStats.BytesReadData.Int64()
	e.lastWrittenBytes = pauseStats.BytesWrittenData.Int64()
	e.lastSampleAt = time.Now()
	e.t.DisallowDataDownload()
	e.t.DisallowDataUpload()
	applyFilePriorities(e)

	m.scheduleSaveLocked()
	res := m.buildAndTrackTorrentLocked(e, time.Now().UTC())
	m.emitSnapshotIfSubscribedLocked()
	m.syncCompletionWatchersLocked()
	return res, nil
}

// Resume resumes a torrent and schedules state persistence.
func (m *Manager) Resume(infoHash string) (model.Torrent, error) {
	key := strings.ToLower(strings.TrimSpace(infoHash))
	m.mu.Lock()
	defer m.mu.Unlock()

	e, ok := m.entries[key]
	if !ok {
		return model.Torrent{}, ErrNotFound
	}
	if e.moving {
		return model.Torrent{}, ErrConflict
	}
	if e.move != nil {
		e.err = nil
		m.startMoveLocked(e)
		m.emitSnapshotIfSubscribedLocked()
		return buildTorrentModel(e), nil
	}
	if te := m.prepareReservedDirectory(e); te != nil {
		e.err = te
		m.emitSnapshotIfSubscribedLocked()
		return buildTorrentModel(e), nil
	}
	if e.awaitingSelection {
		e.paused = false
		e.err = m.checkWaitingPath(e)
		m.scheduleSaveLocked()
		m.emitSnapshotIfSubscribedLocked()
		return buildTorrentModel(e), nil
	}
	if e.verifying {
		return m.buildAndTrackTorrentLocked(e, time.Now().UTC()), nil
	}

	if pathErr := checkSavePath(m.volumesRoot, e.activePath()); pathErr != nil {
		e.err = pathErr
		e.downloadSpeed = 0
		e.uploadSpeed = 0
		e.t.DisallowDataDownload()
		e.t.DisallowDataUpload()
		applyFilePriorities(e)
		res := m.buildAndTrackTorrentLocked(e, time.Now().UTC())
		m.emitSnapshotIfSubscribedLocked()
		m.syncCompletionWatchersLocked()
		return res, nil
	}
	if e.storageRef != nil {
		// Reabrir uma árvore com um .part compartilhado pode invalidar peças no
		// banco. Um novo torrent relê essa conclusão antes de decidir mover.
		if e.downloadPath != "" && e.metadataReady {
			if err := m.rebindLocked(e, e.activePath(), true); err != nil {
				e.err = m.storageError(e.activePath(), err)
				m.emitSnapshotIfSubscribedLocked()
				return buildTorrentModel(e), nil
			}
		}
		if e.deferredStorage && e.metadataReady {
			e.err = m.openDeferredLocked(e)
			if e.err != nil {
				m.emitSnapshotIfSubscribedLocked()
				return buildTorrentModel(e), nil
			}
			e.syncSelectedProgress(e.t.Files())
		} else if openErr := e.storageRef.ensureOpen(); openErr != nil {
			e.err = retryableOpenError(m.volumesRoot, e.activePath(), openErr)
			if e.err == nil {
				e.err = &model.TorrentError{
					Code:    model.TorrentErrorOther,
					Message: "Os arquivos deste torrent não podem ser gravados no destino: " + openErr.Error(),
				}
			}
			e.downloadSpeed = 0
			e.uploadSpeed = 0
			e.t.DisallowDataDownload()
			e.t.DisallowDataUpload()
			applyFilePriorities(e)
			res := m.buildAndTrackTorrentLocked(e, time.Now().UTC())
			m.emitSnapshotIfSubscribedLocked()
			m.syncCompletionWatchersLocked()
			return res, nil
		}
	}

	e.err = nil
	e.paused = false
	if e.verifyLocation && e.metadataReady {
		return m.beginVerifyLocked(e)
	}
	resStats := e.t.Stats()
	e.lastReadBytes = resStats.BytesReadData.Int64()
	e.lastWrittenBytes = resStats.BytesWrittenData.Int64()
	e.lastSampleAt = time.Now()
	m.samplerIdlePaused = false
	m.consecutiveZeroTicks = 0
	e.t.AllowDataDownload()
	e.t.AllowDataUpload()
	applyFilePriorities(e)

	m.scheduleSaveLocked()
	res := m.buildAndTrackTorrentLocked(e, time.Now().UTC())
	m.emitSnapshotIfSubscribedLocked()
	m.syncCompletionWatchersLocked()
	return res, nil
}

// Verify re-hashes all pieces of a torrent in the background, reporting verifying status and progress.
func (m *Manager) Verify(infoHash string) (model.Torrent, error) {
	key := strings.ToLower(strings.TrimSpace(infoHash))
	m.mu.Lock()
	defer m.mu.Unlock()

	e, ok := m.entries[key]
	if !ok {
		return model.Torrent{}, ErrNotFound
	}
	return m.verifyLocked(e)
}

func (m *Manager) verifyLocked(e *entry) (model.Torrent, error) {
	if e.awaitingSelection || e.move != nil || e.moving {
		return model.Torrent{}, ErrConflict
	}
	if e.t.Info() == nil {
		return model.Torrent{}, ErrNoMetadata
	}
	if e.verifying {
		return m.buildAndTrackTorrentLocked(e, time.Now().UTC()), nil
	}

	if pathErr := checkSavePath(m.volumesRoot, e.activePath()); pathErr != nil {
		e.err = pathErr
		e.downloadSpeed = 0
		e.uploadSpeed = 0
		e.t.DisallowDataDownload()
		e.t.DisallowDataUpload()
		applyFilePriorities(e)
		res := m.buildAndTrackTorrentLocked(e, time.Now().UTC())
		m.emitSnapshotIfSubscribedLocked()
		m.syncCompletionWatchersLocked()
		return res, nil
	}
	if e.storageRef != nil {
		if e.deferredStorage && e.metadataReady {
			e.err = m.openDeferredLocked(e)
			if e.err != nil {
				m.emitSnapshotIfSubscribedLocked()
				return buildTorrentModel(e), nil
			}
			e.syncSelectedProgress(e.t.Files())
		} else if openErr := e.storageRef.ensureOpen(); openErr != nil {
			e.err = retryableOpenError(m.volumesRoot, e.activePath(), openErr)
			if e.err == nil {
				e.err = &model.TorrentError{
					Code:    model.TorrentErrorOther,
					Message: "Os arquivos deste torrent não podem ser gravados no destino: " + openErr.Error(),
				}
			}
			e.downloadSpeed = 0
			e.uploadSpeed = 0
			e.t.DisallowDataDownload()
			e.t.DisallowDataUpload()
			applyFilePriorities(e)
			res := m.buildAndTrackTorrentLocked(e, time.Now().UTC())
			m.emitSnapshotIfSubscribedLocked()
			m.syncCompletionWatchersLocked()
			return res, nil
		}
	}

	return m.beginVerifyLocked(e)
}

func (m *Manager) beginVerifyLocked(e *entry) (model.Torrent, error) {
	e.err = nil
	e.verifying = true
	e.verifyProgress = 0
	e.downloadSpeed = 0
	e.uploadSpeed = 0
	e.t.DisallowDataDownload()
	e.t.DisallowDataUpload()
	applyFilePriorities(e)

	verifyCtx, cancelVerify := context.WithCancel(m.ctx)
	e.cancelVerify = cancelVerify
	e.verifyDone = make(chan struct{})
	fault := &verificationReadFault{}
	e.storageRef.verification.Store(fault)

	m.wg.Add(1)
	go m.runVerify(verifyCtx, e.infoHash, e.t, e.verifyDone, fault)

	res := m.buildAndTrackTorrentLocked(e, time.Now().UTC())
	m.emitSnapshotIfSubscribedLocked()
	m.syncCompletionWatchersLocked()
	return res, nil
}

// Roda sozinho: verifica uma peça por vez após a ação do usuário, mesmo com a janela fechada.
func (m *Manager) runVerify(ctx context.Context, infoHash string, t *torrent.Torrent, done chan<- struct{}, fault *verificationReadFault) {
	defer m.wg.Done()
	defer close(done)

	numPieces := t.NumPieces()
	var verifyErr error
	lastEmit := time.Now()

	for i := range numPieces {
		if err := ctx.Err(); err != nil {
			return
		}
		if err := t.Piece(i).VerifyDataContext(ctx); err != nil {
			if ctx.Err() != nil {
				return
			}
			verifyErr = err
			break
		}
		m.mu.Lock()
		e, exists := m.entries[infoHash]
		if !exists || ctx.Err() != nil {
			m.mu.Unlock()
			return
		}
		e.verifyProgress = float64(i+1) / float64(numPieces)
		if time.Since(lastEmit) >= 150*time.Millisecond {
			lastEmit = time.Now()
			m.emitSnapshotIfSubscribedLocked()
		}
		m.mu.Unlock()
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	e, exists := m.entries[infoHash]
	if !exists || ctx.Err() != nil {
		return
	}
	if e.selectedProgress != nil {
		e.selectedProgress.refresh(e)
	}
	e.verifying = false
	e.cancelVerify = nil
	e.storageRef.verification.CompareAndSwap(fault, nil)
	if first := fault.err.Load(); first != nil && verifyErr == nil {
		verifyErr = *first
	}

	if verifyErr != nil {
		e.err = classifyStorageError(m.volumesRoot, e.activePath(), verifyErr)
		e.t.DisallowDataDownload()
		e.t.DisallowDataUpload()
		applyFilePriorities(e)
	} else if pathErr := checkSavePath(m.volumesRoot, e.activePath()); pathErr != nil {
		e.err = pathErr
		e.t.DisallowDataDownload()
		e.t.DisallowDataUpload()
		applyFilePriorities(e)
	} else {
		if e.verifyLocation {
			e.verifyLocation = false
			m.scheduleSaveLocked()
		}
		e.verifyProgress = 0
		e.wasCompleted = e.downloadPath == "" && isEntryCompleted(e)
		if !e.paused {
			e.t.AllowDataDownload()
			e.t.AllowDataUpload()
			applyFilePriorities(e)
		}
	}
	m.emitSnapshotIfSubscribedLocked()
	m.syncCompletionWatchersLocked()
}

// UpdateFiles updates file selection inside a torrent.
func (m *Manager) UpdateFiles(infoHash string, updates []model.FileSelectionUpdate) (model.Torrent, error) {
	return m.ConfigureFiles(infoHash, model.UpdateFilesRequest{Files: updates})
}

func (m *Manager) ConfigureFiles(infoHash string, req model.UpdateFilesRequest) (model.Torrent, error) {
	key := strings.ToLower(strings.TrimSpace(infoHash))
	m.queueMu.Lock()
	defer m.queueMu.Unlock()
	m.mu.Lock()
	defer m.mu.Unlock()

	e, ok := m.entries[key]
	if !ok {
		return model.Torrent{}, ErrNotFound
	}
	var files []*torrent.File
	if e.metadataReady {
		files = e.t.Files()
	}
	if len(req.Order) > 0 {
		seen := make(map[int]bool, len(req.Order))
		for _, index := range req.Order {
			if index < 0 || index >= len(files) {
				return model.Torrent{}, fmt.Errorf("%w: índice %d de order fora da lista de arquivos", ErrInvalidIndices, index)
			}
			if seen[index] {
				return model.Torrent{}, fmt.Errorf("%w: índice %d repetido em order", ErrInvalidIndices, index)
			}
			seen[index] = true
		}
	}
	if e.move != nil || e.moving || (req.SavePath != nil || req.SelectAll) && !e.awaitingSelection {
		return model.Torrent{}, ErrConflict
	}
	if !e.metadataReady && (len(req.Files) != 0 || req.SavePath == nil && req.Sequential == nil && req.Order == nil && !req.SelectAll) {
		return model.Torrent{}, ErrNoMetadata
	}
	for _, u := range req.Files {
		if u.Index == nil {
			return model.Torrent{}, fmt.Errorf("%w: every file update needs an index", ErrInvalidIndices)
		}
		if *u.Index < 0 || *u.Index >= len(files) {
			return model.Torrent{}, fmt.Errorf("%w: index %d out of range [0, %d)", ErrInvalidIndices, *u.Index, len(files))
		}
		if u.Priority != nil && *u.Priority != model.FilePriorityNormal && *u.Priority != model.FilePriorityHigh {
			return model.Torrent{}, fmt.Errorf("%w: invalid file priority %q", ErrBadRequest, *u.Priority)
		}
	}
	var newDirectory *model.DiskIdentity
	old := *e
	if req.SavePath != nil {
		path, id, pathErr, err := m.prepareSelectionPathLocked(e, *req.SavePath)
		if err != nil {
			return model.Torrent{}, err
		}
		newDirectory = id
		e.err = pathErr
		if e.downloadPath == "" && (path != e.savePath || id != nil) {
			e.waitingDirectory = id
		}
		e.savePath = path
	}
	if req.Sequential != nil {
		e.sequential = *req.Sequential
	}
	if req.Order != nil {
		e.fileOrder = slices.Clone(req.Order)
	}
	if e.awaitingSelection && len(req.Files) > 0 {
		e.selectedFiles = copySelectedMap(e.selectedFiles)
		e.filePriorities = copyPriorityMap(e.filePriorities)
	}
	for _, u := range req.Files {
		idx := *u.Index
		if u.Selected != nil && *u.Selected != isFileSelected(e.selectedFiles, idx) {
			e.setFileSelected(files[idx], idx, *u.Selected)
		}
		if u.Priority != nil {
			e.filePriorities[idx] = *u.Priority
		}
	}
	// Baixar tudo: com a lista conhecida, marca cada arquivo; sem ela, a espera acaba
	// agora e onMetadataReadyLocked marca tudo e abre o armazenamento quando chegar.
	selectAllPending := req.SelectAll && e.awaitingSelection && !e.metadataReady
	if req.SelectAll && e.awaitingSelection && e.metadataReady {
		if len(req.Files) == 0 {
			e.selectedFiles = copySelectedMap(e.selectedFiles)
		}
		for idx, f := range files {
			if !isFileSelected(e.selectedFiles, idx) {
				e.setFileSelected(f, idx, true)
			}
		}
	}
	confirming := e.awaitingSelection && (e.selectedFileCount > 0 || selectAllPending)
	if confirming {
		e.awaitingSelection = false
		e.waitingDirectory = nil
	}
	if confirming || req.SavePath != nil {
		if err := m.saveStateLocked(); err != nil {
			newPath := e.savePath
			*e = old
			m.releaseSelectionPathLocked(newPath, newDirectory)
			return model.Torrent{}, err
		}
		if e.savePath != old.savePath {
			// O torrent segue com os mesmos metadados e peers. OpenStorage
			// recebe o invólucro atualizado só quando a espera acabar.
			e.storageRef = m.storageFor(e.infoHash, e.activePath(), e.savePath)
			m.bindWriteErrors(e.t, e.storageRef)
			m.releaseSelectionPathLocked(old.savePath, old.waitingDirectory)
		}
	}
	if confirming && e.metadataReady && (req.SavePath == nil || e.err == nil || e.errorPath() == e.downloadPath) {
		e.err = m.prepareReservedDirectory(e)
		if e.err == nil {
			e.err = m.openDeferredLocked(e)
		}
	}
	e.syncSelectedProgress(files)
	if e.verifyLocation && !e.awaitingSelection && !e.verifying && e.err == nil {
		_, _ = m.beginVerifyLocked(e)
	} else {
		applyFilePriorities(e)
		if confirming && e.metadataReady && e.err == nil && !e.paused {
			e.t.AllowDataDownload()
			e.t.AllowDataUpload()
		}
	}

	res := m.buildAndTrackTorrentLocked(e, time.Now().UTC())
	if !res.IsCompleted {
		e.wasCompleted = false
		m.samplerIdlePaused = false
		m.consecutiveZeroTicks = 0
	}
	m.syncCompletionWatchersLocked()

	m.scheduleSaveLocked()
	m.emitSnapshotIfSubscribedLocked()
	return res, nil
}

// Remove drops a torrent from the engine and optionally removes downloaded data.
func (m *Manager) Remove(infoHash string, deleteFiles bool) (model.DeleteTorrentResponse, error) {
	key := strings.ToLower(strings.TrimSpace(infoHash))
	m.queueMu.Lock()
	defer m.queueMu.Unlock()

	m.mu.Lock()
	e, active := m.entries[key]
	pending, retry := m.pendingRemovals[key]
	if !active && !retry {
		m.mu.Unlock()
		return model.DeleteTorrentResponse{}, ErrNotFound
	}

	if active && e.moving {
		m.mu.Unlock()
		return model.DeleteTorrentResponse{}, ErrConflict
	}
	if deleteFiles {
		// Confere o disco antes de tirar da lista. Sem isso, com o disco
		// desconectado o torrent sumia e os arquivos ficavam sem aviso.
		savePath := activePath(pending.DownloadPath, pending.SavePath)
		var info *metainfo.Info
		if active {
			savePath = e.activePath()
			info = e.t.Info()
		} else {
			info, _ = m.cachedInfo(key)
		}
		// Cada arquivo pode estar num volume diferente do da pasta base (um
		// link dentro do destino): todos precisam estar montados.
		filePaths := storageFilePaths(savePath, info, key)
		m.mu.Unlock()
		if pathErr := filesReachable(m.volumesRoot, savePath, filePaths...); pathErr != nil {
			return model.DeleteTorrentResponse{}, &FilesUnreachableError{Message: pathErr.Message}
		}
		m.mu.Lock()
		e, active = m.entries[key]
		if active && e.activePath() != savePath {
			m.mu.Unlock()
			return model.DeleteTorrentResponse{}, ErrConflict
		}
		pending, retry = m.pendingRemovals[key]
		if !active && !retry {
			m.mu.Unlock()
			return model.DeleteTorrentResponse{}, ErrNotFound
		}
	}

	if active && e.moving {
		m.mu.Unlock()
		return model.DeleteTorrentResponse{}, ErrConflict
	}
	if active {
		delete(m.entries, key)
		pending = persistedTorrent(e)
		m.pendingRemovals[key] = pending
		m.removalOpened[key] = e.moveSourceOpened || e.storageRef != nil && e.storageRef.wasOpened()
		if e.cancelWait != nil {
			e.cancelWait()
		}
		if e.cancelWatch != nil {
			e.cancelWatch()
		}
		if e.cancelVerify != nil {
			e.cancelVerify()
		}
		m.mu.Unlock()

		// Drop waits for storage reads that may be reporting an error under mu.
		e.t.Drop()
		if e.verifyDone != nil {
			<-e.verifyDone
		}

		m.mu.Lock()
		pending.ReceivedBytes, pending.SentBytes = entryTransferTotals(e, e.t.Stats())
	}

	// Commit the queue removal and archived transfer in the same state.json rename.
	delete(m.pendingRemovals, key)
	m.archivedReceivedBytes += pending.ReceivedBytes
	m.archivedSentBytes += pending.SentBytes
	if err := m.saveStateLocked(); err != nil {
		m.archivedReceivedBytes -= pending.ReceivedBytes
		m.archivedSentBytes -= pending.SentBytes
		m.pendingRemovals[key] = pending
		m.emitSnapshotIfSubscribedLocked()
		m.mu.Unlock()
		return model.DeleteTorrentResponse{}, fmt.Errorf("save torrent removal: %w", err)
	}
	var info *metainfo.Info
	var infoErr error
	opened := m.removalOpened[key]
	delete(m.removalOpened, key)
	if e != nil {
		info = e.t.Info()
	} else {
		info, infoErr = m.cachedInfo(key)
		if info == nil && infoErr == nil && pending.HasTorrentFile {
			infoErr = errors.New("o .torrent guardado deste item sumiu")
		}
	}
	var others []torrentFiles
	var othersErr error
	if deleteFiles && info != nil {
		others, othersErr = m.otherTorrentFilesLocked(key)
	}
	_ = os.Remove(m.torrentCachePath(key))
	m.emitSnapshotIfSubscribedLocked()
	m.mu.Unlock()

	if pending.PrivateDirectory != nil && !opened {
		cleanPrivateDirectory(pending.DownloadPath, pending.PrivateDirectory, nil)
	}
	resp := model.DeleteTorrentResponse{Deleted: true, InfoHash: key}
	if deleteFiles && infoErr != nil {
		resp.FilesError = "Saiu da lista sem mexer em arquivos: não deu para ler a lista de arquivos deste torrent: " + infoErr.Error()
	}
	if deleteFiles && othersErr != nil {
		// Sem saber o que os outros itens usam, nada vai para a Lixeira.
		resp.FilesError = "Saiu da lista sem mexer em arquivos: não deu para conferir os arquivos dos outros itens da fila: " + othersErr.Error()
		info = nil
	}
	if deleteFiles && info != nil {
		hash := metainfo.NewHashFromHex(key)
		pc := m.pieceCompletion
		readErrs := map[int]error{}
		target := torrentFiles{
			protected: newPathGuard(m.volumesRoot, m.protectedRoots),
			savePath:  activePath(pending.DownloadPath, pending.SavePath),
			info:      info,
			infoHash:  key,
			opened:    opened,
			pieceDone: func(i int) bool {
				c, err := pc.Get(metainfo.PieceKey{InfoHash: hash, Index: i})
				if err != nil {
					readErrs[i] = err
				}
				return err == nil && c.Ok && c.Complete
			},
			pieceErr: func(i int) error { return readErrs[i] },
		}
		plan := planTrash(target, others, m.logger)
		resp.TrashFiles = plan.files
		resp.TrashDirs = plan.dirs
		resp.FilesError = plan.userMessage()
	}
	return resp, nil
}

func buildTorrentModel(e *entry) model.Torrent {
	return buildTorrentModelWithStats(e, e.t.Stats())
}

func buildTorrentModelWithStats(e *entry, stats torrent.TorrentStats) model.Torrent {
	info := e.t.Info()
	hasMetadata := info != nil && e.metadataReady

	name := e.name
	if tName := e.t.Name(); tName != "" {
		name = tName
	}
	if name == "" {
		name = e.infoHash
	}

	var filesOut []model.TorrentFile
	var totalBytes, downloadedBytes int64
	if hasMetadata {
		tFiles := e.t.Files()
		filesOut = make([]model.TorrentFile, 0, len(tFiles))
		progress := e.selectedProgress
		if progress != nil {
			progress.refresh(e)
		}
		for i, f := range tFiles {
			length := f.Length()
			var completed int64
			if progress != nil {
				completed = progress.completedFileBytes(i)
			} else {
				completed = min(max(f.BytesCompleted(), 0), length)
			}
			sel := !e.awaitingSelection && isFileSelected(e.selectedFiles, i)
			if sel && e.move != nil {
				completed = length
			}
			fProg := 1.0
			if length > 0 {
				fProg = float64(completed) / float64(length)
			}
			if sel {
				totalBytes += length
				downloadedBytes += completed
			}
			filesOut = append(filesOut, model.TorrentFile{
				Index:          i,
				Path:           f.DisplayPath(),
				Length:         length,
				CompletedBytes: completed,
				Progress:       fProg,
				Selected:       sel,
				Priority:       filePriority(e.filePriorities, i),
			})
		}
	} else {
		filesOut = []model.TorrentFile{}
	}

	progress := 0.0
	if totalBytes > 0 {
		progress = float64(downloadedBytes) / float64(totalBytes)
		if progress > 1.0 {
			progress = 1.0
		}
	}
	isCompleted := e.downloadPath == "" && !e.verifyLocation && hasMetadata && e.sequence == nil &&
		e.selectedFileCount > 0 && downloadedBytes >= totalBytes
	if isCompleted && totalBytes == 0 {
		progress = 1
	}

	var status model.TorrentStatus
	switch {
	case e.verifying:
		status = model.StatusVerifying
		progress = e.verifyProgress
	case e.err != nil:
		status = model.StatusError
	case e.moving:
		status = model.StatusMoving
	case e.awaitingSelection && hasMetadata:
		status = model.StatusAwaitingSelection
	case e.awaitingSelection:
		status = model.StatusMetadata
	case e.paused:
		status = model.StatusPaused
	case !hasMetadata:
		status = model.StatusMetadata
	case isCompleted:
		status = model.StatusSeeding
	default:
		status = model.StatusDownloading
	}

	var eta *int64
	if !e.paused && !e.verifying && !e.moving && e.err == nil && hasMetadata && !isCompleted && e.downloadSpeed > 0 && totalBytes > downloadedBytes {
		remaining := totalBytes - downloadedBytes
		secs := remaining / e.downloadSpeed
		eta = &secs
	}

	downSpeed := e.downloadSpeed
	upSpeed := e.uploadSpeed
	if e.paused || e.verifying || e.err != nil {
		downSpeed = 0
		upSpeed = 0
	}

	receivedBytes, sentBytes := entryTransferTotals(e, stats)
	ratio := computeTorrentRatio(sentBytes, receivedBytes, downloadedBytes)
	var errCopy *model.TorrentError
	lastKnownPath := e.activePath()
	if e.err != nil {
		cp := *e.err
		cp.Path = e.errorPath()
		lastKnownPath = cp.Path
		errCopy = &cp
	}

	return model.Torrent{
		InfoHash:          e.infoHash,
		Name:              name,
		Status:            status,
		Error:             errCopy,
		IsCompleted:       isCompleted,
		Progress:          progress,
		TotalBytes:        totalBytes,
		DownloadedBytes:   downloadedBytes,
		ReceivedBytes:     receivedBytes,
		SentBytes:         sentBytes,
		Ratio:             ratio,
		Returned:          e.returned,
		ReturnedAt:        returnedTimestamp(e),
		DownloadSpeed:     downSpeed,
		UploadSpeed:       upSpeed,
		ETASeconds:        eta,
		ActivePeers:       stats.ActivePeers,
		TotalPeers:        stats.TotalPeers,
		SavePath:          e.savePath,
		LastKnownPath:     lastKnownPath,
		DownloadPath:      e.downloadPath,
		AwaitingSelection: e.awaitingSelection,
		Sequential:        e.sequential,
		AddedAt:           e.addedAt.UTC().Format(time.RFC3339),
		HasMetadata:       hasMetadata,
		Files:             filesOut,
	}
}

// writePrivateFile grava com 0600. Apaga antes um temporário que tenha sobrado,
// porque WriteFile mantém a permissão de um arquivo que já existe.
func writePrivateFile(path string, data []byte) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return os.WriteFile(path, data, 0o600)
}

func (m *Manager) torrentCachePath(infoHash string) string {
	return filepath.Join(m.torrentsDir, infoHash+".torrent")
}

func (m *Manager) writeTorrentCache(infoHash string, data []byte) error {
	p := m.torrentCachePath(infoHash)
	tmp := p + ".tmp"
	if err := writePrivateFile(tmp, data); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

// Roda sozinho: timer unico de 300 ms para agrupar gravacoes seguidas no state.json
// (por exemplo varios cliques na selecao de arquivos) em uma unica troca atomica.
// So agenda quando o estado muda e e descarregado no Close().
func (m *Manager) scheduleSaveLocked() {
	if m.restoring {
		m.saveAfterRestore = true
		return
	}
	if m.ctx.Err() != nil {
		return
	}
	m.cancelActionSaveLocked()
	// Roda sozinho: agrupa ações próximas e grava após 300 ms, com ou sem janela aberta.
	var timer *time.Timer
	timer = time.AfterFunc(stateSaveDebounce, func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.saveTimer != timer {
			return
		}
		m.saveTimer = nil
		if err := m.saveStateLocked(); err != nil {
			m.logger.Printf("warning: failed persisting debounced state: %v", err)
			m.scheduleFinalCounterSaveLocked()
		}
	})
	m.saveTimer = timer
}

func (m *Manager) cancelActionSaveLocked() {
	if m.saveTimer != nil {
		m.saveTimer.Stop()
		m.saveTimer = nil
	}
}

func (m *Manager) buildAndTrackTorrentLocked(e *entry, now time.Time) model.Torrent {
	tm := buildTorrentModel(e)
	if !e.returned && tm.Ratio >= 1.0 {
		m.markReturnedLocked(e, now)
		tm.Returned = true
		tm.ReturnedAt = returnedTimestamp(e)
	}
	return tm
}

func (m *Manager) markReturnedLocked(e *entry, now time.Time) {
	timestamp := now.UTC()
	e.returned = true
	e.returnedAt = &timestamp
	m.scheduleSaveLocked()
	m.broadcastReturned(model.ReturnedEvent{InfoHash: e.infoHash, Name: entryDisplayName(e)})
}

func returnedTimestamp(e *entry) *string {
	if e.returnedAt == nil {
		return nil
	}
	timestamp := e.returnedAt.UTC().Format(time.RFC3339)
	return &timestamp
}

func entryTransferTotals(e *entry, stats torrent.TorrentStats) (received, sent int64) {
	sessionRec := stats.BytesReadUsefulData.Int64()
	if sessionRec < 0 {
		sessionRec = 0
	}
	sessionSent := stats.BytesWrittenData.Int64()
	if sessionSent < 0 {
		sessionSent = 0
	}
	return e.baseReceivedBytes + sessionRec, e.baseSentBytes + sessionSent
}

func computeTorrentRatio(sentBytes, receivedBytes, downloadedBytes int64) float64 {
	denom := max(receivedBytes, downloadedBytes)
	if denom <= 0 {
		return 0
	}
	return float64(sentBytes) / float64(denom)
}

func (m *Manager) maybeFlushCountersLocked(now time.Time) {
	if m.saveTimer != nil || m.counterFlushInterval <= 0 {
		return
	}
	if now.Sub(m.lastCounterSaveAt) < m.counterFlushInterval {
		return
	}
	m.flushCountersLocked(m.totalTransferLocked())
}

func (m *Manager) totalTransferLocked() int64 {
	total := m.archivedReceivedBytes + m.archivedSentBytes
	for _, pending := range m.pendingRemovals {
		total += pending.ReceivedBytes + pending.SentBytes
	}
	for _, e := range m.entries {
		rec, sent := entryTransferTotals(e, e.t.Stats())
		total += rec + sent
	}
	return total
}

func (m *Manager) flushCountersLocked(total int64) {
	if total == m.lastSavedTotalTransfer {
		return
	}
	if err := m.saveStateLocked(); err != nil {
		m.logger.Printf("warning: failed periodic counter flush: %v", err)
		m.lastCounterSaveAt = time.Now()
		if m.tickerCancel == nil || m.tickerStopping {
			m.scheduleFinalCounterSaveLocked()
		}
	}
}

func (m *Manager) cancelCounterSaveLocked() {
	if m.counterSaveTimer != nil {
		m.counterSaveTimer.Stop()
		m.counterSaveTimer = nil
	}
}

func (m *Manager) scheduleFinalCounterSaveLocked() {
	if m.ctx.Err() != nil || m.counterSaveTimer != nil ||
		m.totalTransferLocked() == m.lastSavedTotalTransfer {
		return
	}
	delay := time.Until(m.lastCounterSaveAt.Add(m.counterFlushInterval))
	// Roda sozinho: grava os contadores uma vez após parar o sampler, com ou sem janela aberta.
	var timer *time.Timer
	timer = time.AfterFunc(max(delay, 0), func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.counterSaveTimer != timer {
			return
		}
		m.counterSaveTimer = nil
		m.maybeFlushCountersLocked(time.Now())
	})
	m.counterSaveTimer = timer
}

func persistedTorrent(e *entry) model.PersistedTorrent {
	rec, sent := entryTransferTotals(e, e.t.Stats())
	return model.PersistedTorrent{
		InfoHash:          e.infoHash,
		Name:              e.name,
		MagnetURI:         e.magnetURI,
		HasTorrentFile:    e.hasTorrent,
		SavePath:          e.savePath,
		DownloadPath:      e.downloadPath,
		AwaitingSelection: e.awaitingSelection,
		Sequential:        e.sequential,
		Order:             e.fileOrder,
		Move:              e.move,
		ErrorPath:         e.errorPath(),
		VerifyLocation:    e.verifyLocation,
		PrivateDirectory:  e.privateDirectory,
		WaitingDirectory:  e.waitingDirectory,
		Paused:            e.paused,
		AddedAt:           e.addedAt,
		SelectedFiles:     copySelectedMap(e.selectedFiles),
		FilePriorities:    copyPriorityMap(e.filePriorities),
		ReceivedBytes:     rec,
		SentBytes:         sent,
		Returned:          e.returned,
		ReturnedAt:        copyTimePtr(e.returnedAt),
	}
}

func (m *Manager) saveStateLocked() error {
	torrents := make([]model.PersistedTorrent, 0, len(m.entries)+len(m.pendingRemovals))
	totalTransfer := m.archivedReceivedBytes + m.archivedSentBytes
	for _, pending := range m.pendingRemovals {
		totalTransfer += pending.ReceivedBytes + pending.SentBytes
		torrents = append(torrents, pending)
	}
	for _, e := range m.entries {
		saved := persistedTorrent(e)
		totalTransfer += saved.ReceivedBytes + saved.SentBytes
		torrents = append(torrents, saved)
	}
	sort.Slice(torrents, func(i, j int) bool {
		if torrents[i].AddedAt.Equal(torrents[j].AddedAt) {
			return torrents[i].InfoHash < torrents[j].InfoHash
		}
		return torrents[i].AddedAt.Before(torrents[j].AddedAt)
	})

	lightDown := m.lightDownloadLimit
	lightUp := m.lightUploadLimit
	state := model.PersistedState{
		DefaultSavePath:       m.defaultSavePath,
		IncompletePath:        m.incompletePath,
		UseIncompletePath:     &m.useIncompletePath,
		DownloadLimit:         m.downloadLimit,
		UploadLimit:           m.uploadLimit,
		LightMode:             m.lightMode,
		LightDownloadLimit:    &lightDown,
		LightUploadLimit:      &lightUp,
		ArchivedReceivedBytes: m.archivedReceivedBytes,
		ArchivedSentBytes:     m.archivedSentBytes,
		Torrents:              torrents,
	}
	if m.persistListenPort {
		state.ListenPort = m.listenPort
	}
	raw, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return err
	}
	tmp := m.statePath + ".tmp"
	if err := writePrivateFile(tmp, raw); err != nil {
		return err
	}
	if err := os.Rename(tmp, m.statePath); err != nil {
		return err
	}
	m.cancelActionSaveLocked()
	m.cancelCounterSaveLocked()
	m.lastCounterSaveAt = time.Now()
	m.lastSavedTotalTransfer = totalTransfer
	return nil
}

func (m *Manager) loadState() error {
	raw, err := os.ReadFile(m.statePath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}

	var state model.PersistedState
	if err := json.Unmarshal(raw, &state); err != nil {
		return err
	}

	limitsChanged := false
	restoreLimit := func(saved int64, limit *int64) {
		if saved >= 0 {
			*limit = normalizeRateLimit(saved)
			limitsChanged = limitsChanged || *limit != saved
		}
	}
	m.mu.Lock()
	m.archivedReceivedBytes = state.ArchivedReceivedBytes
	m.archivedSentBytes = state.ArchivedSentBytes
	restoreLimit(state.DownloadLimit, &m.downloadLimit)
	restoreLimit(state.UploadLimit, &m.uploadLimit)
	m.lightMode = state.LightMode
	if state.LightDownloadLimit != nil {
		restoreLimit(*state.LightDownloadLimit, &m.lightDownloadLimit)
	}
	if state.LightUploadLimit != nil {
		restoreLimit(*state.LightUploadLimit, &m.lightUploadLimit)
	}
	m.applyRateLimitersLocked()
	if state.IncompletePath != "" {
		m.incompletePath = state.IncompletePath
	}
	if state.UseIncompletePath != nil {
		m.useIncompletePath = *state.UseIncompletePath
	}
	if state.DefaultSavePath != "" {
		if abs, err := filepath.Abs(strings.TrimSpace(state.DefaultSavePath)); err == nil {
			m.defaultSavePath = filepath.Clean(abs)
		}
	}
	m.mu.Unlock()

	for _, pt := range state.Torrents {
		if err := m.restoreTorrent(pt); err != nil {
			m.logger.Printf("warning: failed restoring torrent %s: %v", pt.InfoHash, err)
		}
	}
	if limitsChanged {
		m.mu.Lock()
		m.scheduleSaveLocked()
		m.mu.Unlock()
	}
	return nil
}

func (m *Manager) restoreTorrent(pt model.PersistedTorrent) error {
	var spec *torrent.TorrentSpec
	var rawTorrent []byte

	if pt.HasTorrentFile {
		cachePath := m.torrentCachePath(strings.ToLower(pt.InfoHash))
		if data, err := os.ReadFile(cachePath); err == nil {
			if mi, err := metainfo.Load(bytes.NewReader(data)); err == nil {
				if s, err := torrent.TorrentSpecFromMetaInfoErr(mi); err == nil {
					spec = s
					rawTorrent = data
				}
			}
		}
	}

	if spec == nil && pt.MagnetURI != "" {
		s, err := torrent.TorrentSpecFromMagnetUri(pt.MagnetURI)
		if err != nil {
			return err
		}
		spec = s
	}

	if spec == nil {
		return errors.New("neither cached .torrent nor magnet URI available")
	}

	if pt.AddedAt.IsZero() {
		pt.AddedAt = time.Now().UTC()
	}
	_, err := m.addSpec(spec, rawTorrent, pt, true)
	return err
}

func (m *Manager) handleStorageError(source *managedStorage, storageErr error) {
	if storageErr == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	e, ok := m.entries[source.infoHash]
	if !ok || e.storageRef != source || e.moving || e.awaitingSelection || e.paused || e.verifying || e.err != nil {
		return
	}
	e.err = classifyStorageError(m.volumesRoot, e.activePath(), storageErr)
	e.downloadSpeed = 0
	e.uploadSpeed = 0
	e.t.DisallowDataDownload()
	e.t.DisallowDataUpload()
	applyFilePriorities(e)
	m.emitSnapshotIfSubscribedLocked()
	m.syncCompletionWatchersLocked()
}

func prepareTorrentSavePath(volumesRoot string, protected []string, targetDir string, customPath, fromRestore bool) (string, *model.TorrentError, bool, error) {
	trimmed := strings.TrimSpace(targetDir)
	if trimmed == "" {
		return "", nil, false, errors.New("path cannot be empty")
	}
	abs, err := filepath.Abs(trimmed)
	if err != nil {
		return "", nil, false, err
	}
	cleaned := filepath.Clean(abs)
	if fromRestore {
		return cleaned, checkSavePath(volumesRoot, cleaned), false, nil
	}
	if insideProtected(cleaned, protected) {
		return "", nil, false, errors.New(protectedPathMessage)
	}
	// Um componente inválido pode ser a própria entrada em /Volumes.
	// Preserve a causa antes de classificar um disco como indisponível.
	info, statErr := os.Stat(cleaned)
	if isPermanentPathError(statErr) {
		return "", nil, false, fmt.Errorf("invalid path: %w", statErr)
	}
	if statErr == nil && !info.IsDir() {
		return "", nil, false, errors.New("path is not a directory")
	}
	if volErr := checkVolumePath(volumesRoot, cleaned); volErr != nil {
		return cleaned, volErr, false, nil
	}
	if !customPath {
		return cleaned, checkSavePath(volumesRoot, cleaned), false, nil
	}
	if statErr == nil {
		return cleaned, nil, false, nil
	}
	if !errors.Is(statErr, os.ErrNotExist) {
		return cleaned, checkSavePath(volumesRoot, cleaned), false, nil
	}
	parent := filepath.Dir(cleaned)
	pInfo, pErr := os.Stat(parent)
	if isPermanentPathError(pErr) {
		return "", nil, false, fmt.Errorf("invalid path: %w", pErr)
	}
	if pErr != nil && !errors.Is(pErr, os.ErrNotExist) {
		return cleaned, &model.TorrentError{
			Code:    model.TorrentErrorOther,
			Message: fmt.Sprintf("Não foi possível acessar a pasta acima do destino: %v", pErr),
		}, false, nil
	}
	if pErr == nil && pInfo.IsDir() {
		if mkErr := os.Mkdir(cleaned, 0o755); mkErr != nil {
			if isPermanentPathError(mkErr) {
				return "", nil, false, fmt.Errorf("invalid path: %w", mkErr)
			}
			return cleaned, &model.TorrentError{
				Code:    model.TorrentErrorOther,
				Message: fmt.Sprintf("Não foi possível criar a pasta de destino: %v", mkErr),
			}, false, nil
		}
		return cleaned, nil, true, nil
	}
	return cleaned, &model.TorrentError{
		Code:    model.TorrentErrorMissingFolder,
		Message: "A pasta de destino deste torrent não foi encontrada.",
	}, false, nil
}

// checkVolumePath reconhece o volume pela identidade da raiz dos volumes, em
// qualquer grafia do caminho (link, maiúsculas, firmlink do APFS). Na pasta
// de volumes do sistema, uma pasta que sobrou no ponto de montagem não conta
// como disco: o volume precisa estar montado, em outro dispositivo.
func checkVolumePath(volumesRoot, savePath string) *model.TorrentError {
	return newPathGuard(volumesRoot, nil).checkVolume(savePath)
}

func checkSavePath(volumesRoot, savePath string) *model.TorrentError {
	if volErr := checkVolumePath(volumesRoot, savePath); volErr != nil {
		return volErr
	}
	info, err := os.Stat(filepath.Clean(savePath))
	if err != nil {
		if os.IsNotExist(err) {
			return &model.TorrentError{
				Code:    model.TorrentErrorMissingFolder,
				Message: "A pasta de destino deste torrent não foi encontrada.",
			}
		}
		return &model.TorrentError{
			Code:    model.TorrentErrorOther,
			Message: fmt.Sprintf("Não foi possível acessar a pasta de destino: %v", err),
		}
	}
	if !info.IsDir() {
		return &model.TorrentError{
			Code:    model.TorrentErrorOther,
			Message: "A pasta de destino configurada não é uma pasta válida.",
		}
	}
	return nil
}

func classifyStorageError(volumesRoot, savePath string, err error) *model.TorrentError {
	if errors.Is(err, syscall.ENOSPC) || errors.Is(err, syscall.EDQUOT) {
		return &model.TorrentError{
			Code:    model.TorrentErrorDiskFull,
			Message: "Sem espaço livre no disco de destino.",
		}
	}
	if pathErr := checkSavePath(volumesRoot, savePath); pathErr != nil {
		return pathErr
	}
	return &model.TorrentError{
		Code:    model.TorrentErrorOther,
		Message: fmt.Sprintf("Erro ao gravar ou ler os arquivos do torrent: %v", err),
	}
}

func copyPriorityMap(src map[int]model.FilePriority) map[int]model.FilePriority {
	if src == nil {
		return nil
	}
	dst := make(map[int]model.FilePriority, len(src))
	for k, v := range src {
		dst[k] = v
	}
	return dst
}

func copyTimePtr(src *time.Time) *time.Time {
	if src == nil {
		return nil
	}
	v := src.UTC()
	return &v
}

func copySelectedMap(src map[int]bool) map[int]bool {
	if src == nil {
		return nil
	}
	dst := make(map[int]bool, len(src))
	for k, v := range src {
		dst[k] = v
	}
	return dst
}

func checkStoragePaths(volumesRoot string, protected []string, savePath string, info *metainfo.Info, hash string) error {
	if pathErr := checkSavePath(volumesRoot, savePath); pathErr != nil {
		return &destinationError{te: errorAt(pathErr, savePath)}
	}
	// Cada arquivo e o parcial dele, que o storage abre para escrita,
	// precisam cair fora das pastas do Maré e num volume montado.
	guard := newPathGuard(volumesRoot, protected)
	realBase := resolvePath(savePath)
	// O nome do arquivo único sem nome usável vem do hash que a
	// biblioteca passa ao storage, que pode não ser o da fila.
	files, err := (torrentFiles{savePath: savePath, info: info, infoHash: hash}).files()
	if err != nil {
		return err
	}
	for _, f := range files {
		p := f.path
		for _, c := range []string{p, p + ".part"} {
			if guard.insideProtected(c) {
				return errProtectedPath
			}
			// A mesma regra da biblioteca na abertura (nenhum link leva
			// para fora do destino), repetida aqui para valer também
			// ao retomar um storage já aberto.
			if !within(realBase, resolvePath(c)) {
				return errOutsideDestination
			}
			fi, statErr := os.Stat(c)
			if isPermanentPathError(statErr) {
				return statErr
			}
			if statErr == nil && hasSharedInode(fi) {
				return errSharedInode
			}
			if volErr := guard.checkVolume(c); volErr != nil {
				return &destinationError{te: errorAt(volErr, savePath)}
			}
		}
	}
	return nil
}

func (m *Manager) bindWriteErrors(t *torrent.Torrent, managedStor *managedStorage) {
	t.SetOnWriteChunkError(func(writeErr error) {
		// A biblioteca devolve o bloco à fila antes de chamar este callback.
		var failedPiece *pieceWriteError
		if changes := managedStor.pieceChanges.Load(); changes != nil && errors.As(writeErr, &failedPiece) {
			changes.add(failedPiece.index)
		}
		m.handleStorageError(managedStor, writeErr)
	})
}
