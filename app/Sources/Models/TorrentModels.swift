import Foundation

enum TorrentStatus: String, Codable, Sendable, Hashable {
    case metadata
    case awaitingSelection = "awaiting_selection"
    case moving
    case downloading
    case seeding
    case paused
    case verifying
    case error

    var displayLabel: String {
        switch self {
        case .awaitingSelection, .moving: return CycleStage.arriving.rawValue
        case .metadata: return "Obtendo metadados"
        case .downloading: return "Baixando"
        case .seeding: return "Semeando"
        case .paused: return "Pausado"
        case .verifying: return "Verificando"
        case .error: return "Erro"
        }
    }
}

enum FilePriority: String, Codable, Sendable, Hashable {
    case normal
    case high
}

enum TorrentErrorCode: String, Codable, Sendable, Hashable {
    case missingFolder = "missing_folder"
    case volumeOffline = "volume_offline"
    case diskFull = "disk_full"
    case other
}

struct TorrentError: Codable, Hashable, Sendable {
    let code: TorrentErrorCode
    let message: String
    /// Pasta a que o erro se refere (destino final ou incompletos).
    var path: String? = nil

    /// Localizar pasta só existe quando a pasta sumiu (decisão de 10/12).
    var canLocate: Bool { code == .missingFolder || code == .volumeOffline }
}

struct SpeedSample: Codable, Hashable, Sendable {
    let timestamp: String
    let downloadSpeed: Int64
    let uploadSpeed: Int64
}

struct TorrentFile: Codable, Identifiable, Hashable, Sendable {
    let index: Int
    let path: String
    let length: Int64
    let completedBytes: Int64
    let progress: Double
    var selected: Bool
    let priority: FilePriority?

    var id: Int { index }

    var fileName: String {
        (path as NSString).lastPathComponent
    }
}

struct Torrent: Codable, Identifiable, Hashable, Sendable {
    let infoHash: String
    let name: String
    let status: TorrentStatus
    let error: TorrentError?
    let isCompleted: Bool
    let progress: Double
    let totalBytes: Int64
    let downloadedBytes: Int64
    let receivedBytes: Int64?
    let sentBytes: Int64?
    var ratio: Double?
    var returned: Bool?
    let returnedAt: String?
    let downloadSpeed: Int64
    let uploadSpeed: Int64
    let etaSeconds: Int64?
    let activePeers: Int
    let totalPeers: Int
    let savePath: String
    let addedAt: String
    var awaitingSelection: Bool? = nil
    var sequential: Bool? = nil
    var downloadPath: String? = nil
    var lastKnownPath: String? = nil
    let hasMetadata: Bool
    let files: [TorrentFile]

    var id: String { infoHash }
}

struct SnapshotEvent: Codable, Sendable {
    let timestamp: String
    let totalDownloadSpeed: Int64
    let totalUploadSpeed: Int64
    let lifetimeReceivedBytes: Int64?
    let lifetimeSentBytes: Int64?
    let latestSpeedSample: SpeedSample?
    let torrents: [Torrent]
}

struct CompletedEvent: Codable, Sendable, Equatable {
    let infoHash: String
    let name: String
}

/// Soma das velocidades, do SSE mode=totals (selo do Dock e barra de menus com a janela fechada).
struct TotalsEvent: Codable, Sendable, Equatable {
    let totalDownloadSpeed: Int64
    let totalUploadSpeed: Int64
}

struct ReturnedEvent: Codable, Sendable, Equatable {
    let infoHash: String
    let name: String
}

struct EngineStats: Codable, Sendable, Equatable {
    let lifetimeReceivedBytes: Int64
    let lifetimeSentBytes: Int64
}

struct SpeedHistoryResponse: Codable, Sendable, Equatable {
    let samples: [SpeedSample]
}

struct TorrentsListResponse: Codable, Sendable {
    let torrents: [Torrent]
}

struct EngineSettings: Codable, Sendable {
    let defaultSavePath: String
    var incompletePath: String? = nil
    var useIncompletePath: Bool? = nil
    let listenPort: Int?
    let downloadLimit: Int64?
    let uploadLimit: Int64?
    let lightMode: Bool?
    let lightDownloadLimit: Int64?
    let lightUploadLimit: Int64?
}

struct AddMagnetRequest: Codable, Sendable {
    let uri: String
    let savePath: String?
    let paused: Bool
    var awaitSelection: Bool = false
}

struct LocationRequest: Codable, Sendable {
    let savePath: String
}

struct FileSelectionUpdate: Codable, Sendable {
    let index: Int
    let selected: Bool?
    let priority: FilePriority?

    init(index: Int, selected: Bool? = nil, priority: FilePriority? = nil) {
        self.index = index
        self.selected = selected
        self.priority = priority
    }
}

struct UpdateFilesRequest: Codable, Sendable {
    let files: [FileSelectionUpdate]
    /// Só durante a espera pela escolha: o destino final escolhido na folha.
    var savePath: String? = nil
    /// Baixar em ordem: um arquivo por vez, na ordem de `order`.
    var sequential: Bool? = nil
    /// Índices na ordem em que a folha mostra os arquivos.
    var order: [Int]? = nil
    /// Baixar tudo: só durante a espera; antes dos metadados, vale quando eles chegarem.
    var selectAll: Bool? = nil
}

/// Resposta do DELETE. O motor não apaga arquivo: com deleteFiles, lista o que
/// conferiu como do torrent, e o app manda para a Lixeira (decisão de 09/12).
struct DeleteTorrentResponse: Codable, Sendable {
    let deleted: Bool
    let infoHash: String
    /// Arquivos do torrent que vão para a Lixeira.
    let trashFiles: [String]?
    /// Pastas da árvore do torrent, da mais funda para a mais rasa, que saem se ficarem vazias.
    let trashDirs: [String]?
    let filesError: String?

    init(deleted: Bool, infoHash: String, trashFiles: [String] = [], trashDirs: [String] = [], filesError: String? = nil) {
        self.deleted = deleted
        self.infoHash = infoHash
        self.trashFiles = trashFiles
        self.trashDirs = trashDirs
        self.filesError = filesError
    }
}

struct APIErrorPayload: Codable, Sendable {
    let error: String
    let message: String
}

enum CycleStage: String, CaseIterable, Identifiable, Sendable {
    case arriving = "Chegando"
    case ready = "Prontos"
    case returned = "Devolvidos"

    var id: String { rawValue }

    var title: String {
        switch self {
        case .arriving: return tr("Chegando", "Arriving")
        case .ready: return tr("Prontos", "Ready")
        case .returned: return tr("Devolvidos", "Given back")
        }
    }

    static func stage(for torrent: Torrent) -> CycleStage {
        if torrent.status == .metadata
            || torrent.status == .downloading
            || torrent.status == .verifying
            || !torrent.isCompleted {
            return .arriving
        }
        return torrent.returned == true ? .returned : .ready
    }
}

extension Torrent {
    var cycleStage: CycleStage { CycleStage.stage(for: self) }

    var isReturnedDownloading: Bool {
        cycleStage == .arriving && returned == true
    }

    /// O que está no disco, inclusive arquivos já baixados e depois desmarcados.
    /// Apagar com os arquivos leva a pasta inteira, então a faxina soma por aqui.
    var diskBytes: Int64 {
        guard !files.isEmpty else { return downloadedBytes }
        return files.reduce(Int64(0)) { $0 + $1.completedBytes }
    }

        var remainingBytes: Int64 {
        max(0, totalBytes - downloadedBytes)
    }

    var remainingToReturnBytes: Int64 {
        let base = max(receivedBytes ?? 0, downloadedBytes)
        let sent = sentBytes ?? 0
        return max(0, base - sent)
    }

    /// Espera a escolha dos arquivos com a lista já conhecida.
    var isAwaitingChoice: Bool {
        awaitingSelection == true && hasMetadata && status != .error
    }

    /// Pasta onde os arquivos estão agora: Incompletos enquanto baixa lá, senão o destino.
    var filesPath: String {
        if let downloadPath, !downloadPath.isEmpty { return downloadPath }
        return savePath
    }

    var canOpen: Bool {
        files.contains(where: { $0.selected && $0.completedBytes >= $0.length })
    }
}

enum SidebarFilter: String, CaseIterable, Identifiable, Sendable {
    case all = "Tudo"
    case arriving = "Chegando"
    case ready = "Prontos"
    case returned = "Devolvidos"

    var id: String { rawValue }

    var title: String {
        switch self {
        case .all: return tr("Tudo", "All")
        case .arriving: return tr("Chegando", "Arriving")
        case .ready: return tr("Prontos", "Ready")
        case .returned: return tr("Devolvidos", "Given back")
        }
    }

    /// Atalho do filtro: Cmd-1 a Cmd-4.
    var shortcutKey: Character {
        switch self {
        case .all: return "1"
        case .arriving: return "2"
        case .ready: return "3"
        case .returned: return "4"
        }
    }

    var stage: CycleStage? {
        switch self {
        case .all: return nil
        case .arriving: return .arriving
        case .ready: return .ready
        case .returned: return .returned
        }
    }

    func matches(_ torrent: Torrent) -> Bool {
        guard let stage else { return true }
        return torrent.cycleStage == stage
    }

    static func counts(in torrents: [Torrent]) -> [SidebarFilter: Int] {
        var result: [SidebarFilter: Int] = [.all: torrents.count, .arriving: 0, .ready: 0, .returned: 0]
        for torrent in torrents {
            switch torrent.cycleStage {
            case .arriving: result[.arriving, default: 0] += 1
            case .ready: result[.ready, default: 0] += 1
            case .returned: result[.returned, default: 0] += 1
            }
        }
        return result
    }
}

struct SettingsUpdate: Encodable, Sendable {
    var defaultSavePath: String?
    var incompletePath: String?
    var useIncompletePath: Bool?
    var downloadLimit: Int64?
    var uploadLimit: Int64?
    var lightMode: Bool?
    var lightDownloadLimit: Int64?
    var lightUploadLimit: Int64?
}

enum TorrentSort: String, CaseIterable, Identifiable {
    case recent = "Mais recentes"
    case name = "Nome"
    case size = "Tamanho"
    case speed = "Velocidade"

    var id: String { rawValue }

    var title: String {
        switch self {
        case .recent: return tr("Mais recentes", "Most recent")
        case .name: return tr("Nome", "Name")
        case .size: return tr("Tamanho", "Size")
        case .speed: return tr("Velocidade", "Speed")
        }
    }

    func orders(_ first: Torrent, before second: Torrent) -> Bool {
        switch self {
        case .recent: break
        case .name:
            let comparison = first.name.localizedStandardCompare(second.name)
            if comparison != .orderedSame { return comparison == .orderedAscending }
        case .size:
            if first.totalBytes != second.totalBytes { return first.totalBytes > second.totalBytes }
        case .speed:
            let firstSpeed = first.downloadSpeed > 0 ? first.downloadSpeed : first.uploadSpeed
            let secondSpeed = second.downloadSpeed > 0 ? second.downloadSpeed : second.uploadSpeed
            if firstSpeed != secondSpeed { return firstSpeed > secondSpeed }
        }
        if first.addedAt != second.addedAt { return first.addedAt > second.addedAt }
        return first.id < second.id
    }
}

enum Formatters {
    /// Mantido para o que já fala sempre em português (limites de velocidade no campo).
    static let brazil = Locale(identifier: "pt_BR")

    static var locale: Locale { AppLanguage.current.locale }

    private static var decimal: FloatingPointFormatStyle<Double> {
        FloatingPointFormatStyle<Double>(locale: locale)
            .precision(.fractionLength(0...1))
            .grouping(.never)
    }

    private static var ratioStyle: FloatingPointFormatStyle<Double> { decimal.precision(.fractionLength(0...2)) }
    private static let units = ["B", "KB", "MB", "GB", "TB", "PB", "EB"]

    static func bytes(_ value: Int64) -> String {
        var amount = Double(max(0, value))
        var unitIndex = 0
        while amount >= 999.95, unitIndex + 1 < units.count {
            amount /= 1000
            unitIndex += 1
        }
        return "\(amount.formatted(decimal)) \(units[unitIndex])"
    }

    static func speed(_ bytesPerSec: Int64) -> String {
        "\(bytes(bytesPerSec))/s"
    }

    /// Só o número da velocidade em MB/s, para o gráfico e as linhas ("9,8").
    static func megabytesPerSecond(_ bytesPerSec: Int64) -> String {
        let value = Double(max(0, bytesPerSec)) / 1_000_000
        let style = FloatingPointFormatStyle<Double>(locale: locale)
            .precision(.fractionLength(value >= 100 || value == 0 ? 0...0 : 1...1))
            .grouping(.never)
        return value.formatted(style)
    }

    static func percent(_ fraction: Double) -> String {
        "\(Int((min(max(fraction, 0), 1) * 100).rounded(.down)))%"
    }

    static func ratio(_ value: Double) -> String {
        value.formatted(ratioStyle)
    }

    /// Razão sempre com uma casa ao lado do ícone ("1,0", "0,42"), como na especificação.
    static func ratioShort(_ value: Double) -> String {
        let clamped = max(0, value)
        let style = FloatingPointFormatStyle<Double>(locale: locale)
            .precision(.fractionLength(clamped < 1 ? 2...2 : 1...1))
            .grouping(.never)
        return clamped.formatted(style)
    }

    static func count(_ value: Int) -> String {
        value.formatted(.number.locale(locale))
    }

    static func eta(_ seconds: Int64) -> String {
        if seconds >= 3600 {
            let minutes = (seconds % 3600) / 60
            return minutes == 0 ? "\(seconds / 3600) h" : "\(seconds / 3600) h \(minutes) min"
        }
        if seconds >= 60 { return "\(seconds / 60) min" }
        return "\(max(0, seconds)) s"
    }
}

enum SpeedLimit {
    enum Direction: Hashable {
        case download
        case upload

        func value(in settings: EngineSettings) -> Int64 {
            switch (self, settings.lightMode == true) {
            case (.download, false): return settings.downloadLimit ?? 0
            case (.upload, false): return settings.uploadLimit ?? 0
            case (.download, true): return settings.lightDownloadLimit ?? 0
            case (.upload, true): return settings.lightUploadLimit ?? 0
            }
        }

        func update(_ value: Int64, light: Bool) -> SettingsUpdate {
            switch (self, light) {
            case (.download, false): return SettingsUpdate(downloadLimit: value)
            case (.upload, false): return SettingsUpdate(uploadLimit: value)
            case (.download, true): return SettingsUpdate(lightDownloadLimit: value)
            case (.upload, true): return SettingsUpdate(lightUploadLimit: value)
            }
        }
    }

    enum Invalid: String, LocalizedError {
        case malformed = "Informe um limite em KB/s, MB/s ou GB/s."
        case maximum = "O máximo é 1 GB/s"

        var errorDescription: String? { rawValue }
    }

    private static let pattern = try! NSRegularExpression(
        pattern: #"^([0-9]+(?:[.,][0-9]+)?)\s*(?:(b|kb|mb|gb)\s*/\s*s)?$"#
    )

    static func parse(_ input: String) throws -> Int64 {
        let text = input.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        if text.isEmpty || text == "sem limite" || text == "no limit" { return 0 }
        let nsText = text as NSString
        guard let match = pattern.firstMatch(in: text, range: NSRange(location: 0, length: nsText.length)),
              let amount = Double(nsText.substring(with: match.range(at: 1)).replacingOccurrences(of: ",", with: ".")) else {
            throw Invalid.malformed
        }
        let unit = match.range(at: 2).location == NSNotFound ? "mb" : nsText.substring(with: match.range(at: 2))
        let multipliers: [String: Double] = ["b": 1, "kb": 1_000, "mb": 1_000_000, "gb": 1_000_000_000]
        let bytes = amount * (multipliers[unit] ?? 1_000_000)
        guard bytes <= 1_000_000_000 else { throw Invalid.maximum }
        return bytes == 0 ? 0 : max(1, Int64(bytes.rounded()))
    }

    static func fieldText(_ value: Int64) -> String {
        if value == 0 { return tr("Sem limite", "No limit") }
        if value.isMultiple(of: 1_000_000_000) { return "\(value / 1_000_000_000) GB/s" }
        if value.isMultiple(of: 1_000_000) { return "\(value / 1_000_000) MB/s" }
        if value.isMultiple(of: 1_000) { return "\(value / 1_000) KB/s" }
        return "\(value) B/s"
    }
}

struct SpeedHistory {
    struct Band: Equatable {
        var downloadSpeed: Double
        var uploadSpeed: Double
    }

    private static let count = 60
    private static let interval: Int64 = 10
    private static let dateParser = Date.ISO8601FormatStyle()
    private static let fractionalDateParser = Date.ISO8601FormatStyle(includingFractionalSeconds: true)

    private struct Accumulator {
        var samples: [Int64: SpeedSample] = [:]
        var downloadTotal: Double = 0
        var uploadTotal: Double = 0

        mutating func append(_ sample: SpeedSample, at second: Int64) -> Bool {
            guard samples[second] != sample else { return false }
            let previous = samples.updateValue(sample, forKey: second)
            downloadTotal += Double(sample.downloadSpeed) - Double(previous?.downloadSpeed ?? 0)
            uploadTotal += Double(sample.uploadSpeed) - Double(previous?.uploadSpeed ?? 0)
            return true
        }

        var average: Band {
            let count = Double(samples.count)
            return Band(downloadSpeed: downloadTotal / count, uploadSpeed: uploadTotal / count)
        }
    }

    private var accumulated: [Int64: Accumulator] = [:]
    private var referenceBand: Int64?

    mutating func append(_ sample: SpeedSample) -> Bool {
        guard let date = Self.parse(sample.timestamp) else { return false }
        let second = Int64(date.timeIntervalSince1970.rounded(.down))
        let band = second / Self.interval
        _ = advance(toBand: band)
        guard let referenceBand, band >= Self.firstBand(endingAt: referenceBand) else { return false }
        return accumulated[band, default: Accumulator()].append(sample, at: second)
    }

    @discardableResult
    mutating func advance(to timestamp: String) -> Bool {
        guard let date = Self.parse(timestamp) else { return false }
        return advance(to: date)
    }

    @discardableResult
    mutating func advance(to date: Date) -> Bool {
        advance(toBand: Int64(date.timeIntervalSince1970.rounded(.down)) / Self.interval)
    }

    private mutating func advance(toBand band: Int64) -> Bool {
        if let referenceBand {
            guard band > referenceBand else { return false }
            let first = Self.firstBand(endingAt: band)
            if first > referenceBand {
                accumulated.removeAll(keepingCapacity: true)
            } else {
                for expired in Self.firstBand(endingAt: referenceBand)..<first {
                    accumulated.removeValue(forKey: expired)
                }
            }
        }
        referenceBand = band
        return true
    }

    private static func firstBand(endingAt band: Int64) -> Int64 {
        band - Int64(count - 1)
    }

    private static func parse(_ timestamp: String) -> Date? {
        (try? dateParser.parse(timestamp)) ?? (try? fractionalDateParser.parse(timestamp))
    }

    var hasSamples: Bool {
        !accumulated.isEmpty
    }

    static func nextBandBoundary(after date: Date) -> Date {
        let second = Int64(date.timeIntervalSince1970.rounded(.down))
        let nextSecond = ((second / Self.interval) + 1) * Self.interval
        return Date(timeIntervalSince1970: TimeInterval(nextSecond))
    }

    var bands: [Band?] {
        guard let referenceBand else { return Array(repeating: nil, count: Self.count) }
        return (Self.firstBand(endingAt: referenceBand)...referenceBand).map { accumulated[$0]?.average }
    }
}

struct WaterlineCurve: Equatable, Sendable {
    static let bandCount = 60
    static let scaleFloor: Double = 64_000

    let uploadNormalized: [Double]
    let downloadNormalized: [Double]
    /// Picos dos últimos 10 minutos, em bytes por segundo, para o resumo falado.
    let uploadPeak: Double
    let downloadPeak: Double

    init(bands: [SpeedHistory.Band?]) {
        let padded: [SpeedHistory.Band?]
        if bands.count == Self.bandCount {
            padded = bands
        } else if bands.count > Self.bandCount {
            padded = Array(bands.suffix(Self.bandCount))
        } else {
            padded = Array(repeating: nil, count: Self.bandCount - bands.count) + bands
        }

        uploadPeak = padded.lazy.compactMap { $0?.uploadSpeed }.max() ?? 0
        downloadPeak = padded.lazy.compactMap { $0?.downloadSpeed }.max() ?? 0
        let uploadScale = max(Self.scaleFloor, uploadPeak)
        let downloadScale = max(Self.scaleFloor, downloadPeak)

        uploadNormalized = padded.map { band in
            guard let value = band?.uploadSpeed, value > 0 else { return 0 }
            return min(1, value / uploadScale)
        }
        downloadNormalized = padded.map { band in
            guard let value = band?.downloadSpeed, value > 0 else { return 0 }
            return min(1, value / downloadScale)
        }
    }

    func points(values: [Double], width: CGFloat, baseline: CGFloat, amplitude: CGFloat, upward: Bool) -> [CGPoint] {
        guard !values.isEmpty, width > 0 else { return [] }
        let step = width / CGFloat(values.count)
        let sign: CGFloat = upward ? -1 : 1
        return values.enumerated().map { index, value in
            CGPoint(
                x: (CGFloat(index) + 0.5) * step,
                y: baseline + sign * amplitude * CGFloat(min(max(value, 0), 1))
            )
        }
    }

    // Tangentes cúbicas monótonas de Fritsch-Carlson: curva suave que passa por todos os
    // pontos e nunca atravessa a linha d'água em faixas sem dado.
    static func monotoneTangents(for points: [CGPoint]) -> [CGFloat] {
        let n = points.count
        guard n > 1 else { return Array(repeating: 0, count: n) }

        var slopes = [CGFloat](repeating: 0, count: n - 1)
        for i in 0..<(n - 1) {
            let dx = points[i + 1].x - points[i].x
            slopes[i] = dx > 0 ? (points[i + 1].y - points[i].y) / dx : 0
        }

        var tangents = [CGFloat](repeating: 0, count: n)
        tangents[0] = slopes[0]
        tangents[n - 1] = slopes[n - 2]

        for i in 1..<(n - 1) {
            if slopes[i - 1] * slopes[i] <= 0 {
                tangents[i] = 0
            } else {
                tangents[i] = (slopes[i - 1] + slopes[i]) * 0.5
            }
        }

        for i in 0..<(n - 1) {
            let slope = slopes[i]
            if slope == 0 {
                tangents[i] = 0
                tangents[i + 1] = 0
            } else {
                let a = tangents[i] / slope
                let b = tangents[i + 1] / slope
                let sumSq = a * a + b * b
                if sumSq > 9 {
                    let tau = 3 / sqrt(sumSq)
                    tangents[i] = tau * a * slope
                    tangents[i + 1] = tau * b * slope
                }
            }
        }
        return tangents
    }
}

struct TorrentErrorText: Equatable {
    let short: String
    let explanation: String

    init(error: TorrentError, savePath: String, missingBytes: Int64? = nil) {
        switch error.code {
        case .volumeOffline:
            let volume = savePath.hasPrefix("/Volumes/")
                ? savePath.dropFirst("/Volumes/".count).split(separator: "/").first.map(String.init)
                : nil
            short = tr("Disco desconectado", "Disk disconnected")
            if let volume {
                explanation = tr("O disco “\(volume)” foi desconectado. Conecte o disco de novo, ou mostre onde a pasta está agora.",
                                  "The disk “\(volume)” was disconnected. Connect it again, or show where the folder is now.")
            } else {
                explanation = error.message
            }
        case .missingFolder:
            short = tr("Pasta não encontrada", "Folder not found")
            let name = (savePath as NSString).lastPathComponent
            explanation = tr("A pasta “\(name)” não está mais onde estava. Mostre onde ela está agora, ou crie a pasta de novo e tente de novo.",
                              "The folder “\(name)” isn’t where it was. Show where it is now, or create it again and retry.")
        case .diskFull:
            if let missingBytes, missingBytes > 0 {
                short = tr("Disco cheio · faltam \(Formatters.bytes(missingBytes))", "Disk full · \(Formatters.bytes(missingBytes)) short")
            } else {
                short = tr("Disco cheio", "Disk full")
            }
            explanation = tr("O disco onde ele baixa ficou sem espaço. Libere espaço e tente de novo.",
                              "The disk it downloads to is full. Free up space and try again.")
        case .other:
            short = tr("Parou com erro", "Stopped with an error")
            explanation = error.message
        }
    }
}
