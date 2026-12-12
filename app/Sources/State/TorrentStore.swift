import Foundation
import Observation

struct CycleSection: Identifiable {
    let stage: CycleStage
    let torrents: [Torrent]

    var id: CycleStage { stage }

    var summaryText: String {
        let count = Formatters.count(torrents.count)
        switch stage {
        case .arriving:
            let remaining = torrents.reduce(Int64(0)) { $0 + $1.remainingBytes }
            let bytes = Formatters.bytes(remaining)
            var text = remaining > 0 ? "\(count) · \(tr("faltam \(bytes)", "\(bytes) to go"))" : count
            let waiting = torrents.filter(\.isAwaitingChoice).count
            if waiting > 0 {
                text += waiting == 1
                    ? tr(" · 1 espera escolha", " · 1 waiting for you")
                    : tr(" · \(waiting) esperam escolha", " · \(waiting) waiting for you")
            }
            return text
        case .ready:
            let bytes = Formatters.bytes(torrents.reduce(Int64(0)) { $0 + $1.remainingToReturnBytes })
            return "\(count) · \(tr("falta devolver \(bytes)", "\(bytes) left to give back"))"
        case .returned:
            let bytes = Formatters.bytes(torrents.reduce(Int64(0)) { $0 + $1.diskBytes })
            return "\(count) · \(tr("\(bytes) no disco", "\(bytes) on disk"))"
        }
    }
}

@MainActor
@Observable
final class TorrentStore {
    var torrents: [Torrent] = [] {
        didSet {
            let updated = SidebarFilter.counts(in: torrents)
            if counts != updated { counts = updated }
            if !selectedTorrentIDs.isEmpty, !oldValue.elementsEqual(torrents, by: {
                $0.id == $1.id && $0.name == $1.name && $0.status == $1.status
                    && $0.isCompleted == $1.isCompleted && $0.returned == $1.returned
            }) {
                reconcileSelection()
            }
        }
    }
    private(set) var counts: [SidebarFilter: Int] = [.all: 0, .arriving: 0, .ready: 0, .returned: 0]
    var selectedFilter: SidebarFilter = .all {
        didSet { if selectedFilter != oldValue { reconcileSelection() } }
    }
    var selectedTorrentIDs: Set<String> = []
    var isSearchAvailable = true {
        didSet { if isSearchAvailable != oldValue { reconcileSelection() } }
    }
    var searchText: String = "" {
        didSet { if isSearchAvailable, searchText != oldValue { reconcileSelection() } }
    }
    var defaultSavePath: String = ""
    var totalDownloadSpeed: Int64 = 0
    var totalUploadSpeed: Int64 = 0
    private(set) var lifetimeReceivedBytes: Int64 = 0
    private(set) var lifetimeSentBytes: Int64 = 0
    private(set) var chartBands: [SpeedHistory.Band?] = SpeedHistory().bands
    private(set) var settings: EngineSettings?
    private(set) var isUpdatingSettings = false
    private(set) var fileUpdates: Set<String> = []
    private(set) var errorText: [String: TorrentErrorText] = [:]
    @ObservationIgnored private var errorSources: [String: ErrorSource] = [:]

    private struct ErrorSource: Equatable {
        let error: TorrentError
        let savePath: String
    }
    var lastError: String?
    /// Pedido do menu para abrir a folha de link magnet (quem não usa Cmd-V).
    var linkSheetRequested = false
    /// Barra lateral fechada pela pessoa (botão ou Control-Cmd-S); a janela estreita recolhe sozinha.
    var sidebarHidden: Bool = UserDefaults.standard.bool(forKey: "sidebarHidden") {
        didSet { UserDefaults.standard.set(sidebarHidden, forKey: "sidebarHidden") }
    }
    /// Cmd-F pelo menu: a janela põe o foco na busca.
    var searchFocusRequest = 0
    /// Chamado quando um torrent entra esperando a escolha, para abrir a janela de escolha
    /// na hora (especificação Horizonte). O app liga; os testes deixam vazio.
    @ObservationIgnored var onAwaitingChoice: (@MainActor (String) -> Void)?
    /// Origem de cada inclusão, para a linha e a folha dizerem de onde veio.
    private(set) var sources: [String: AddSource] = [:]
    private(set) var isWindowVisible: Bool = true
    /// Painel da barra de menus aberto: mostra as mesmas velocidades e a linha d'água da janela.
    private(set) var isPanelVisible: Bool = false
    /// Algo está chegando de verdade (baixando, buscando informações ou passando de pasta).
    /// O ajuste de manter o Mac acordado segue este valor.
    private(set) var isArriving: Bool = false
    /// Pedido para a janela mostrar um item (aviso de concluído e painel da barra).
    private(set) var revealRequest: RevealRequest?
    /// Pedido para a janela abrir a faxina (botão "Fazer faxina" do painel).
    var cleanupRequested = false
    private(set) var isTotalsStreamActive = false
    private(set) var activeStreamMode: StreamMode = .none
    private(set) var isEngineAvailable: Bool = true

    enum StreamMode: Equatable, Sendable {
        case none
        case full
        case lifecycle
    }

    private var client: EngineClient?
    @ObservationIgnored private var history = SpeedHistory()
    @ObservationIgnored private var lastSpeedSample: SpeedSample?
    @ObservationIgnored private var bootstrapTask: Task<Void, Never>?
    @ObservationIgnored private var historyTask: Task<Void, Never>?
    @ObservationIgnored private var streamTask: Task<Void, Never>?
    @ObservationIgnored private var lifecycleTask: Task<Void, Never>?
    @ObservationIgnored private var totalsTask: Task<Void, Never>?
    @ObservationIgnored private var chartAdvanceTask: Task<Void, Never>?
    @ObservationIgnored private var chartAdvanceGeneration: UInt64 = 0
    @ObservationIgnored private(set) var isChartAdvanceActive = false
    @ObservationIgnored private var pendingURLs: [URL] = []
    @ObservationIgnored private var returnedTransitions: Set<String> = []
    @ObservationIgnored private var knownCompletion: [String: Bool] = [:]
    @ObservationIgnored private var hasSeededInitialState = false
    @ObservationIgnored private let session: URLSession
    @ObservationIgnored private let completionNotifier: @MainActor (String, String) -> Void
    @ObservationIgnored private let clock: @Sendable () -> Date
    @ObservationIgnored private let sleepDuration: @Sendable (Duration) async throws -> Void
    @ObservationIgnored private let trasher: FileTrasher

    init(
        session: URLSession = .shared,
        windowVisible: Bool = true,
        completionNotifier: @escaping @MainActor (String, String) -> Void = { name, infoHash in
            NotificationManager.shared.notifyDownloadCompleted(torrentName: name, infoHash: infoHash)
        },
        clock: @escaping @Sendable () -> Date = Date.init,
        sleepDuration: @escaping @Sendable (Duration) async throws -> Void = { try await Task.sleep(for: $0) },
        trasher: FileTrasher = .system
    ) {
        self.trasher = trasher
        self.session = session
        self.isWindowVisible = windowVisible
        self.completionNotifier = completionNotifier
        self.clock = clock
        self.sleepDuration = sleepDuration
    }

    var searchQuery: String {
        isSearchAvailable ? searchText.trimmingCharacters(in: .whitespacesAndNewlines) : ""
    }

    var filteredTorrents: [Torrent] {
        let query = searchQuery
        return torrents.filter { isVisible($0, matching: query) }
    }

    func sections(sortedBy sort: TorrentSort) -> [CycleSection] {
        let visible = filteredTorrents
        let stages: [CycleStage] = selectedFilter.stage.map { [$0] } ?? CycleStage.allCases
        return stages.compactMap { stage in
            let items = visible.filter { $0.cycleStage == stage }.sorted(by: sort.orders)
            return items.isEmpty ? nil : CycleSection(stage: stage, torrents: items)
        }
    }

    func visibleTorrents(sortedBy sort: TorrentSort) -> [Torrent] {
        sections(sortedBy: sort).flatMap(\.torrents)
    }

    /// Devolvidos que a faxina lista: só os visíveis na busca ativa (decisão do Gui, 07/12).
    func returnedTorrents(sortedBy sort: TorrentSort) -> [Torrent] {
        let query = searchQuery
        return torrents.filter { $0.cycleStage == .returned && isVisible($0, matching: query) }
            .sorted(by: sort.orders)
    }

    private func isVisible(_ torrent: Torrent, matching query: String) -> Bool {
        selectedFilter.matches(torrent) && (query.isEmpty ||
            torrent.name.range(of: query, options: [.caseInsensitive, .diacriticInsensitive]) != nil)
    }

    private func reconcileSelection() {
        guard !selectedTorrentIDs.isEmpty else { return }
        let query = searchQuery
        let visibleSelection = Set(torrents.lazy.filter {
            self.selectedTorrentIDs.contains($0.id) && self.isVisible($0, matching: query)
        }.map(\.id))
        if visibleSelection != selectedTorrentIDs { selectedTorrentIDs = visibleSelection }
    }

    var selectedTorrents: [Torrent] {
        guard !selectedTorrentIDs.isEmpty else { return [] }
        return torrents.filter { selectedTorrentIDs.contains($0.id) }
    }

    private var hasDownloadingTorrent: Bool {
        torrents.contains {
            $0.awaitingSelection != true && !$0.isCompleted
                && ($0.status == .downloading || $0.status == .metadata || $0.status == .moving)
        }
    }

    func connect(baseURL: URL, token: String) {
        let newClient = EngineClient(baseURL: baseURL, token: token, session: session)
        self.client = newClient
        self.isEngineAvailable = true
        self.lastError = nil

        cancelStreams()
        returnedTransitions.removeAll()
        history = SpeedHistory()
        refreshChartBands()
        lastSpeedSample = nil
        // Roda sozinho: busca estado inicial e mantem stream SSE adequado a visibilidade da janela.
        // Com janela fechada, fecha mode=full e usa mode=lifecycle apenas se houver download ativo.
        bootstrapTask = Task { [weak self] in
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
        syncChartAdvanceTimer()
    }

    func setPanelVisible(_ visible: Bool) {
        guard isPanelVisible != visible else { return }
        isPanelVisible = visible
        syncStreamsForVisibility()
        syncChartAdvanceTimer()
    }

    /// Janela ou painel da barra abertos: vale o stream completo, com a fila e a linha d'água.
    var isShowingTransfers: Bool { isWindowVisible || isPanelVisible }

    /// Leva a janela até o item: muda o filtro se ele não aparece, marca e pede a rolagem.
    /// Se o item sumiu, a janela abre sem marca.
    func reveal(torrentID: String) {
        guard let torrent = torrents.first(where: { $0.id == torrentID }) else {
            revealRequest = nil
            return
        }
        if !selectedFilter.matches(torrent) {
            selectedFilter = SidebarFilter.allCases.first { $0 != .all && $0.matches(torrent) } ?? .all
        }
        if !searchQuery.isEmpty, !isVisible(torrent, matching: searchQuery) { searchText = "" }
        selectedTorrentIDs = [torrentID]
        revealRequest = RevealRequest(torrentID: torrentID)
    }

    func show(filter: SidebarFilter) {
        selectedFilter = filter
    }

    func finishReveal(_ request: RevealRequest) {
        if revealRequest == request { revealRequest = nil }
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

    /// Toda entrada espera a escolha dos arquivos antes de baixar (decisão de 10/12).
    func addMagnet(uri: String, savePath: String? = nil, source: AddSource = .other) async {
        guard let client else {
            lastError = tr("Motor ainda não está pronto.", "The engine isn’t ready yet.")
            return
        }
        do {
            let trimmedSave = savePath?.trimmingCharacters(in: .whitespacesAndNewlines)
            let torrent = try await client.addMagnet(
                uri: uri,
                savePath: (trimmedSave?.isEmpty == false) ? trimmedSave : nil,
                awaitSelection: true
            )
            noteSource(source, for: torrent)
            upsert(torrent)
            selectedTorrentIDs = isVisible(torrent, matching: searchQuery) ? [torrent.id] : []
            lastError = nil
            if !isWindowVisible {
                syncStreamsForVisibility()
            }
            announceIfAwaiting(torrent, source: source)
        } catch {
            lastError = error.localizedDescription
        }
    }

    @discardableResult
    func addTorrentFile(url: URL, savePath: String? = nil, source: AddSource = .other) async -> Bool {
        guard let client else {
            if source != .watched { pendingURLs.append(url) }
            return false
        }
        let scoped = url.startAccessingSecurityScopedResource()
        defer {
            if scoped { url.stopAccessingSecurityScopedResource() }
        }
        do {
            let trimmedSave = savePath?.trimmingCharacters(in: .whitespacesAndNewlines)
            let torrent = try await client.addTorrentFile(
                fileURL: url,
                savePath: (trimmedSave?.isEmpty == false) ? trimmedSave : nil,
                awaitSelection: true
            )
            noteSource(source, for: torrent)
            upsert(torrent)
            selectedTorrentIDs = isVisible(torrent, matching: searchQuery) ? [torrent.id] : []
            lastError = nil
            if !isWindowVisible {
                syncStreamsForVisibility()
            }
            announceIfAwaiting(torrent, source: source)
            return true
        } catch {
            lastError = error.localizedDescription
            return false
        }
    }

    /// A janela de escolha abre ao adicionar, menos para a pasta vigiada, que espera em Chegando.
    private func announceIfAwaiting(_ torrent: Torrent, source: AddSource) {
        guard source != .watched, torrent.awaitingSelection == true, torrent.status != .error else { return }
        onAwaitingChoice?(torrent.id)
    }

    /// Baixar tudo da janela de escolha. Antes dos metadados, o motor guarda o pedido e marca
    /// tudo quando eles chegarem; com a lista conhecida, vale na hora.
    @discardableResult
    func downloadAll(_ torrent: Torrent, savePath: String? = nil) async -> Bool {
        guard let client else { return false }
        let request = UpdateFilesRequest(
            files: [],
            savePath: savePath.flatMap { $0 == torrent.savePath ? nil : $0 },
            selectAll: true
        )
        do {
            upsert(try await client.updateFiles(infoHash: torrent.id, request: request))
            if !isWindowVisible { syncStreamsForVisibility() }
            return true
        } catch {
            lastError = error.localizedDescription
            return false
        }
    }

    func togglePause(_ torrent: Torrent) async {
        if torrent.status == .paused { await resume(torrent) } else { await pause(torrent) }
    }

    /// Pausa ou retoma vários de uma vez, na ordem da lista.
    func setPaused(_ selection: [Torrent], paused: Bool) async {
        for torrent in selection {
            if paused, torrent.status != .paused { await pause(torrent) }
            if !paused, torrent.status == .paused { await resume(torrent) }
        }
    }

    /// Tira da lista os torrents pedidos, selecionados ou não (menu de contexto e atalhos).
    func remove(_ selection: [Torrent], deleteFiles: Bool) async {
        var problems: [String] = []
        for torrent in selection {
            if let problem = await remove(torrent, deleteFiles: deleteFiles) { problems.append(problem) }
        }
        report(problems)
    }

    private func noteSource(_ source: AddSource, for torrent: Torrent) {
        // Um torrent que já estava na fila mantém a origem da primeira inclusão.
        guard sources[torrent.id] == nil, torrent.awaitingSelection == true else { return }
        sources[torrent.id] = source
    }

    /// Baixar da folha: manda a seleção inteira, marcados e desmarcados, num PUT só.
    /// A pasta só vai quando mudou; a ordem da folha vai sempre, para o "Baixar em ordem"
    /// seguir o que a pessoa viu (decisão de 10/12).
    func chooseFiles(
        _ torrent: Torrent,
        selected: Set<Int>,
        savePath: String? = nil,
        sequential: Bool = false,
        order: [Int] = []
    ) async -> Bool {
        guard let client, !selected.isEmpty else { return false }
        let request = Self.choiceRequest(torrent, selected: selected, savePath: savePath, sequential: sequential, order: order)
        do {
            upsert(try await client.updateFiles(infoHash: torrent.id, request: request))
            return true
        } catch {
            lastError = error.localizedDescription
            return false
        }
    }

    nonisolated static func choiceRequest(
        _ torrent: Torrent,
        selected: Set<Int>,
        savePath: String?,
        sequential: Bool,
        order: [Int]
    ) -> UpdateFilesRequest {
        UpdateFilesRequest(
            files: torrent.files.map { FileSelectionUpdate(index: $0.index, selected: selected.contains($0.index)) },
            savePath: savePath.flatMap { $0 == torrent.savePath ? nil : $0 },
            sequential: sequential,
            order: order
        )
    }

    /// Localizar pasta: o motor troca a pasta que sumiu, confere o que já baixou e retoma.
    func locate(_ torrent: Torrent, at path: String) async {
        guard let client else { return }
        do {
            upsert(try await client.locate(infoHash: torrent.id, savePath: path))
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

    func verify(_ torrent: Torrent) async {
        guard let client else { return }
        do {
            upsert(try await client.verify(infoHash: torrent.id))
        } catch {
            lastError = error.localizedDescription
        }
    }

    func removeSelected(_ torrent: Torrent, deleteFiles: Bool) async {
        await removeSelected([torrent], deleteFiles: deleteFiles)
    }

    /// Remove os selecionados em ordem e junta num só alerta o que deu errado, com o nome de cada um.
    func removeSelected(_ selection: [Torrent], deleteFiles: Bool) async {
        var problems: [String] = []
        for torrent in selection where selectedTorrentIDs.contains(torrent.id) {
            if let problem = await remove(torrent, deleteFiles: deleteFiles) {
                problems.append(problem)
            }
        }
        report(problems)
    }

    /// Devolve a explicação com o nome do torrent quando algo falhou, ou nil quando deu certo.
    @discardableResult
    func remove(_ torrent: Torrent, deleteFiles: Bool) async -> String? {
        guard let client else { return nil }
        do {
            let response = try await client.remove(infoHash: torrent.infoHash, deleteFiles: deleteFiles)
            torrents.removeAll { $0.id == torrent.infoHash }
            sources.removeValue(forKey: torrent.infoHash)
            knownCompletion.removeValue(forKey: torrent.infoHash)
            returnedTransitions.remove(torrent.infoHash)
            selectedTorrentIDs.remove(torrent.id)
            errorText.removeValue(forKey: torrent.id)
            errorSources.removeValue(forKey: torrent.id)
            if !isWindowVisible {
                syncStreamsForVisibility()
            }
            var problems: [String] = []
            if let filesError = response.filesError, !filesError.isEmpty {
                problems.append(filesError)
            }
            let files = response.trashFiles ?? []
            let dirs = response.trashDirs ?? []
            if deleteFiles, !files.isEmpty || !dirs.isEmpty {
                let trasher = self.trasher
                if let problem = await Task.detached(operation: { trasher.trash(files: files, dirs: dirs) }).value {
                    problems.append(problem)
                }
            }
            return problems.isEmpty ? nil : "\(torrent.name): " + problems.joined(separator: " ")
        } catch {
            return "\(torrent.name): \(error.localizedDescription)"
        }
    }

    /// A folha da faxina é uma foto de quando abriu: confere a etapa de novo antes de cada DELETE.
    func performCleanup(_ actions: [(torrent: Torrent, deleteFiles: Bool)]) async {
        var problems: [String] = []
        for item in actions {
            guard let current = torrents.first(where: { $0.id == item.torrent.id }) else { continue }
            guard current.cycleStage == .returned else {
                problems.append(tr("\(current.name): saiu de Devolvidos enquanto a faxina estava aberta e ficou na lista.",
                                   "\(current.name): left Given back while tidying up was open and stayed in the list."))
                continue
            }
            if let problem = await remove(current, deleteFiles: item.deleteFiles) {
                problems.append(problem)
            }
        }
        report(problems)
    }

    private func report(_ problems: [String]) {
        guard !problems.isEmpty else { return }
        lastError = problems.joined(separator: "\n\n")
    }

    func updateFiles(_ torrent: Torrent, updates: [FileSelectionUpdate]) async {
        guard let client, !updates.isEmpty, fileUpdates.insert(torrent.id).inserted else { return }
        defer { fileUpdates.remove(torrent.id) }
        do {
            upsert(try await client.updateFiles(infoHash: torrent.id, updates: updates))
        } catch {
            lastError = error.localizedDescription
        }
    }

    func patchSettings(_ update: SettingsUpdate) async {
        guard let client, !isUpdatingSettings else { return }
        isUpdatingSettings = true
        defer { isUpdatingSettings = false }
        do {
            let updated = try await client.updateSettings(update)
            settings = updated
            defaultSavePath = updated.defaultSavePath
        } catch {
            lastError = error.localizedDescription
        }
    }

    private func bootstrapAndSync(client: EngineClient) async {
        do {
            let initial = try await client.getSettings()
            guard !Task.isCancelled else { return }
            settings = initial
            defaultSavePath = initial.defaultSavePath
        } catch {
            lastError = error.localizedDescription
        }

        do {
            let initial = try await client.fetchTorrents()
            guard !Task.isCancelled else { return }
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
        bootstrapTask = nil
        syncStreamsForVisibility()
    }

    private func syncStreamsForVisibility() {
        guard bootstrapTask == nil else { return }
        guard isEngineAvailable, let client else {
            cancelStreams()
            return
        }

        if isShowingTransfers {
            totalsTask?.cancel()
            totalsTask = nil
            isTotalsStreamActive = false
            requestSpeedHistory(client)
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
            historyTask?.cancel()
            historyTask = nil
            streamTask?.cancel()
            streamTask = nil
            stopChartAdvanceTimer()
            if totalsTask == nil {
                isTotalsStreamActive = true
                // Roda sozinho: SSE mode=totals com janela e painel fechados, para o selo do Dock
                // e a barra de menus. O motor só manda quando a soma das velocidades muda.
                totalsTask = Task { [weak self] in
                    await self?.runTotalsStream(client: client)
                }
            }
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

    private func requestSpeedHistory(_ client: EngineClient) {
        guard historyTask == nil else { return }
        historyTask = Task { [weak self] in
            guard let samples = try? await client.getSpeedHistory(), !Task.isCancelled,
                  let self, isShowingTransfers else { return }
            history.advance(to: clock())
            for sample in samples { _ = history.append(sample) }
            refreshChartBands()
            syncChartAdvanceTimer()
        }
    }

    func seedSpeedHistoryForTesting(_ samples: [SpeedSample], now: Date) {
        history = SpeedHistory()
        history.advance(to: now)
        for sample in samples { _ = history.append(sample) }
        refreshChartBands()
        syncChartAdvanceTimer()
    }

    private func refreshChartBands() {
        let updated = history.bands
        if chartBands != updated { chartBands = updated }
    }

    private func syncChartAdvanceTimer() {
        guard isShowingTransfers, history.hasSamples else {
            stopChartAdvanceTimer()
            return
        }
        guard chartAdvanceTask == nil else { return }
        isChartAdvanceActive = true
        // Roda sozinho: avança as faixas do gráfico nas viradas de 10 s com a janela aberta
        // enquanto houver alguma amostra nos últimos 10 minutos; para ao esvaziar ou fechar.
        chartAdvanceGeneration &+= 1
        let generation = chartAdvanceGeneration
        chartAdvanceTask = Task { [weak self] in
            await self?.runChartAdvanceLoop(generation: generation)
        }
    }

    private func stopChartAdvanceTimer() {
        chartAdvanceTask?.cancel()
        chartAdvanceTask = nil
        isChartAdvanceActive = false
    }

    private func runChartAdvanceLoop(generation: UInt64) async {
        defer {
            // Um laço cancelado que termina depois de a janela reabrir não apaga o laço novo.
            if chartAdvanceGeneration == generation {
                isChartAdvanceActive = false
                chartAdvanceTask = nil
            }
        }
        while !Task.isCancelled && isShowingTransfers && history.hasSamples {
            let now = clock()
            let next = SpeedHistory.nextBandBoundary(after: now)
            let waitSeconds = max(0.05, next.timeIntervalSince(now))
            do {
                try await sleepDuration(.seconds(waitSeconds))
            } catch {
                break
            }
            guard !Task.isCancelled, isShowingTransfers else { break }
            if history.advance(to: clock()) {
                refreshChartBands()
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
                        if totalDownloadSpeed != snapshot.totalDownloadSpeed {
                            totalDownloadSpeed = snapshot.totalDownloadSpeed
                        }
                        if totalUploadSpeed != snapshot.totalUploadSpeed {
                            totalUploadSpeed = snapshot.totalUploadSpeed
                        }
                        if let received = snapshot.lifetimeReceivedBytes, lifetimeReceivedBytes != received {
                            lifetimeReceivedBytes = received
                        }
                        if let sent = snapshot.lifetimeSentBytes, lifetimeSentBytes != sent {
                            lifetimeSentBytes = sent
                        }
                        var historyChanged = history.advance(to: snapshot.timestamp)
                        if let sample = snapshot.latestSpeedSample, sample != lastSpeedSample {
                            lastSpeedSample = sample
                            if history.append(sample) { historyChanged = true }
                        }
                        if historyChanged {
                            refreshChartBands()
                            syncChartAdvanceTimer()
                        }
                        applyTorrents(snapshot.torrents, allowNotifications: hasSeededInitialState)
                        hasSeededInitialState = true
                    case .returned(let returned):
                        applyReturned(returned)
                    case .completed(let completed):
                        notifyCompletion(completed)
                    case .totals:
                        break
                    }
                }
            } catch {
                if Task.isCancelled || !isEngineAvailable { break }
            }
            if Task.isCancelled || !isEngineAvailable { break }
            try? await Task.sleep(for: .seconds(1))
        }
    }

    private func runTotalsStream(client: EngineClient) async {
        while !Task.isCancelled && isEngineAvailable {
            do {
                for try await event in client.events(mode: .totals) {
                    if Task.isCancelled || !isEngineAvailable { break }
                    if case .totals(let totals) = event {
                        if totalDownloadSpeed != totals.totalDownloadSpeed {
                            totalDownloadSpeed = totals.totalDownloadSpeed
                        }
                        if totalUploadSpeed != totals.totalUploadSpeed {
                            totalUploadSpeed = totals.totalUploadSpeed
                        }
                    }
                }
            } catch {
                if Task.isCancelled || !isEngineAvailable { break }
            }
            if Task.isCancelled || !isEngineAvailable { break }
            try? await Task.sleep(for: .seconds(2))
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
                    case .snapshot, .totals:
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
        bootstrapTask?.cancel()
        bootstrapTask = nil
        historyTask?.cancel()
        historyTask = nil
        streamTask?.cancel()
        streamTask = nil
        lifecycleTask?.cancel()
        lifecycleTask = nil
        totalsTask?.cancel()
        totalsTask = nil
        if isTotalsStreamActive { isTotalsStreamActive = false }
        if totalDownloadSpeed != 0 { totalDownloadSpeed = 0 }
        if totalUploadSpeed != 0 { totalUploadSpeed = 0 }
        stopChartAdvanceTimer()
        if activeStreamMode != .none { activeStreamMode = .none }
    }

    private func processURLs(_ urls: [URL]) async {
        for url in urls {
            if url.scheme?.lowercased() == "magnet" {
                await addMagnet(uri: url.absoluteString, source: .browser)
            } else if url.isFileURL && url.pathExtension.lowercased() == "torrent" {
                await addTorrentFile(url: url, source: .torrentFile)
            }
        }
    }

    private func applyReturned(_ event: ReturnedEvent) {
        returnedTransitions.insert(event.infoHash)
        if let index = torrents.firstIndex(where: { $0.id == event.infoHash }),
           torrents[index].returned != true {
            var returned = torrents[index]
            returned.returned = true
            returned.ratio = max(returned.ratio ?? 0, 1)
            torrents[index] = returned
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
        updated.ratio = max(updated.ratio ?? 0, 1)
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
        let updated = returnedTransitions.isEmpty ? incoming : incoming.map(preservingReturned)
        if torrents != updated { torrents = updated }
        let arriving = hasDownloadingTorrent
        if isArriving != arriving { isArriving = arriving }
        if !sources.isEmpty {
            // A origem só importa enquanto o torrent espera a escolha.
            let waiting = Set(updated.lazy.filter { $0.awaitingSelection == true }.map(\.id))
            let kept = sources.filter { waiting.contains($0.key) }
            if kept.count != sources.count { sources = kept }
        }
        if isWindowVisible { refreshErrors(updated) }
    }

    private func refreshErrors(_ incoming: [Torrent]) {
        var active: Set<String> = []
        for torrent in incoming where torrent.status == .error {
            active.insert(torrent.id)
            recordError(torrent)
        }
        if errorText.count != active.count {
            errorText = errorText.filter { active.contains($0.key) }
            errorSources = errorSources.filter { active.contains($0.key) }
        }
    }

    private func recordError(_ torrent: Torrent) {
        guard torrent.status == .error, let error = torrent.error else {
            errorText.removeValue(forKey: torrent.id)
            errorSources.removeValue(forKey: torrent.id)
            return
        }
        let errorPath = error.path.flatMap { $0.isEmpty ? nil : $0 } ?? torrent.filesPath
        let source = ErrorSource(error: error, savePath: errorPath)
        guard errorSources[torrent.id] != source else { return }
        errorSources[torrent.id] = source
        var missingBytes: Int64?
        if error.code == .diskFull,
           let space = try? FileManager.default.attributesOfFileSystem(forPath: errorPath),
           let free = (space[.systemFreeSize] as? NSNumber)?.int64Value {
            missingBytes = max(0, torrent.totalBytes - torrent.downloadedBytes - free)
        }
        let nextText = TorrentErrorText(error: error, savePath: errorPath, missingBytes: missingBytes)
        if errorText[torrent.id] != nextText { errorText[torrent.id] = nextText }
    }

    private func upsert(_ torrent: Torrent) {
        if isWindowVisible { recordError(torrent) }
        if knownCompletion[torrent.infoHash] == nil {
            knownCompletion[torrent.infoHash] = torrent.isCompleted
        }
        if let idx = torrents.firstIndex(where: { $0.id == torrent.id }) {
            torrents[idx] = preservingReturned(torrent)
        } else {
            torrents.append(preservingReturned(torrent))
        }
        let arriving = hasDownloadingTorrent
        if isArriving != arriving { isArriving = arriving }
    }
}

struct RevealRequest: Equatable, Sendable {
    let id = UUID()
    let torrentID: String
}

/// De onde veio uma inclusão. A folha e a linha em espera dizem a origem.
enum AddSource: Equatable, Sendable {
    case browser
    case torrentFile
    case watched
    case pasted
    case other

    /// Linha de origem da folha (decisão E de 10/12).
    var label: String? {
        switch self {
        case .browser: return tr("Link magnet do navegador", "Magnet link from the browser")
        case .torrentFile: return tr("Arquivo .torrent", ".torrent file")
        case .watched: return tr("Da pasta vigiada", "From the watched folder")
        case .pasted: return tr("Link colado", "Pasted link")
        case .other: return nil
        }
    }
}
