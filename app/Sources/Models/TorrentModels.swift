import Foundation

enum TorrentStatus: String, Codable, Sendable, Hashable {
    case metadata
    case downloading
    case seeding
    case paused
    case verifying
    case error

    var displayLabel: String {
        switch self {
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
}

struct DeleteTorrentResponse: Codable, Sendable {
    let deleted: Bool
    let infoHash: String
    let deletedFiles: Bool
}

struct APIErrorPayload: Codable, Sendable {
    let error: String
    let message: String
}

enum SidebarFilter: String, CaseIterable, Identifiable, Sendable {
    case all = "Todos"
    case downloading = "Baixando"
    case seeding = "Semeando"
    case returned = "Devolvidos"
    case paused = "Pausados"

    var id: String { rawValue }

    func matches(_ torrent: Torrent) -> Bool {
        self == .all || self == Self.stateFilter(for: torrent)
    }

    private static func stateFilter(for torrent: Torrent) -> SidebarFilter? {
        switch torrent.status {
        case .metadata, .downloading: return .downloading
        case .seeding: return torrent.returned == true ? .returned : .seeding
        case .paused: return .paused
        case .verifying, .error: return nil
        }
    }

    static func counts(in torrents: [Torrent]) -> [SidebarFilter: Int] {
        var result: [SidebarFilter: Int] = [.all: torrents.count]
        for torrent in torrents {
            if let filter = stateFilter(for: torrent) { result[filter, default: 0] += 1 }
        }
        return result
    }
}

struct SettingsUpdate: Encodable, Sendable {
    var defaultSavePath: String?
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
    static let brazil = Locale(identifier: "pt_BR")

    private static let decimal = FloatingPointFormatStyle<Double>(locale: brazil)
        .precision(.fractionLength(0...1))
        .grouping(.never)

    private static let ratioStyle = decimal.precision(.fractionLength(0...2))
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

    static func percent(_ fraction: Double) -> String {
        "\(Int((min(max(fraction, 0), 1) * 100).rounded()))%"
    }

    static func ratio(_ value: Double) -> String {
        value.formatted(ratioStyle)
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
        if text.isEmpty || text == "sem limite" { return 0 }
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
        if value == 0 { return "Sem limite" }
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

    var bands: [Band?] {
        guard let referenceBand else { return Array(repeating: nil, count: Self.count) }
        return (Self.firstBand(endingAt: referenceBand)...referenceBand).map { accumulated[$0]?.average }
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
            short = "Disco desconectado"
            if let volume {
                explanation = "A pasta dele fica no disco “\(volume)”, que não está conectado. Conecte o disco e tente de novo."
            } else {
                explanation = error.message
            }
        case .missingFolder:
            short = "Pasta não encontrada"
            explanation = "A pasta dele (\(savePath)) não existe mais. Recrie a pasta ou mova os arquivos de volta e tente de novo."
        case .diskFull:
            if let missingBytes, missingBytes > 0 {
                short = "Disco cheio · faltam \(Formatters.bytes(missingBytes))"
            } else {
                short = "Disco cheio"
            }
            explanation = "O disco onde ele baixa ficou sem espaço. Libere espaço e tente de novo."
        case .other:
            short = "Parou com erro"
            explanation = error.message
        }
    }
}
