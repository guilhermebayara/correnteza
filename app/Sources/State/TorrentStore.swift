import Foundation
import Observation

@MainActor
@Observable
final class TorrentStore {
    var torrents: [Torrent] = []
    var selectedFilter: SidebarFilter = .all
    var selectedTorrentID: String?
    var searchText: String = ""
    var defaultSavePath: String = ""
    var totalDownloadSpeed: Int64 = 0
    var totalUploadSpeed: Int64 = 0
    var lastError: String?
    private(set) var isWindowVisible: Bool = true
    private(set) var activeStreamMode: StreamMode = .none
    private(set) var isEngineAvailable: Bool = true

    enum StreamMode: Equatable, Sendable {
        case none
        case full
        case lifecycle
    }

    private var client: EngineClient?
    private var streamTask: Task<Void, Never>?
    private var lifecycleTask: Task<Void, Never>?
    private var pendingURLs: [URL] = []
    private var returnedTransitions: Set<String> = []
    private var knownCompletion: [String: Bool] = [:]
    private var hasSeededInitialState = false
    private let session: URLSession
    private let completionNotifier: @MainActor (String, String) -> Void

    init(
        session: URLSession = .shared,
        completionNotifier: @escaping @MainActor (String, String) -> Void = { name, infoHash in
            NotificationManager.shared.notifyDownloadCompleted(torrentName: name, infoHash: infoHash)
        }
    ) {
        self.session = session
        self.completionNotifier = completionNotifier
    }

    var selectedTorrent: Torrent? {
        guard let selectedTorrentID else { return nil }
        return torrents.first { $0.id == selectedTorrentID }
    }

    var filteredTorrents: [Torrent] {
        let byFilter = torrents.filter { selectedFilter.matches($0) }
        let query = searchText.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !query.isEmpty else { return byFilter }
        return byFilter.filter {
            $0.name.localizedCaseInsensitiveContains(query) ||
            $0.infoHash.localizedCaseInsensitiveContains(query)
        }
    }

    private var hasDownloadingTorrent: Bool {
        torrents.contains { !$0.isCompleted && ($0.status == .downloading || $0.status == .metadata) }
    }

    func count(for filter: SidebarFilter) -> Int {
        torrents.filter { filter.matches($0) }.count
    }

    func connect(baseURL: URL, token: String) {
        let newClient = EngineClient(baseURL: baseURL, token: token, session: session)
        self.client = newClient
        self.isEngineAvailable = true
        self.lastError = nil

        cancelStreams()
        returnedTransitions.removeAll()
        // Roda sozinho: busca estado inicial e mantem stream SSE adequado a visibilidade da janela.
        // Com janela fechada, fecha mode=full e usa mode=lifecycle apenas se houver download ativo.
        streamTask = Task { [weak self] in
            await self?.bootstrapAndSync(client: newClient)
        }
    }

    func handleEngineState(_ state: EngineState) {
        switch state {
        case .failed, .stopped:
            isEngineAvailable = false
            disconnect()
        case .running:
            isEngineAvailable = true
        case .idle, .starting, .restarting:
            break
        }
    }

    func disconnect() {
        cancelStreams()
        client = nil
    }

    func setWindowVisible(_ visible: Bool) {
        guard isWindowVisible != visible else { return }
        isWindowVisible = visible
        syncStreamsForVisibility()
    }

    func handleIncomingURLs(_ urls: [URL]) {
        guard !urls.isEmpty else { return }
        if client == nil {
            pendingURLs.append(contentsOf: urls)
            return
        }
        Task { [weak self] in
            await self?.processURLs(urls)
        }
    }

    func addMagnet(uri: String, savePath: String? = nil) async {
        guard let client else {
            lastError = "Motor ainda não está pronto."
            return
        }
        do {
            let trimmedSave = savePath?.trimmingCharacters(in: .whitespacesAndNewlines)
            let torrent = try await client.addMagnet(
                uri: uri,
                savePath: (trimmedSave?.isEmpty == false) ? trimmedSave : nil
            )
            upsert(torrent)
            selectedTorrentID = torrent.id
            lastError = nil
            if !isWindowVisible {
                syncStreamsForVisibility()
            }
        } catch {
            lastError = error.localizedDescription
        }
    }

    func addTorrentFile(url: URL, savePath: String? = nil) async {
        guard let client else {
            pendingURLs.append(url)
            return
        }
        let scoped = url.startAccessingSecurityScopedResource()
        defer {
            if scoped { url.stopAccessingSecurityScopedResource() }
        }
        do {
            let trimmedSave = savePath?.trimmingCharacters(in: .whitespacesAndNewlines)
            let torrent = try await client.addTorrentFile(
                fileURL: url,
                savePath: (trimmedSave?.isEmpty == false) ? trimmedSave : nil
            )
            upsert(torrent)
            selectedTorrentID = torrent.id
            lastError = nil
            if !isWindowVisible {
                syncStreamsForVisibility()
            }
        } catch {
            lastError = error.localizedDescription
        }
    }

    func pause(_ torrent: Torrent) async {
        guard let client else { return }
        do {
            let updated = try await client.pause(infoHash: torrent.infoHash)
            upsert(updated)
        } catch {
            lastError = error.localizedDescription
        }
    }

    func resume(_ torrent: Torrent) async {
        guard let client else { return }
        do {
            let updated = try await client.resume(infoHash: torrent.infoHash)
            upsert(updated)
            if !isWindowVisible {
                syncStreamsForVisibility()
            }
        } catch {
            lastError = error.localizedDescription
        }
    }

    func togglePause(_ torrent: Torrent) async {
        if torrent.status == .paused {
            await resume(torrent)
        } else {
            await pause(torrent)
        }
    }

    func remove(_ torrent: Torrent, deleteFiles: Bool) async {
        guard let client else { return }
        do {
            _ = try await client.remove(infoHash: torrent.infoHash, deleteFiles: deleteFiles)
            torrents.removeAll { $0.id == torrent.infoHash }
            knownCompletion.removeValue(forKey: torrent.infoHash)
            returnedTransitions.remove(torrent.infoHash)
            if selectedTorrentID == torrent.infoHash {
                selectedTorrentID = nil
            }
            if !isWindowVisible {
                syncStreamsForVisibility()
            }
        } catch {
            lastError = error.localizedDescription
        }
    }

    func setFileSelected(torrent: Torrent, fileIndex: Int, selected: Bool) async {
        guard let client else { return }
        do {
            let updated = try await client.updateFiles(
                infoHash: torrent.infoHash,
                updates: [FileSelectionUpdate(index: fileIndex, selected: selected)]
            )
            upsert(updated)
        } catch {
            lastError = error.localizedDescription
        }
    }

    func setDefaultSavePath(_ path: String) async {
        guard let client else { return }
        do {
            let settings = try await client.updateDefaultSavePath(path)
            defaultSavePath = settings.defaultSavePath
        } catch {
            lastError = error.localizedDescription
        }
    }

    private func bootstrapAndSync(client: EngineClient) async {
        do {
            let settings = try await client.getSettings()
            defaultSavePath = settings.defaultSavePath
        } catch {
            lastError = error.localizedDescription
        }

        do {
            let initial = try await client.fetchTorrents()
            applyTorrents(initial, allowNotifications: false)
            hasSeededInitialState = true
        } catch {
            lastError = error.localizedDescription
        }

        if !pendingURLs.isEmpty {
            let queued = pendingURLs
            pendingURLs.removeAll()
            await processURLs(queued)
        }

        guard !Task.isCancelled else { return }
        syncStreamsForVisibility()
    }

    private func syncStreamsForVisibility() {
        guard isEngineAvailable, let client else {
            cancelStreams()
            return
        }

        if isWindowVisible {
            lifecycleTask?.cancel()
            lifecycleTask = nil
            activeStreamMode = .full
            streamTask?.cancel()
            // Roda sozinho: mantem SSE mode=full apenas com janela aberta;
            // o motor envia snapshots a cada 1s somente se houver torrent ativo.
            streamTask = Task { [weak self] in
                await self?.runFullStream(client: client)
            }
        } else {
            streamTask?.cancel()
            streamTask = nil
            totalDownloadSpeed = 0
            totalUploadSpeed = 0
            if hasDownloadingTorrent {
                if lifecycleTask == nil || activeStreamMode != .lifecycle {
                    activeStreamMode = .lifecycle
                    // Roda sozinho: SSE mode=lifecycle sem envios periodicos com janela fechada,
                    // ativo apenas enquanto houver download pendente para disparar notificacao.
                    lifecycleTask = Task { [weak self] in
                        await self?.runLifecycleStream(client: client)
                    }
                }
            } else {
                lifecycleTask?.cancel()
                lifecycleTask = nil
                activeStreamMode = .none
            }
        }
    }

    private func runFullStream(client: EngineClient) async {
        while !Task.isCancelled && isEngineAvailable {
            do {
                for try await event in client.events(mode: .full) {
                    if Task.isCancelled || !isEngineAvailable { break }
                    switch event {
                    case .snapshot(let snapshot):
                        totalDownloadSpeed = snapshot.totalDownloadSpeed
                        totalUploadSpeed = snapshot.totalUploadSpeed
                        applyTorrents(snapshot.torrents, allowNotifications: hasSeededInitialState)
                        hasSeededInitialState = true
                    case .returned(let returned):
                        applyReturned(returned)
                    case .completed(let completed):
                        notifyCompletion(completed)
                    }
                }
            } catch {
                if Task.isCancelled || !isEngineAvailable { break }
            }
            if Task.isCancelled || !isEngineAvailable { break }
            try? await Task.sleep(for: .seconds(1))
        }
    }

    private func runLifecycleStream(client: EngineClient) async {
        while !Task.isCancelled && isEngineAvailable {
            do {
                for try await event in client.events(mode: .lifecycle) {
                    if Task.isCancelled || !isEngineAvailable { break }
                    switch event {
                    case .returned(let returned):
                        applyReturned(returned)
                        continue
                    case .snapshot:
                        continue
                    case .completed(let completed):
                        notifyCompletion(completed)
                    }
                    if let refreshed = try? await client.fetchTorrents(), !Task.isCancelled {
                        applyTorrents(refreshed, allowNotifications: false)
                    }
                    guard !Task.isCancelled else { return }
                    if !hasDownloadingTorrent {
                        activeStreamMode = .none
                        lifecycleTask = nil
                        return
                    }
                }
            } catch {
                if Task.isCancelled || !isEngineAvailable { break }
            }
            if Task.isCancelled || !isEngineAvailable { break }
            try? await Task.sleep(for: .seconds(2))
        }
    }

    private func cancelStreams() {
        streamTask?.cancel()
        streamTask = nil
        lifecycleTask?.cancel()
        lifecycleTask = nil
        activeStreamMode = .none
    }

    private func processURLs(_ urls: [URL]) async {
        for url in urls {
            if url.scheme?.lowercased() == "magnet" {
                await addMagnet(uri: url.absoluteString)
            } else if url.isFileURL && url.pathExtension.lowercased() == "torrent" {
                await addTorrentFile(url: url)
            }
        }
    }

    private func applyReturned(_ event: ReturnedEvent) {
        returnedTransitions.insert(event.infoHash)
        if let index = torrents.firstIndex(where: { $0.id == event.infoHash }),
           torrents[index].returned != true {
            torrents[index].returned = true
        }
    }

    private func notifyCompletion(_ event: CompletedEvent) {
        guard knownCompletion[event.infoHash] != true else { return }
        knownCompletion[event.infoHash] = true
        completionNotifier(event.name, event.infoHash)
    }

    private func preservingReturned(_ torrent: Torrent) -> Torrent {
        guard torrent.returned != true, returnedTransitions.contains(torrent.id) else { return torrent }
        var updated = torrent
        updated.returned = true
        return updated
    }

    private func applyTorrents(_ incoming: [Torrent], allowNotifications: Bool) {
        for t in incoming {
            let wasCompleted = knownCompletion[t.infoHash]
            if allowNotifications, t.isCompleted, wasCompleted == false {
                completionNotifier(t.name, t.infoHash)
            }
            knownCompletion[t.infoHash] = t.isCompleted
        }
        torrents = returnedTransitions.isEmpty ? incoming : incoming.map(preservingReturned)
    }

    private func upsert(_ torrent: Torrent) {
        if knownCompletion[torrent.infoHash] == nil {
            knownCompletion[torrent.infoHash] = torrent.isCompleted
        }
        if let idx = torrents.firstIndex(where: { $0.id == torrent.id }) {
            torrents[idx] = preservingReturned(torrent)
        } else {
            torrents.append(preservingReturned(torrent))
        }
    }
}
