package manager

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math/rand/v2"
	"net"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/anacrolix/torrent"
	"github.com/anacrolix/torrent/metainfo"
	"github.com/anacrolix/torrent/storage"
	"golang.org/x/time/rate"

	"correnteza/engine/internal/model"
)

var (
	ErrNotFound       = errors.New("torrent not found")
	ErrBadRequest     = errors.New("bad request")
	ErrNoMetadata     = errors.New("torrent metadata not yet available")
	ErrInvalidIndices = errors.New("invalid file index")
)

const (
	stateSaveDebounce        = 300 * time.Millisecond
	counterFlushInterval     = 5 * time.Minute
	minFixedListenPort       = 49152
	maxFixedListenPort       = 65535
	minRateBurst             = 64 << 10
	maxRateBurst             = 256 << 10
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
	t              *torrent.Torrent
	infoHash       string
	name           string
	magnetURI      string
	hasTorrent     bool
	savePath       string
	paused         bool
	wasCompleted   bool
	cancelWatch    context.CancelFunc
	addedAt        time.Time
	selectedFiles  map[int]bool
	filePriorities map[int]model.FilePriority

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
	DefaultSavePath      string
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
	mu                sync.Mutex
	client            *torrent.Client
	pieceCompletion   storage.PieceCompletion
	dataDir           string
	torrentsDir       string
	statePath         string
	defaultSavePath   string
	volumesRoot       string
	wrapStorage       func(storage.ClientImplCloser) storage.ClientImplCloser
	persistListenPort bool
	listenPort        int
	logger            *log.Logger

	downloadLimit      int64
	uploadLimit        int64
	lightMode          bool
	lightDownloadLimit int64
	lightUploadLimit   int64

	// queueMu serializes add/remove/close across library calls without holding mu during Drop.
	queueMu         sync.Mutex
	entries         map[string]*entry
	pendingRemovals map[string]model.PersistedTorrent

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
	fullSubscribers      map[chan model.SSEEvent]struct{}
	lifecycleSubscribers map[chan model.SSEEvent]struct{}
	sseStopped           bool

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
	if err := os.MkdirAll(torrentsDir, 0o755); err != nil {
		return nil, fmt.Errorf("create data directories: %w", err)
	}

	pc, err := storage.NewDefaultPieceCompletionForDir(absDataDir)
	if err != nil {
		return nil, fmt.Errorf("open piece completion db: %w", err)
	}

	defaultSave := resolveInitialSavePath(absDataDir, opts.DefaultSavePath)
	statePath := filepath.Join(absDataDir, "state.json")

	client, persistedPort, needsSavePort, err := openTorrentClient(absDataDir, defaultSave, statePath, opts, pc, logger)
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
	volumesRoot := opts.VolumesRoot
	if strings.TrimSpace(volumesRoot) == "" {
		volumesRoot = "/Volumes"
	}
	volumesRoot = filepath.Clean(volumesRoot)
	idleZeroThreshold := opts.IdleZeroThreshold
	if idleZeroThreshold <= 0 {
		idleZeroThreshold = defaultIdleZeroThreshold
	}

	ctx, cancel := context.WithCancel(context.Background())
	m := &Manager{
		client:               client,
		pieceCompletion:      pc,
		dataDir:              absDataDir,
		torrentsDir:          torrentsDir,
		statePath:            statePath,
		defaultSavePath:      defaultSave,
		volumesRoot:          volumesRoot,
		wrapStorage:          opts.WrapStorage,
		persistListenPort:    opts.PersistListenPort && opts.ListenPort == 0,
		listenPort:           persistedPort,
		logger:               logger,
		lightDownloadLimit:   model.DefaultLightDownloadLimit,
		lightUploadLimit:     model.DefaultLightUploadLimit,
		entries:              make(map[string]*entry),
		pendingRemovals:      make(map[string]model.PersistedTorrent),
		counterFlushInterval: flushInterval,
		lastCounterSaveAt:    time.Now(),
		tickerInterval:       interval,
		idleZeroThreshold:    idleZeroThreshold,
		fullSubscribers:      make(map[chan model.SSEEvent]struct{}),
		lifecycleSubscribers: make(map[chan model.SSEEvent]struct{}),
		ctx:                  ctx,
		cancel:               cancel,
	}

	if err := m.loadState(); err != nil {
		logger.Printf("warning: failed to load persisted state: %v", err)
	}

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
		cfg.DownloadRateLimiter = rate.NewLimiter(rate.Inf, maxRateBurst)
		cfg.UploadRateLimiter = rate.NewLimiter(rate.Inf, cfg.MaxAllocPeerRequestDataPerConn)
		cfg.DynamicRateLimits = true
		return cfg
	}

	if !opts.PersistListenPort || opts.ListenPort != 0 {
		client, err := torrent.NewClient(newConfig(opts.ListenPort))
		if err != nil {
			return nil, 0, false, err
		}
		return client, 0, false, nil
	}

	savedPort := readSavedListenPort(statePath)
	if savedPort >= minFixedListenPort && savedPort <= maxFixedListenPort {
		client, err := torrent.NewClient(newConfig(savedPort))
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
		client, err := torrent.NewClient(newConfig(port))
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

func resolveInitialSavePath(dataDir, requested string) string {
	if strings.TrimSpace(requested) != "" {
		if cleaned, err := validateAndEnsureDir(requested); err == nil {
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

func (m *Manager) storageFor(infoHash, savePath string) *managedStorage {
	base := storage.NewFileOpts(storage.NewFileClientOpts{
		ClientBaseDir:   savePath,
		PieceCompletion: nonClosingPieceCompletion{m.pieceCompletion},
	})
	var inner storage.ClientImplCloser = base
	if m.wrapStorage != nil {
		inner = m.wrapStorage(base)
	}
	return &managedStorage{
		inner:      inner,
		infoHash:   infoHash,
		onIOErr:    m.handleStorageError,
		onActivity: m.onStorageActivity,
	}
}

type managedStorage struct {
	inner      storage.ClientImplCloser
	infoHash   string
	onIOErr    func(infoHash string, err error, isWrite bool)
	onActivity func()

	mu       sync.Mutex
	torrents []*managedTorrent
}

func (s *managedStorage) Close() error {
	return s.inner.Close()
}

func (s *managedStorage) OpenTorrent(ctx context.Context, info *metainfo.Info, infoHash metainfo.Hash) (storage.TorrentImpl, error) {
	mt := &managedTorrent{
		openFn: func() (storage.TorrentImpl, error) {
			return s.inner.OpenTorrent(ctx, info, infoHash)
		},
		infoHash:   s.infoHash,
		onIOErr:    s.onIOErr,
		onActivity: s.onActivity,
	}
	if err := mt.tryOpen(); err != nil {
		mt.lastOpenErr = err
	}
	s.mu.Lock()
	s.torrents = append(s.torrents, mt)
	s.mu.Unlock()
	return storage.TorrentImpl{
		Piece:        mt.Piece,
		Close:        mt.Close,
		CloseWriters: mt.CloseWriters,
	}, nil
}

func (s *managedStorage) ensureOpen() error {
	s.mu.Lock()
	list := append([]*managedTorrent(nil), s.torrents...)
	s.mu.Unlock()
	for _, mt := range list {
		if err := mt.tryOpen(); err != nil {
			return err
		}
	}
	return nil
}

type managedTorrent struct {
	mu          sync.Mutex
	openFn      func() (storage.TorrentImpl, error)
	opened      bool
	inner       storage.TorrentImpl
	lastOpenErr error
	infoHash    string
	onIOErr     func(infoHash string, err error, isWrite bool)
	onActivity  func()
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

func (mt *managedTorrent) wrapPiece(p storage.PieceImpl) storage.PieceImpl {
	mp := &managedPiece{
		PieceImpl:  p,
		infoHash:   mt.infoHash,
		onIOErr:    mt.onIOErr,
		onActivity: mt.onActivity,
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
	return mt.wrapPiece(ti.Piece(p))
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
	infoHash   string
	onIOErr    func(infoHash string, err error, isWrite bool)
	onActivity func()
}

func (mp *managedPiece) ReadAt(p []byte, off int64) (int, error) {
	if mp.onActivity != nil {
		mp.onActivity()
	}
	n, err := mp.PieceImpl.ReadAt(p, off)
	if err != nil && !errors.Is(err, io.EOF) && mp.onIOErr != nil {
		mp.onIOErr(mp.infoHash, err, false)
	}
	return n, err
}

func (mp *managedPiece) WriteAt(p []byte, off int64) (int, error) {
	if mp.onActivity != nil {
		mp.onActivity()
	}
	n, err := mp.PieceImpl.WriteAt(p, off)
	if err != nil && mp.onIOErr != nil {
		mp.onIOErr(mp.infoHash, err, true)
	}
	return n, err
}

type managedPieceWriterTo struct {
	*managedPiece
}

func (mp *managedPieceWriterTo) WriteTo(w io.Writer) (int64, error) {
	if mp.onActivity != nil {
		mp.onActivity()
	}
	n, err := mp.PieceImpl.(io.WriterTo).WriteTo(w)
	if err != nil && !errors.Is(err, io.EOF) && mp.onIOErr != nil {
		mp.onIOErr(mp.infoHash, err, false)
	}
	return n, err
}

type unopenedPiece struct {
	err      error
	infoHash string
	onIOErr  func(infoHash string, err error, isWrite bool)
}

func (u *unopenedPiece) ReadAt([]byte, int64) (int, error) {
	if u.onIOErr != nil {
		u.onIOErr(u.infoHash, u.err, false)
	}
	return 0, u.err
}

func (u *unopenedPiece) WriteAt([]byte, int64) (int, error) {
	if u.onIOErr != nil {
		u.onIOErr(u.infoHash, u.err, true)
	}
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
	if m.saveTimer != nil {
		m.saveTimer.Stop()
		m.saveTimer = nil
	}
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

// StopSSE closes all active SSE subscriber channels cleanly.
func (m *Manager) StopSSE() {
	m.sseMu.Lock()
	if m.sseStopped {
		m.sseMu.Unlock()
		return
	}
	m.sseStopped = true
	for ch := range m.fullSubscribers {
		close(ch)
		delete(m.fullSubscribers, ch)
	}
	for ch := range m.lifecycleSubscribers {
		close(ch)
		delete(m.lifecycleSubscribers, ch)
	}
	m.sseMu.Unlock()

	m.mu.Lock()
	if m.tickerCancel != nil {
		m.tickerStopping = true
		m.tickerCancel()
	}
	m.syncCompletionWatchersLocked()
	m.mu.Unlock()
}

// Subscribe returns a full event stream channel (snapshot and returned events)
// and an unsubscribe cleanup function.
func (m *Manager) Subscribe() (<-chan model.SSEEvent, func()) {
	ch := make(chan model.SSEEvent, 8)
	m.sseMu.Lock()
	if m.sseStopped {
		m.sseMu.Unlock()
		close(ch)
		return ch, func() {}
	}
	m.fullSubscribers[ch] = struct{}{}
	m.sseMu.Unlock()

	m.mu.Lock()
	snap := m.sampleAndBuildSnapshotLocked(time.Now().UTC(), false)
	m.syncTickerLocked()
	m.sseMu.Lock()
	if _, subscribed := m.fullSubscribers[ch]; subscribed {
		select {
		case ch <- model.SSEEvent{Name: "snapshot", Data: snap}:
		default:
		}
	}
	m.sseMu.Unlock()
	m.mu.Unlock()

	return ch, func() {
		m.sseMu.Lock()
		if _, ok := m.fullSubscribers[ch]; ok {
			delete(m.fullSubscribers, ch)
			close(ch)
		}
		m.sseMu.Unlock()

		m.mu.Lock()
		m.syncTickerLocked()
		m.mu.Unlock()
	}
}

// SubscribeLifecycle returns a lifecycle event channel (completed and returned events)
// for closed-window notifications.
func (m *Manager) SubscribeLifecycle() (<-chan model.SSEEvent, func()) {
	ch := make(chan model.SSEEvent, 8)
	m.sseMu.Lock()
	if m.sseStopped {
		m.sseMu.Unlock()
		close(ch)
		return ch, func() {}
	}
	m.lifecycleSubscribers[ch] = struct{}{}
	m.sseMu.Unlock()

	m.mu.Lock()
	m.syncCompletionWatchersLocked()
	m.mu.Unlock()

	return ch, func() {
		m.sseMu.Lock()
		if _, ok := m.lifecycleSubscribers[ch]; ok {
			delete(m.lifecycleSubscribers, ch)
			close(ch)
		}
		m.sseMu.Unlock()

		m.mu.Lock()
		m.syncCompletionWatchersLocked()
		m.mu.Unlock()
	}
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
	if !m.needsCompletionWatchLocked() {
		for _, e := range m.entries {
			if e.cancelWatch != nil {
				e.cancelWatch()
				e.cancelWatch = nil
			}
		}
		return
	}

	for _, e := range m.entries {
		if e.t.Info() == nil || e.paused || e.err != nil || e.verifying || e.wasCompleted {
			if e.cancelWatch != nil {
				e.cancelWatch()
				e.cancelWatch = nil
			}
			continue
		}
		if isEntryCompleted(e) {
			e.wasCompleted = true
			if e.cancelWatch != nil {
				e.cancelWatch()
				e.cancelWatch = nil
			}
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

func (m *Manager) hasTransferWorkLocked() (needsSampler bool, onlySeedingWithPeers bool, hasVerifying bool) {
	var seedingWithPeers bool
	var wakeableSeeding bool
	for _, e := range m.entries {
		if e.verifying {
			hasVerifying = true
		}
		if e.paused || e.err != nil {
			continue
		}
		if e.t.Info() == nil {
			return true, false, hasVerifying
		}
		tm := buildTorrentModel(e)
		if !tm.IsCompleted {
			return true, false, hasVerifying
		}
		wakeableSeeding = true
		if tm.ActivePeers > 0 {
			seedingWithPeers = true
		}
	}
	if seedingWithPeers && !m.samplerIdlePaused {
		return true, true, hasVerifying
	}
	if hasVerifying && m.hasFullSubscribers() {
		return true, false, true
	}
	if wakeableSeeding {
		m.activityArmed.Store(true)
	}
	return false, seedingWithPeers, hasVerifying
}

// syncTickerLocked starts or stops the unified 1-second sampler/snapshot loop.
// Sampling runs whenever there is active transfer (downloading, fetching metadata,
// or seeding with peers unless paused after consecutive zero ticks) regardless of
// whether a full SSE subscriber is connected. Snapshots are still built and sent
// only when full subscribers are connected.
func (m *Manager) syncTickerLocked() {
	shouldRun, _, _ := m.hasTransferWorkLocked()
	shouldRun = m.ctx.Err() == nil && shouldRun
	if shouldRun && m.tickerCancel == nil {
		m.activityArmed.Store(false)
		now := time.Now()
		for _, e := range m.entries {
			if e.lastSampleAt.IsZero() {
				stats := e.t.Stats()
				e.lastReadBytes = stats.BytesReadData.Int64()
				e.lastWrittenBytes = stats.BytesWrittenData.Int64()
				e.lastSampleAt = now
			} else if now.Sub(e.lastSampleAt) > 2*m.tickerInterval {
				// Cap stale idle gap so the first tick after wake reflects the new burst accurately.
				e.lastSampleAt = now.Add(-m.tickerInterval)
			}
		}
		tCtx, tCancel := context.WithCancel(m.ctx)
		m.tickerCancel = tCancel
		m.tickerStopping = false
		m.wg.Add(1)
		go m.samplerLoop(tCtx)
	} else if !shouldRun && m.tickerCancel != nil && !m.tickerStopping {
		m.tickerStopping = true
		m.tickerCancel()
		for _, e := range m.entries {
			e.downloadSpeed = 0
			e.uploadSpeed = 0
		}
	}
	m.syncCompletionWatchersLocked()
}

// Roda sozinho: laco unico de 1 s que alimenta o anel fixo de 600 amostras de
// velocidade (10 minutos) e emite event: snapshot somente quando ha inscrito em
// mode=full. Roda com ou sem janela aberta enquanto houver transferencia (torrent
// baixando, obtendo metadados ou semeando com peers). Quando esta apenas semeando
// com peers e registra 60 s seguidos em 0 B/s, desliga o timer e arma um load
// atomico no ReadAt/WriteAt/WriteTo do storage (custo zero sem transferencias e
// ~1 ns no caminho ativo), religando no primeiro pedido de pedaco ou nova acao.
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
		if shouldRun, _, _ := m.hasTransferWorkLocked(); m.ctx.Err() == nil && shouldRun {
			m.syncTickerLocked()
		} else {
			m.syncCompletionWatchersLocked()
		}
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
			shouldRun, onlySeeding, hasVerifying := m.hasTransferWorkLocked()
			if !shouldRun {
				for _, e := range m.entries {
					e.downloadSpeed = 0
					e.uploadSpeed = 0
				}
				m.mu.Unlock()
				return
			}

			snap, sample, emitSnap := m.sampleTickLocked(now, true)
			m.maybeFlushCountersLocked(now)

			if onlySeeding && !hasVerifying && sample.DownloadSpeed == 0 && sample.UploadSpeed == 0 {
				m.consecutiveZeroTicks++
				if m.consecutiveZeroTicks >= m.idleZeroThreshold {
					m.samplerIdlePaused = true
					m.activityArmed.Store(true)
					for _, e := range m.entries {
						e.downloadSpeed = 0
						e.uploadSpeed = 0
					}
					if emitSnap {
						snap = m.buildSnapshotLocked(now)
					}
					m.mu.Unlock()
					if emitSnap {
						m.broadcastSnapshot(snap)
					}
					return
				}
			} else {
				m.consecutiveZeroTicks = 0
			}

			m.mu.Unlock()
			if emitSnap {
				m.broadcastSnapshot(snap)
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
	now := time.Now().UTC()
	for _, e := range m.entries {
		_ = m.buildAndTrackTorrentLocked(e, now)
	}
	m.syncTickerLocked()
	if m.hasFullSubscribers() {
		m.broadcastSnapshot(m.buildSnapshotLocked(now))
	}
}

func (m *Manager) broadcastSnapshot(snap model.SnapshotEvent) {
	evt := model.SSEEvent{Name: "snapshot", Data: snap}
	m.sseMu.Lock()
	defer m.sseMu.Unlock()
	if m.sseStopped {
		return
	}
	for ch := range m.fullSubscribers {
		select {
		case ch <- evt:
		default:
			// Drop stale frame if slow consumer hasn't drained buffer.
		}
	}
}

func (m *Manager) broadcastCompleted(evt model.CompletedEvent) {
	sseEvt := model.SSEEvent{Name: "completed", Data: evt}
	m.sseMu.Lock()
	defer m.sseMu.Unlock()
	if m.sseStopped {
		return
	}
	for ch := range m.lifecycleSubscribers {
		select {
		case ch <- sseEvt:
		default:
		}
	}
}

func (m *Manager) broadcastReturned(evt model.ReturnedEvent) {
	sseEvt := model.SSEEvent{Name: "returned", Data: evt}
	m.sseMu.Lock()
	defer m.sseMu.Unlock()
	if m.sseStopped {
		return
	}
	for ch := range m.fullSubscribers {
		select {
		case ch <- sseEvt:
		default:
		}
	}
	for ch := range m.lifecycleSubscribers {
		select {
		case ch <- sseEvt:
		default:
		}
	}
}

func (m *Manager) emitSnapshotIfSubscribedLocked() {
	m.syncTickerLocked()
	if !m.hasFullSubscribers() {
		return
	}
	snap := m.buildSnapshotLocked(time.Now().UTC())
	m.broadcastSnapshot(snap)
}

func (m *Manager) sampleAndBuildSnapshotLocked(now time.Time, updateSpeeds bool) model.SnapshotEvent {
	snap, _, _ := m.sampleTickLocked(now, updateSpeeds)
	if !updateSpeeds {
		return m.buildSnapshotLocked(now)
	}
	return snap
}

func (m *Manager) sampleTickLocked(now time.Time, updateSpeeds bool) (model.SnapshotEvent, model.SpeedSample, bool) {
	var totalDown, totalUp int64
	if updateSpeeds {
		for _, e := range m.entries {
			stats := e.t.Stats()
			readBytes := stats.BytesReadData.Int64()
			writtenBytes := stats.BytesWrittenData.Int64()

			if e.paused || e.verifying || e.err != nil {
				e.downloadSpeed = 0
				e.uploadSpeed = 0
			} else if !e.lastSampleAt.IsZero() {
				elapsed := now.Sub(e.lastSampleAt).Seconds()
				if elapsed > 0.1 {
					dRead := readBytes - e.lastReadBytes
					dWrite := writtenBytes - e.lastWrittenBytes
					if dRead < 0 {
						dRead = 0
					}
					if dWrite < 0 {
						dWrite = 0
					}
					e.downloadSpeed = int64(float64(dRead) / elapsed)
					e.uploadSpeed = int64(float64(dWrite) / elapsed)
				}
			}
			e.lastReadBytes = readBytes
			e.lastWrittenBytes = writtenBytes
			e.lastSampleAt = now
			totalDown += e.downloadSpeed
			totalUp += e.uploadSpeed
		}
	}

	var sample model.SpeedSample
	if updateSpeeds {
		sample = model.SpeedSample{
			Timestamp:     now.UTC().Format(time.RFC3339),
			DownloadSpeed: totalDown,
			UploadSpeed:   totalUp,
		}
		m.pushSpeedSampleLocked(sample)
	}

	hasLifecycle := m.hasLifecycleSubscribers()
	emitFull := m.hasFullSubscribers()
	var snap model.SnapshotEvent
	if emitFull {
		snap = m.buildSnapshotLocked(now)
		for _, t := range snap.Torrents {
			if !t.IsCompleted {
				continue
			}
			if e, ok := m.entries[t.InfoHash]; ok && !e.wasCompleted {
				e.wasCompleted = true
				if e.cancelWatch != nil {
					e.cancelWatch()
					e.cancelWatch = nil
				}
				if hasLifecycle {
					m.broadcastCompleted(model.CompletedEvent{
						InfoHash: e.infoHash,
						Name:     t.Name,
					})
				}
			}
		}
		return snap, sample, true
	}

	for _, e := range m.entries {
		tm := m.buildAndTrackTorrentLocked(e, now)
		if tm.IsCompleted && !e.wasCompleted {
			e.wasCompleted = true
			if e.cancelWatch != nil {
				e.cancelWatch()
				e.cancelWatch = nil
			}
			if hasLifecycle {
				m.broadcastCompleted(model.CompletedEvent{
					InfoHash: e.infoHash,
					Name:     tm.Name,
				})
			}
		}
	}
	return snap, sample, false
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
		ListenPort:         m.client.LocalPort(),
		DownloadLimit:      m.downloadLimit,
		UploadLimit:        m.uploadLimit,
		LightMode:          m.lightMode,
		LightDownloadLimit: m.lightDownloadLimit,
		LightUploadLimit:   m.lightUploadLimit,
	}
}

// UpdateSettings updates engine settings, applies rate limits immediately, and schedules persistence.
func (m *Manager) UpdateSettings(req model.PatchSettingsRequest) (model.Settings, error) {
	var cleanedSavePath *string
	if req.DefaultSavePath != nil {
		cleaned, err := validateAndEnsureDir(*req.DefaultSavePath)
		if err != nil {
			return model.Settings{}, fmt.Errorf("%w: %v", ErrBadRequest, err)
		}
		cleanedSavePath = &cleaned
	}
	if req.DownloadLimit != nil && *req.DownloadLimit < 0 {
		return model.Settings{}, fmt.Errorf("%w: downloadLimit must be >= 0", ErrBadRequest)
	}
	if req.UploadLimit != nil && *req.UploadLimit < 0 {
		return model.Settings{}, fmt.Errorf("%w: uploadLimit must be >= 0", ErrBadRequest)
	}
	if req.LightDownloadLimit != nil && *req.LightDownloadLimit < 0 {
		return model.Settings{}, fmt.Errorf("%w: lightDownloadLimit must be >= 0", ErrBadRequest)
	}
	if req.LightUploadLimit != nil && *req.LightUploadLimit < 0 {
		return model.Settings{}, fmt.Errorf("%w: lightUploadLimit must be >= 0", ErrBadRequest)
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if cleanedSavePath != nil {
		m.defaultSavePath = *cleanedSavePath
	}
	if req.DownloadLimit != nil {
		m.downloadLimit = *req.DownloadLimit
	}
	if req.UploadLimit != nil {
		m.uploadLimit = *req.UploadLimit
	}
	if req.LightMode != nil {
		m.lightMode = *req.LightMode
	}
	if req.LightDownloadLimit != nil {
		m.lightDownloadLimit = *req.LightDownloadLimit
	}
	if req.LightUploadLimit != nil {
		m.lightUploadLimit = *req.LightUploadLimit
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
	down, downCredit := rateLimit(effDown)
	up, upCredit := rateLimit(effUp)
	m.client.SetTransferRateLimits(down, up, downCredit, upCredit)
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

func rateLimit(bytesPerSec int64) (rate.Limit, int) {
	if bytesPerSec == 0 {
		return rate.Inf, 0
	}
	credit := min(max(bytesPerSec/2, minRateBurst), maxRateBurst)
	return rate.Limit(bytesPerSec), int(credit)
}

func validateAndEnsureDir(p string) (string, error) {
	trimmed := strings.TrimSpace(p)
	if trimmed == "" {
		return "", errors.New("path cannot be empty")
	}
	abs, err := filepath.Abs(trimmed)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(abs, 0o755); err != nil {
		return "", err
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
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].addedAt.Equal(entries[j].addedAt) {
			return entries[i].infoHash < entries[j].infoHash
		}
		return entries[i].addedAt.Before(entries[j].addedAt)
	})
	out := make([]model.Torrent, 0, len(entries))
	now := time.Now().UTC()
	for _, e := range entries {
		out = append(out, m.buildAndTrackTorrentLocked(e, now))
	}
	return out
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

// AddMagnet adds a torrent from a magnet URI.
func (m *Manager) AddMagnet(uri, savePath string, paused bool) (model.Torrent, error) {
	trimmed := strings.TrimSpace(uri)
	if trimmed == "" || !strings.HasPrefix(strings.ToLower(trimmed), "magnet:") {
		return model.Torrent{}, fmt.Errorf("%w: invalid magnet URI", ErrBadRequest)
	}
	spec, err := torrent.TorrentSpecFromMagnetUri(trimmed)
	if err != nil {
		return model.Torrent{}, fmt.Errorf("%w: %v", ErrBadRequest, err)
	}
	return m.addSpec(spec, trimmed, nil, savePath, paused, nil, nil, 0, 0, false, nil, time.Now().UTC(), true, false)
}

// AddTorrentBytes adds a torrent from raw .torrent file bytes.
func (m *Manager) AddTorrentBytes(data []byte, savePath string, paused bool) (model.Torrent, error) {
	mi, err := metainfo.Load(bytes.NewReader(data))
	if err != nil {
		return model.Torrent{}, fmt.Errorf("%w: invalid .torrent file: %v", ErrBadRequest, err)
	}
	spec, err := torrent.TorrentSpecFromMetaInfoErr(mi)
	if err != nil {
		return model.Torrent{}, fmt.Errorf("%w: %v", ErrBadRequest, err)
	}
	return m.addSpec(spec, "", data, savePath, paused, nil, nil, 0, 0, false, nil, time.Now().UTC(), true, false)
}

func (m *Manager) addSpec(
	spec *torrent.TorrentSpec,
	magnetURI string,
	rawTorrent []byte,
	savePath string,
	paused bool,
	selectedFiles map[int]bool,
	filePriorities map[int]model.FilePriority,
	baseReceivedBytes int64,
	baseSentBytes int64,
	returned bool,
	returnedAt *time.Time,
	addedAt time.Time,
	persist bool,
	fromRestore bool,
) (model.Torrent, error) {
	m.mu.Lock()
	targetDir := savePath
	if strings.TrimSpace(targetDir) == "" {
		targetDir = m.defaultSavePath
	}
	volumesRoot := m.volumesRoot
	m.mu.Unlock()

	cleanedDir, pathErr, err := prepareTorrentSavePath(volumesRoot, targetDir, strings.TrimSpace(savePath) != "", fromRestore)
	if err != nil {
		return model.Torrent{}, fmt.Errorf("%w: invalid savePath: %v", ErrBadRequest, err)
	}

	ih := strings.ToLower(spec.InfoHash.HexString())
	m.queueMu.Lock()
	defer m.queueMu.Unlock()
	m.mu.Lock()
	_, removalPending := m.pendingRemovals[ih]
	m.mu.Unlock()
	if removalPending {
		return model.Torrent{}, errors.New("a remoção anterior ainda precisa ser gravada")
	}
	if m.ctx.Err() != nil {
		return model.Torrent{}, m.ctx.Err()
	}
	managedStor := m.storageFor(ih, cleanedDir)
	spec.Storage = managedStor
	spec.DisallowDataDownload = paused || pathErr != nil
	spec.DisallowDataUpload = paused || pathErr != nil

	t, _, err := m.client.AddTorrentSpec(spec)
	if err != nil {
		return model.Torrent{}, fmt.Errorf("add torrent spec: %w", err)
	}

	ih = strings.ToLower(t.InfoHash().HexString())
	t.SetOnWriteChunkError(func(writeErr error) {
		m.handleStorageError(ih, writeErr, true)
	})

	m.mu.Lock()
	if existing, ok := m.entries[ih]; ok {
		res := buildTorrentModel(existing)
		m.mu.Unlock()
		return res, nil
	}

	hasTorrentFile := len(rawTorrent) > 0
	if hasTorrentFile {
		if err := m.writeTorrentCache(ih, rawTorrent); err != nil {
			m.logger.Printf("warning: failed caching torrent %s: %v", ih, err)
			hasTorrentFile = false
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
		magnetURI:         magnetURI,
		hasTorrent:        hasTorrentFile,
		savePath:          cleanedDir,
		paused:            paused,
		addedAt:           addedAt,
		selectedFiles:     copySelectedMap(selectedFiles),
		filePriorities:    copyPriorityMap(filePriorities),
		baseReceivedBytes: baseReceivedBytes,
		baseSentBytes:     baseSentBytes,
		returned:          returned,
		returnedAt:        copyTimePtr(returnedAt),
		err:               pathErr,
		storageRef:        managedStor,
		lastReadBytes:     initStats.BytesReadData.Int64(),
		lastWrittenBytes:  initStats.BytesWrittenData.Int64(),
		lastSampleAt:      time.Now(),
		cancelWait:        cancelWait,
	}

	m.entries[ih] = e
	m.samplerIdlePaused = false
	m.consecutiveZeroTicks = 0

	if t.Info() != nil {
		m.onMetadataReadyLocked(waitCtx, e)
	} else {
		m.wg.Add(1)
		go m.waitForMetadata(waitCtx, ih, t)
	}

	if persist {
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
	m.onMetadataReadyLocked(ctx, e)
	m.scheduleSaveLocked()
	m.emitSnapshotIfSubscribedLocked()
}

func (m *Manager) onMetadataReadyLocked(waitCtx context.Context, e *entry) {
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
			e.selectedFiles[i] = true
		}
		if _, exists := e.filePriorities[i]; !exists {
			e.filePriorities[i] = model.FilePriorityNormal
		}
	}
	applyFilePriorities(e)

	tm := buildTorrentModel(e)
	e.wasCompleted = tm.IsCompleted
	m.syncCompletionWatchersLocked()
}

// watchCompletion listens to piece state changes from anacrolix/torrent only while
// a lifecycle subscriber is connected or a full subscriber is connected without an
// active 1-second ticker.
func (m *Manager) watchCompletion(ctx context.Context, infoHash string, t *torrent.Torrent) {
	m.activeWatchers.Add(1)
	defer func() {
		m.activeWatchers.Add(-1)
		m.wg.Done()
	}()
	psc := t.SubscribePieceStateChanges()
	defer psc.Close()

	for {
		select {
		case <-ctx.Done():
			return
		case change, ok := <-psc.Values:
			if !ok {
				return
			}
			if !change.Complete {
				continue
			}
			m.mu.Lock()
			if ctx.Err() != nil {
				m.mu.Unlock()
				return
			}
			e, exists := m.entries[infoHash]
			if !exists {
				m.mu.Unlock()
				return
			}
			if isEntryCompleted(e) && !e.wasCompleted {
				e.wasCompleted = true
				e.cancelWatch = nil
				evt := model.CompletedEvent{
					InfoHash: e.infoHash,
					Name:     entryDisplayName(e),
				}
				m.emitSnapshotIfSubscribedLocked()
				m.mu.Unlock()
				m.broadcastCompleted(evt)
				return
			}
			m.mu.Unlock()
		}
	}
}

func allFilesSelected(e *entry) bool {
	if e.selectedFiles == nil {
		return true
	}
	files := e.t.Files()
	for i := range files {
		if !isFileSelected(e.selectedFiles, i) {
			return false
		}
	}
	return true
}

func isEntryCompleted(e *entry) bool {
	if e.t.Info() == nil {
		return false
	}
	if allFilesSelected(e) {
		return e.t.Length() > 0 && e.t.BytesMissing() == 0
	}
	var totalBytes, completedBytes int64
	for i, f := range e.t.Files() {
		if !isFileSelected(e.selectedFiles, i) {
			continue
		}
		length := f.Length()
		completed := f.BytesCompleted()
		if completed > length {
			completed = length
		}
		if completed < 0 {
			completed = 0
		}
		totalBytes += length
		completedBytes += completed
	}
	return totalBytes > 0 && completedBytes >= totalBytes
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
	if e.paused || e.err != nil || e.verifying {
		for _, f := range files {
			f.SetPriority(torrent.PiecePriorityNone)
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
	if e.verifying {
		return m.buildAndTrackTorrentLocked(e, time.Now().UTC()), nil
	}

	if pathErr := checkSavePath(m.volumesRoot, e.savePath); pathErr != nil {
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
		if openErr := e.storageRef.ensureOpen(); openErr != nil {
			e.err = classifyStorageError(m.volumesRoot, e.savePath, openErr)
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
	if e.t.Info() == nil {
		return model.Torrent{}, ErrNoMetadata
	}
	if e.verifying {
		return m.buildAndTrackTorrentLocked(e, time.Now().UTC()), nil
	}

	if pathErr := checkSavePath(m.volumesRoot, e.savePath); pathErr != nil {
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
		if openErr := e.storageRef.ensureOpen(); openErr != nil {
			e.err = classifyStorageError(m.volumesRoot, e.savePath, openErr)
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

	m.wg.Add(1)
	go m.runVerify(verifyCtx, key, e.t, e.verifyDone)

	res := m.buildAndTrackTorrentLocked(e, time.Now().UTC())
	m.emitSnapshotIfSubscribedLocked()
	m.syncCompletionWatchersLocked()
	return res, nil
}

// Roda sozinho: verifica uma peça por vez após a ação do usuário, mesmo com a janela fechada.
func (m *Manager) runVerify(ctx context.Context, infoHash string, t *torrent.Torrent, done chan<- struct{}) {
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
	e.verifying = false
	e.cancelVerify = nil

	if verifyErr != nil {
		e.err = classifyStorageError(m.volumesRoot, e.savePath, verifyErr)
		e.t.DisallowDataDownload()
		e.t.DisallowDataUpload()
		applyFilePriorities(e)
	} else if pathErr := checkSavePath(m.volumesRoot, e.savePath); pathErr != nil {
		e.err = pathErr
		e.t.DisallowDataDownload()
		e.t.DisallowDataUpload()
		applyFilePriorities(e)
	} else {
		e.verifyProgress = 0
		e.wasCompleted = isEntryCompleted(e)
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
	key := strings.ToLower(strings.TrimSpace(infoHash))
	m.mu.Lock()
	defer m.mu.Unlock()

	e, ok := m.entries[key]
	if !ok {
		return model.Torrent{}, ErrNotFound
	}
	if e.t.Info() == nil {
		return model.Torrent{}, ErrNoMetadata
	}
	files := e.t.Files()
	for _, u := range updates {
		if u.Index < 0 || u.Index >= len(files) {
			return model.Torrent{}, fmt.Errorf("%w: index %d out of range [0, %d)", ErrInvalidIndices, u.Index, len(files))
		}
		if u.Priority != nil && *u.Priority != model.FilePriorityNormal && *u.Priority != model.FilePriorityHigh {
			return model.Torrent{}, fmt.Errorf("%w: invalid file priority %q", ErrBadRequest, *u.Priority)
		}
	}
	if e.selectedFiles == nil {
		e.selectedFiles = make(map[int]bool, len(files))
		for i := range files {
			e.selectedFiles[i] = true
		}
	}
	if e.filePriorities == nil {
		e.filePriorities = make(map[int]model.FilePriority, len(files))
		for i := range files {
			e.filePriorities[i] = model.FilePriorityNormal
		}
	}
	for _, u := range updates {
		if u.Selected != nil {
			e.selectedFiles[u.Index] = *u.Selected
		}
		if u.Priority != nil {
			e.filePriorities[u.Index] = *u.Priority
		}
	}
	applyFilePriorities(e)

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

	if active {
		delete(m.entries, key)
		pending = persistedTorrent(e)
		m.pendingRemovals[key] = pending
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
	bestName := ""
	if e != nil {
		if info := e.t.Info(); info != nil {
			bestName = info.BestName()
		}
	} else if mi, err := metainfo.LoadFromFile(m.torrentCachePath(key)); err == nil {
		if info, err := mi.UnmarshalInfo(); err == nil {
			bestName = info.BestName()
		}
	}
	_ = os.Remove(m.torrentCachePath(key))
	m.emitSnapshotIfSubscribedLocked()
	m.mu.Unlock()

	savePath := pending.SavePath

	deletedFiles := false
	if deleteFiles && bestName != "" {
		deletedFiles = safeDeleteTorrentData(savePath, bestName, m.logger)
	}

	return model.DeleteTorrentResponse{
		Deleted:      true,
		InfoHash:     key,
		DeletedFiles: deletedFiles,
	}, nil
}

func safeDeleteTorrentData(savePath, name string, logger *log.Logger) bool {
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, `/\`) {
		return false
	}
	base := filepath.Clean(savePath)
	candidates := []string{
		filepath.Clean(filepath.Join(base, name)),
		filepath.Clean(filepath.Join(base, name+".part")),
	}
	removedAny := false
	prefix := base + string(filepath.Separator)
	for _, target := range candidates {
		if target == base || !strings.HasPrefix(target, prefix) {
			continue
		}
		if _, err := os.Stat(target); err == nil {
			if err := os.RemoveAll(target); err != nil {
				logger.Printf("warning: failed removing %s: %v", target, err)
			} else {
				removedAny = true
			}
		}
	}
	return removedAny
}

func buildTorrentModel(e *entry) model.Torrent {
	stats := e.t.Stats()
	info := e.t.Info()
	hasMetadata := info != nil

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
		for i, f := range tFiles {
			length := f.Length()
			completed := f.BytesCompleted()
			if completed > length {
				completed = length
			}
			if completed < 0 {
				completed = 0
			}
			sel := isFileSelected(e.selectedFiles, i)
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
	isCompleted := hasMetadata && totalBytes > 0 && downloadedBytes >= totalBytes

	var status model.TorrentStatus
	switch {
	case e.verifying:
		status = model.StatusVerifying
		progress = e.verifyProgress
	case e.err != nil:
		status = model.StatusError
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
	if !e.paused && !e.verifying && e.err == nil && hasMetadata && !isCompleted && e.downloadSpeed > 0 && totalBytes > downloadedBytes {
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
	var returnedAt *string
	if e.returnedAt != nil {
		s := e.returnedAt.UTC().Format(time.RFC3339)
		returnedAt = &s
	}

	var errCopy *model.TorrentError
	if e.err != nil {
		cp := *e.err
		errCopy = &cp
	}

	return model.Torrent{
		InfoHash:        e.infoHash,
		Name:            name,
		Status:          status,
		Error:           errCopy,
		IsCompleted:     isCompleted,
		Progress:        progress,
		TotalBytes:      totalBytes,
		DownloadedBytes: downloadedBytes,
		ReceivedBytes:   receivedBytes,
		SentBytes:       sentBytes,
		Ratio:           ratio,
		Returned:        e.returned,
		ReturnedAt:      returnedAt,
		DownloadSpeed:   downSpeed,
		UploadSpeed:     upSpeed,
		ETASeconds:      eta,
		ActivePeers:     stats.ActivePeers,
		TotalPeers:      stats.TotalPeers,
		SavePath:        e.savePath,
		AddedAt:         e.addedAt.UTC().Format(time.RFC3339),
		HasMetadata:     hasMetadata,
		Files:           filesOut,
	}
}

func (m *Manager) torrentCachePath(infoHash string) string {
	return filepath.Join(m.torrentsDir, infoHash+".torrent")
}

func (m *Manager) writeTorrentCache(infoHash string, data []byte) error {
	p := m.torrentCachePath(infoHash)
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

// Roda sozinho: timer unico de 300 ms para agrupar gravacoes seguidas no state.json
// (por exemplo varios cliques na selecao de arquivos) em uma unica troca atomica.
// So agenda quando o estado muda e e descarregado no Close().
func (m *Manager) scheduleSaveLocked() {
	if m.ctx.Err() != nil {
		return
	}
	if m.saveTimer != nil {
		m.saveTimer.Reset(stateSaveDebounce)
		return
	}
	m.saveTimer = time.AfterFunc(stateSaveDebounce, func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.ctx.Err() != nil {
			return
		}
		m.saveTimer = nil
		if err := m.saveStateLocked(); err != nil {
			m.logger.Printf("warning: failed persisting debounced state: %v", err)
		}
	})
}

func (m *Manager) buildAndTrackTorrentLocked(e *entry, now time.Time) model.Torrent {
	tm := buildTorrentModel(e)
	if !e.returned && tm.Ratio >= 1.0 {
		tNow := now.UTC()
		e.returned = true
		e.returnedAt = &tNow
		ts := tNow.Format(time.RFC3339)
		tm.Returned = true
		tm.ReturnedAt = &ts
		m.scheduleSaveLocked()
		m.broadcastReturned(model.ReturnedEvent{
			InfoHash: e.infoHash,
			Name:     tm.Name,
		})
	}
	return tm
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
		InfoHash:       e.infoHash,
		Name:           e.name,
		MagnetURI:      e.magnetURI,
		HasTorrentFile: e.hasTorrent,
		SavePath:       e.savePath,
		Paused:         e.paused,
		AddedAt:        e.addedAt,
		SelectedFiles:  copySelectedMap(e.selectedFiles),
		FilePriorities: copyPriorityMap(e.filePriorities),
		ReceivedBytes:  rec,
		SentBytes:      sent,
		Returned:       e.returned,
		ReturnedAt:     copyTimePtr(e.returnedAt),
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
	if err := os.WriteFile(tmp, raw, 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, m.statePath); err != nil {
		return err
	}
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

	m.mu.Lock()
	m.archivedReceivedBytes = state.ArchivedReceivedBytes
	m.archivedSentBytes = state.ArchivedSentBytes
	if state.DownloadLimit >= 0 {
		m.downloadLimit = state.DownloadLimit
	}
	if state.UploadLimit >= 0 {
		m.uploadLimit = state.UploadLimit
	}
	m.lightMode = state.LightMode
	if state.LightDownloadLimit != nil && *state.LightDownloadLimit >= 0 {
		m.lightDownloadLimit = *state.LightDownloadLimit
	}
	if state.LightUploadLimit != nil && *state.LightUploadLimit >= 0 {
		m.lightUploadLimit = *state.LightUploadLimit
	}
	m.applyRateLimitersLocked()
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

	addedAt := pt.AddedAt
	if addedAt.IsZero() {
		addedAt = time.Now().UTC()
	}

	_, err := m.addSpec(
		spec,
		pt.MagnetURI,
		rawTorrent,
		pt.SavePath,
		pt.Paused,
		pt.SelectedFiles,
		pt.FilePriorities,
		pt.ReceivedBytes,
		pt.SentBytes,
		pt.Returned,
		pt.ReturnedAt,
		addedAt,
		false,
		true,
	)
	return err
}

func (m *Manager) handleStorageError(infoHash string, storageErr error, isWrite bool) {
	if storageErr == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	e, ok := m.entries[infoHash]
	if !ok || e.paused || e.verifying {
		return
	}
	if !isWrite && checkSavePath(m.volumesRoot, e.savePath) == nil {
		// Individual missing files during read/verify are handled by piece verification,
		// not as a missing destination folder error.
		return
	}
	if e.err != nil {
		return
	}
	e.err = classifyStorageError(m.volumesRoot, e.savePath, storageErr)
	e.downloadSpeed = 0
	e.uploadSpeed = 0
	e.t.DisallowDataDownload()
	e.t.DisallowDataUpload()
	applyFilePriorities(e)
	m.emitSnapshotIfSubscribedLocked()
	m.syncCompletionWatchersLocked()
}

func prepareTorrentSavePath(volumesRoot, targetDir string, customPath, fromRestore bool) (string, *model.TorrentError, error) {
	trimmed := strings.TrimSpace(targetDir)
	if trimmed == "" {
		return "", nil, errors.New("path cannot be empty")
	}
	abs, err := filepath.Abs(trimmed)
	if err != nil {
		return "", nil, err
	}
	cleaned := filepath.Clean(abs)
	if fromRestore {
		return cleaned, checkSavePath(volumesRoot, cleaned), nil
	}
	if volErr := checkVolumePath(volumesRoot, cleaned); volErr != nil {
		return cleaned, volErr, nil
	}
	if !customPath {
		return cleaned, checkSavePath(volumesRoot, cleaned), nil
	}
	info, statErr := os.Stat(cleaned)
	if statErr == nil {
		if !info.IsDir() {
			return "", nil, errors.New("path is not a directory")
		}
		return cleaned, nil, nil
	}
	if !os.IsNotExist(statErr) {
		return "", nil, statErr
	}
	parent := filepath.Dir(cleaned)
	if pInfo, pErr := os.Stat(parent); pErr == nil && pInfo.IsDir() {
		if mkErr := os.MkdirAll(cleaned, 0o755); mkErr != nil {
			return "", nil, mkErr
		}
		return cleaned, nil, nil
	}
	return cleaned, &model.TorrentError{
		Code:    model.TorrentErrorMissingFolder,
		Message: "A pasta de destino deste torrent não foi encontrada.",
	}, nil
}

func checkVolumePath(volumesRoot, savePath string) *model.TorrentError {
	cleanRoot := filepath.Clean(volumesRoot)
	cleanPath := filepath.Clean(savePath)
	rel, err := filepath.Rel(cleanRoot, cleanPath)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return nil
	}
	volName := rel
	if idx := strings.IndexRune(rel, filepath.Separator); idx >= 0 {
		volName = rel[:idx]
	}
	volPath := filepath.Join(cleanRoot, volName)
	info, statErr := os.Stat(volPath)
	if statErr != nil || !info.IsDir() {
		return &model.TorrentError{
			Code:    model.TorrentErrorVolumeOffline,
			Message: "O disco externo configurado para este torrent está desconectado.",
		}
	}
	return nil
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
			Code:    model.TorrentErrorMissingFolder,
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
	if errors.Is(err, os.ErrNotExist) || errors.Is(err, syscall.ENOENT) {
		return &model.TorrentError{
			Code:    model.TorrentErrorMissingFolder,
			Message: "A pasta de destino deste torrent não foi encontrada.",
		}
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
