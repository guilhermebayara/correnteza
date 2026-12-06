import AppKit
import SwiftUI

struct TorrentRowView: View {
    let torrent: Torrent
    let error: TorrentErrorText?
    let compact: Bool
    let selected: Bool
    let expanded: Bool
    let onSelect: (Bool) -> Void
    let onExpand: () -> Void

    @State private var hovered = false

    var body: some View {
        HStack(spacing: 6) {
            if !compact {
                WindowCheckbox(label: "Selecionar \(torrent.name)", checked: selected) { onSelect(true) }
            }
            Button(action: onExpand) {
                Image(systemName: expanded ? "chevron.down" : "chevron.right")
                    .font(.system(size: 10, weight: .semibold))
                    .foregroundStyle(WindowColor.tertiary)
                    .frame(width: 22, height: 24)
                    .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .help(expanded ? "Ocultar arquivos" : "Mostrar arquivos")
            .accessibilityLabel(expanded ? "Ocultar arquivos de \(torrent.name)" : "Mostrar arquivos de \(torrent.name)")
            .opacity(torrent.files.isEmpty ? 0 : 1)
            .disabled(torrent.files.isEmpty)

            if compact {
                VStack(alignment: .leading, spacing: 5) {
                    HStack(spacing: 6) {
                        name
                        Spacer(minLength: 4)
                        hoverActions
                        speed
                    }
                    progressBar
                    status.font(.system(size: 11))
                }
            } else {
                VStack(alignment: .leading, spacing: 7) {
                    HStack(spacing: 8) {
                        name
                        Spacer(minLength: 2)
                        status.font(.system(size: 12))
                    }
                    progressBar
                }
                hoverActions
                speed.frame(width: 92, alignment: .trailing)
            }
        }
        .padding(.horizontal, 12)
        .padding(.vertical, 11)
        .background(selected ? WindowColor.selection : hovered ? WindowColor.hover : .clear,
                    in: RoundedRectangle(cornerRadius: 9))
        .contentShape(Rectangle())
        .onTapGesture { onSelect(false) }
        .onHover { hovered = $0 }
        .accessibilityAddTraits(selected ? .isSelected : [])
    }

    private var name: some View {
        Text(torrent.name)
            .font(.system(size: compact ? 13 : 14, weight: .medium))
            .lineLimit(1)
            .frame(minWidth: 24, alignment: .leading)
    }

    private var status: some View {
        HStack(spacing: 4) {
            if torrent.status == .error {
                Circle().fill(WindowColor.error).frame(width: 6, height: 6)
            }
            let details = Text(verbatim: statusText)
            let returnedMark = Text(" · ✓ Devolvido").foregroundColor(WindowColor.send)
            (isReturnedDownload ? Text("\(details)\(returnedMark)") : details)
                .lineLimit(1)
        }
        .monospacedDigit()
        .foregroundStyle(statusColor)
    }

    private var statusText: String {
        let progress = Formatters.percent(torrent.progress)
        switch torrent.status {
        case .downloading:
            let details = "\(progress) de \(Formatters.bytes(torrent.totalBytes))"
            return torrent.etaSeconds.map { "\(details) · \(Formatters.eta($0))" } ?? details
        case .metadata:
            return "Buscando informações do torrent"
        case .seeding:
            let state = torrent.returned == true ? "✓ Devolvido" : "Semeando"
            return "\(state) · razão \(Formatters.ratio(torrent.ratio ?? 0))"
        case .paused:
            return "Pausado · \(progress) de \(Formatters.bytes(torrent.totalBytes))"
        case .verifying:
            return "Verificando \(progress)"
        case .error:
            return error?.short ?? "Parou com erro"
        }
    }

    private var isReturnedDownload: Bool {
        torrent.status == .downloading && torrent.returned == true
    }

    private var statusColor: Color {
        if torrent.status == .error { return WindowColor.errorText }
        if torrent.status == .seeding, torrent.returned == true { return WindowColor.send }
        return WindowColor.secondary
    }

    private var progressColor: Color {
        switch torrent.status {
        case .downloading, .metadata, .verifying: return WindowColor.receive
        case .seeding: return WindowColor.send
        case .paused: return WindowColor.paused
        case .error: return WindowColor.error
        }
    }

    private var progressBar: some View {
        let value = torrent.status == .metadata ? 0 : torrent.status == .seeding ? 1 : torrent.progress
        return RoundedRectangle(cornerRadius: 2).fill(WindowColor.glyphTrack)
            .overlay {
                TorrentProgressShape(fraction: value).fill(progressColor)
            }
            .frame(height: 3)
            .accessibilityHidden(true)
    }

    @ViewBuilder
    private var speed: some View {
        Group {
            if torrent.status != .paused, torrent.downloadSpeed > 0 {
                Text("↓ \(Formatters.speed(torrent.downloadSpeed))").foregroundStyle(WindowColor.receive)
            } else if torrent.status != .paused, !isReturnedDownload, torrent.uploadSpeed > 0 {
                Text("↑ \(Formatters.speed(torrent.uploadSpeed))").foregroundStyle(WindowColor.send)
            } else {
                Color.clear.frame(width: 0, height: 0).accessibilityHidden(true)
            }
        }
        .font(.system(size: 13))
        .monospacedDigit()
        .lineLimit(1)
        .fixedSize()
    }

    @ViewBuilder
    private var hoverActions: some View {
        if hovered {
            if torrent.files.contains(where: { $0.selected && $0.completedBytes >= $0.length }) {
                Button("Abrir") { TorrentLocation.open(torrent) }
                    .buttonStyle(WindowButtonStyle.secondary(height: 26, fontSize: 12))
            }
            Button {
                TorrentLocation.reveal(torrent)
            } label: {
                Image(systemName: "folder")
                    .font(.system(size: 13))
                    .foregroundStyle(WindowColor.buttonText)
                    .frame(width: 26, height: 26)
                    .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .help("Mostrar no Finder")
            .accessibilityLabel("Mostrar no Finder")
        }
    }
}

private struct TorrentProgressShape: Shape {
    let fraction: Double

    func path(in rect: CGRect) -> Path {
        guard fraction > 0 else { return Path() }
        let filled = CGRect(x: rect.minX, y: rect.minY, width: rect.width * min(fraction, 1), height: rect.height)
        return RoundedRectangle(cornerRadius: 2).path(in: filled)
    }
}

@MainActor
enum TorrentLocation {
    static func open(_ torrent: Torrent) {
        if let target = target(for: torrent) {
            NSWorkspace.shared.open(target)
        }
    }

    static func open(_ file: TorrentFile, in torrent: Torrent) {
        guard file.completedBytes >= file.length,
              let directory = container(for: torrent),
              let url = safeURL(file.path, in: directory),
              FileManager.default.fileExists(atPath: url.path) else { return }
        NSWorkspace.shared.open(url)
    }

    static func reveal(
        _ torrent: Torrent,
        select: ([URL]) -> Void = { NSWorkspace.shared.activateFileViewerSelecting($0) },
        open: (URL) -> Void = { _ = NSWorkspace.shared.open($0) }
    ) {
        if let target = target(for: torrent), FileManager.default.fileExists(atPath: target.path) {
            select([target])
            return
        }

        let destination = base(for: torrent)
        var isDirectory: ObjCBool = false
        if FileManager.default.fileExists(atPath: destination.path, isDirectory: &isDirectory),
           isDirectory.boolValue {
            select([destination])
        } else {
            open(destination)
        }
    }

    private static func base(for torrent: Torrent) -> URL {
        URL(fileURLWithPath: torrent.savePath, isDirectory: true)
    }

    private static func container(for torrent: Torrent) -> URL? {
        let base = base(for: torrent)
        if torrent.files.count > 1 || torrent.files.first?.path != torrent.name {
            return safeURL(torrent.name, in: base)
        }
        return base
    }

    private static func target(for torrent: Torrent) -> URL? {
        let destination = base(for: torrent)
        if torrent.files.count > 1 { return safeURL(torrent.name, in: destination) }
        if let file = torrent.files.first, let directory = container(for: torrent) {
            return safeURL(file.path, in: directory)
        }
        return nil
    }

    private static func safeURL(_ path: String, in base: URL) -> URL? {
        let parts = path.split(separator: "/", omittingEmptySubsequences: false)
        guard !parts.isEmpty, parts.allSatisfy({ !$0.isEmpty && $0 != "." && $0 != ".." }) else { return nil }
        let target = base.appendingPathComponent(path)
        guard AppIdentity.isSameOrAncestorPath(base, of: target),
              AppIdentity.canonicalPath(for: target) != AppIdentity.canonicalPath(for: base) else { return nil }
        return target
    }
}
