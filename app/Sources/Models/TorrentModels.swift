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
    let ratio: Double?
    let returned: Bool?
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
    case completed = "Concluídos"
    case paused = "Pausados"

    var id: String { rawValue }

    var systemImage: String {
        switch self {
        case .all: return "tray.full"
        case .downloading: return "arrow.down.circle"
        case .completed: return "checkmark.circle"
        case .paused: return "pause.circle"
        }
    }

    func matches(_ torrent: Torrent) -> Bool {
        switch self {
        case .all:
            return true
        case .downloading:
            return torrent.status == .downloading || torrent.status == .metadata
        case .completed:
            return torrent.isCompleted || torrent.status == .seeding
        case .paused:
            return torrent.status == .paused
        }
    }
}

enum Formatters {
    nonisolated(unsafe) private static let byteCountFormatter: ByteCountFormatter = {
        let f = ByteCountFormatter()
        f.countStyle = .file
        f.allowedUnits = [.useBytes, .useKB, .useMB, .useGB, .useTB]
        return f
    }()

    static func bytes(_ value: Int64) -> String {
        byteCountFormatter.string(fromByteCount: max(0, value))
    }

    static func speed(_ bytesPerSec: Int64) -> String {
        "\(bytes(bytesPerSec))/s"
    }

    static func eta(_ seconds: Int64?) -> String {
        guard let seconds, seconds >= 0 else { return "—" }
        let hrs = seconds / 3600
        let mins = (seconds % 3600) / 60
        let secs = seconds % 60
        if hrs > 0 {
            return String(format: "%dh %02dm", hrs, mins)
        }
        if mins > 0 {
            return String(format: "%dm %02ds", mins, secs)
        }
        return "\(secs)s"
    }
}
