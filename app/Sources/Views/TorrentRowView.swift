import AppKit
import SwiftUI

struct TorrentRowView: View {
    let torrent: Torrent
    let error: TorrentErrorText?
    let compact: Bool
    let selected: Bool
    let hasAnySelection: Bool
    let expanded: Bool
    var source: AddSource? = nil
    let onSelect: (Bool) -> Void
    let onExpand: () -> Void
    var onChoose: () -> Void = {}

    @State private var hovered = false

    private var showCheckbox: Bool {
        hovered || hasAnySelection || selected
    }

    private var showsOpenButton: Bool {
        torrent.canOpen && (torrent.cycleStage == .ready || hovered)
    }

    var body: some View {
        HStack(spacing: compact ? 8 : 10) {
            if !compact {
                WindowCheckbox(label: "Selecionar \(torrent.name)", checked: selected) { onSelect(true) }
                    .opacity(showCheckbox ? 1 : 0)
                    .allowsHitTesting(showCheckbox)
            }

            Button(action: onExpand) {
                Image(systemName: expanded ? "chevron.down" : "chevron.right")
                    .font(.system(size: 10, weight: .semibold))
                    .foregroundStyle(WindowColor.tertiary)
                    .frame(width: compact ? 18 : 20, height: 24)
                    .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .help(expanded ? "Ocultar arquivos" : "Mostrar arquivos")
            .accessibilityLabel(expanded ? "Ocultar arquivos de \(torrent.name)" : "Mostrar arquivos de \(torrent.name)")
            // Na espera, a escolha é feita na folha; a lista de arquivos da linha só aparece depois.
            .opacity(torrent.files.isEmpty || torrent.isAwaitingChoice ? 0 : 1)
            .disabled(torrent.files.isEmpty || torrent.isAwaitingChoice)

            TorrentGlyphView(torrent: torrent, size: compact ? 22 : 28).equatable()

            if compact {
                // Estreita (decisão de 06/12): nome e velocidade em cima, estado embaixo;
                // ao passar o mouse, as ações tomam o lugar da velocidade.
                VStack(alignment: .leading, spacing: 3) {
                    HStack(spacing: 8) {
                        name
                        Spacer(minLength: 4)
                        if hovered || torrent.isAwaitingChoice {
                            HStack(spacing: 6) { rowActions }
                                .frame(height: 18)
                        } else {
                            speed(fontSize: 12)
                        }
                    }
                    status.font(.system(size: 11))
                }
                .frame(maxWidth: .infinity, alignment: .leading)
            } else {
                VStack(alignment: .leading, spacing: 3) {
                    name
                    status.font(.system(size: 12))
                }
                .frame(maxWidth: .infinity, alignment: .leading)

                rowActions
                speed(fontSize: 13)
                    .frame(width: 92, alignment: .trailing)
            }
        }
        .padding(.horizontal, 12)
        .padding(.vertical, 10)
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
            .truncationMode(.tail)
            .frame(minWidth: 24, alignment: .leading)
    }

    private var status: some View {
        let details = Text(verbatim: statusText)
        let returnedMark = Text(" · devolvido").foregroundColor(WindowColor.send)
        return (torrent.isReturnedDownloading ? Text("\(details)\(returnedMark)") : details)
            .lineLimit(1)
            .monospacedDigit()
            .foregroundStyle(statusColor)
    }

    private var statusText: String {
        if torrent.status == .error {
            let short = error?.short ?? "Parou com erro"
            // Na pasta que sumiu, o progresso continua à vista (Ambas-Erro).
            if torrent.error?.canLocate == true, torrent.hasMetadata, torrent.totalBytes > 0 {
                return "\(short) · \(Formatters.percent(torrent.progress)) de \(Formatters.bytes(torrent.totalBytes))"
            }
            return short
        }
        if torrent.isAwaitingChoice {
            let total = torrent.files.reduce(Int64(0)) { $0 + $1.length }
            let details = "\(FileChoicePlan.countText(torrent.files.count)) · \(Formatters.bytes(total))"
            return source == .watched
                ? "Da pasta vigiada · escolha o que baixar · \(details)"
                : "Escolha o que baixar · \(details)"
        }

        switch torrent.cycleStage {
        case .arriving:
            let progress = Formatters.percent(torrent.progress)
            switch torrent.status {
            case .metadata:
                return "Buscando informações do torrent"
            case .moving:
                // Decisão C de 10/12: diz para onde os arquivos estão indo.
                return "Passando para \(FolderDisplay.name(torrent.savePath))"
            case .paused:
                return "Pausado · \(progress) de \(Formatters.bytes(torrent.totalBytes))"
            case .verifying:
                return "Verificando \(progress)"
            default:
                let details = "\(progress) de \(Formatters.bytes(torrent.totalBytes))"
                return torrent.etaSeconds.map { "\(details) · \(Formatters.eta($0))" } ?? details
            }
        case .ready:
            let ratioText = Formatters.ratio(torrent.ratio ?? 0)
            if torrent.status == .paused {
                return "Pausado · razão \(ratioText)"
            }
            return "razão \(ratioText) · falta devolver \(Formatters.bytes(torrent.remainingToReturnBytes))"
        case .returned:
            let ratioText = Formatters.ratio(torrent.ratio ?? 1)
            let base = "razão \(ratioText) · \(Formatters.bytes(torrent.totalBytes))"
            return torrent.status == .paused ? "Pausado · \(base)" : base
        }
    }

    private var statusColor: Color {
        torrent.status == .error ? WindowColor.errorText : WindowColor.secondary
    }

    @ViewBuilder
    private func speed(fontSize: CGFloat) -> some View {
        Group {
            if torrent.status != .paused, torrent.status != .error, torrent.downloadSpeed > 0 {
                Text("↓ \(Formatters.speed(torrent.downloadSpeed))").foregroundStyle(WindowColor.receive)
            } else if torrent.status != .paused, torrent.status != .error, torrent.uploadSpeed > 0 {
                Text("↑ \(Formatters.speed(torrent.uploadSpeed))").foregroundStyle(WindowColor.send)
            } else {
                Color.clear.frame(width: 0, height: 0).accessibilityHidden(true)
            }
        }
        .font(.system(size: fontSize))
        .monospacedDigit()
        .lineLimit(1)
        .fixedSize()
    }

    @ViewBuilder
    private var rowActions: some View {
        if torrent.isAwaitingChoice {
            Button("Escolher arquivos", action: onChoose)
                .buttonStyle(WindowButtonStyle(height: 26, fontSize: 12, weight: .semibold, horizontalPadding: 12,
                                               fill: WindowColor.primaryButton, ink: WindowColor.primaryButtonText))
        }
        if showsOpenButton {
            Button("Abrir") { TorrentLocation.open(torrent) }
                .buttonStyle(WindowButtonStyle.secondary(height: 26, fontSize: 12))
        }
        if hovered && !torrent.isAwaitingChoice {
            Button("Mostrar no Finder") { TorrentLocation.reveal(torrent) }
                .buttonStyle(WindowButtonStyle.secondary(height: 26, fontSize: 12))
                .help(TorrentLocation.revealHelp(torrent))
        }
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

        // Sem arquivo nem pasta, abre a pasta existente mais próxima do destino (decisão de 10/12).
        open(FolderDisplay.nearestExisting(torrent.savePath))
    }

    /// Dica do botão quando ainda não há nada no disco: diz qual pasta abre.
    static func revealHelp(_ torrent: Torrent) -> String {
        if let target = target(for: torrent), FileManager.default.fileExists(atPath: target.path) {
            return "Mostrar no Finder"
        }
        let folder = FolderDisplay.nearestExisting(torrent.savePath)
        return "Abre \(FolderDisplay.name(folder.path)), onde ele vai ficar"
    }

    /// Os arquivos ficam em Incompletos enquanto baixam lá, e no destino depois.
    private static func base(for torrent: Torrent) -> URL {
        URL(fileURLWithPath: torrent.filesPath, isDirectory: true)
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
