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

    private var client: EngineClient?
    private var streamTask: Task<Void, Never>?
    private var pendingURLs: [URL] = []
    private var knownCompletion: [String: Bool] = [:]
    private var hasSeededInitialState = false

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

    func count(for filter: SidebarFilter) -> Int {
        torrents.filter { filter.matches($0) }.count
    }

    func connect(baseURL: URL, token: String) {
        let newClient = EngineClient(baseURL: baseURL, token: token)
        self.client = newClient
        self.lastError = nil

        streamTask?.cancel()
        streamTask = Task { [weak self] in
            await self?.bootstrapAndStream(client: newClient)
        }
    }

    func disconnect() {
        streamTask?.cancel()
        streamTask = nil
        client = nil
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
            if selectedTorrentID == torrent.infoHash {
                selectedTorrentID = nil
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

    private func bootstrapAndStream(client: EngineClient) async {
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

        while !Task.isCancelled {
            do {
                for try await snapshot in client.eventStream() {
                    if Task.isCancelled { break }
                    totalDownloadSpeed = snapshot.totalDownloadSpeed
                    totalUploadSpeed = snapshot.totalUploadSpeed
                    applyTorrents(snapshot.torrents, allowNotifications: hasSeededInitialState)
                    hasSeededInitialState = true
                }
            } catch {
                if Task.isCancelled { break }
            }
            try? await Task.sleep(for: .seconds(1))
        }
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

    private func applyTorrents(_ incoming: [Torrent], allowNotifications: Bool) {
        for t in incoming {
            let wasCompleted = knownCompletion[t.infoHash]
            if allowNotifications, t.isCompleted, wasCompleted == false {
                NotificationManager.shared.notifyDownloadCompleted(
                    torrentName: t.name,
                    infoHash: t.infoHash
                )
            }
            knownCompletion[t.infoHash] = t.isCompleted
        }
        torrents = incoming
    }

    private func upsert(_ torrent: Torrent) {
        if knownCompletion[torrent.infoHash] == nil {
            knownCompletion[torrent.infoHash] = torrent.isCompleted
        }
        if let idx = torrents.firstIndex(where: { $0.id == torrent.id }) {
            torrents[idx] = torrent
        } else {
            torrents.append(torrent)
        }
    }
}
