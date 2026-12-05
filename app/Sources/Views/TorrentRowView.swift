import SwiftUI

struct TorrentRowView: View {
    let torrent: Torrent
    let onTogglePause: () -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            HStack(alignment: .firstTextBaseline, spacing: 8) {
                Image(systemName: statusIcon)
                    .foregroundStyle(statusColor)
                    .font(.body)

                Text(torrent.name)
                    .font(.headline)
                    .lineLimit(1)
                    .truncationMode(.middle)

                Spacer(minLength: 8)

                Text(torrent.status.displayLabel)
                    .font(.caption2.weight(.medium))
                    .foregroundStyle(statusColor)
                    .padding(.horizontal, 7)
                    .padding(.vertical, 2)
                    .background(statusColor.opacity(0.12), in: Capsule())

                Button(action: onTogglePause) {
                    Image(systemName: torrent.status == .paused ? "play.fill" : "pause.fill")
                        .font(.caption)
                }
                .buttonStyle(.borderless)
                .help(torrent.status == .paused ? "Retomar" : "Pausar")
            }

            ProgressView(value: torrent.progress, total: 1.0)
                .progressViewStyle(.linear)
                .tint(statusColor)

            HStack(spacing: 14) {
                Text(sizeSummary)
                    .font(.caption.monospacedDigit())
                    .foregroundStyle(.secondary)

                Text(String(format: "%.1f%%", torrent.progress * 100.0))
                    .font(.caption.monospacedDigit())
                    .foregroundStyle(.secondary)

                Spacer()

                HStack(spacing: 10) {
                    Label(Formatters.speed(torrent.downloadSpeed), systemImage: "arrow.down")
                        .foregroundStyle(torrent.downloadSpeed > 0 ? Color.primary : Color.secondary)
                    Label(Formatters.speed(torrent.uploadSpeed), systemImage: "arrow.up")
                        .foregroundStyle(.secondary)
                    Label(Formatters.eta(torrent.etaSeconds), systemImage: "clock")
                        .foregroundStyle(.secondary)
                    Label("\(torrent.activePeers)/\(torrent.totalPeers)", systemImage: "person.2")
                        .foregroundStyle(.secondary)
                }
                .font(.caption.monospacedDigit())
            }
        }
        .padding(.vertical, 6)
    }

    private var sizeSummary: String {
        if !torrent.hasMetadata {
            return "Aguardando metadados..."
        }
        return "\(Formatters.bytes(torrent.downloadedBytes)) / \(Formatters.bytes(torrent.totalBytes))"
    }

    private var statusIcon: String {
        switch torrent.status {
        case .metadata: return "magnifyingglass.circle"
        case .downloading: return "arrow.down.circle.fill"
        case .seeding: return "checkmark.circle.fill"
        case .paused: return "pause.circle.fill"
        case .verifying: return "arrow.triangle.2.circlepath.circle.fill"
        case .error: return "exclamationmark.triangle.fill"
        }
    }

    private var statusColor: Color {
        switch torrent.status {
        case .metadata: return .orange
        case .downloading: return .accentColor
        case .seeding: return .green
        case .paused: return .secondary
        case .verifying: return .orange
        case .error: return .red
        }
    }
}
