import AppKit
import SwiftUI

/// Linha da Horizonte (especificação de 12/12): ícone e número colados numa coluna fixa,
/// nome e segunda linha, e a velocidade à direita. Ao passar o ponteiro, a velocidade dá
/// lugar a pausar ou retomar e mostrar no Finder.
struct TorrentRowView: View {
    let torrent: Torrent
    let error: TorrentErrorText?
    let selected: Bool
    var highlighted = false
    var source: AddSource? = nil
    let onSelect: () -> Void
    var onChoose: () -> Void = {}
    var onTogglePause: () -> Void = {}
    var onRetry: () -> Void = {}

    @State private var hovered = false
    @Environment(\.controlActiveState) private var activeState
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    static let height: CGFloat = 40
    static let unitWidth: CGFloat = 66

    var body: some View {
        HStack(spacing: 10) {
            unit
            VStack(alignment: .leading, spacing: 1) {
                Text(torrent.name)
                    .font(.system(size: 13.5, weight: .medium))
                    .lineLimit(1)
                    .truncationMode(.tail)
                Text(verbatim: RowText.detail(torrent, error: error, source: source))
                    .font(.system(size: 11.5))
                    .monospacedDigit()
                    .lineLimit(1)
                    .foregroundStyle(torrent.status == .error ? WindowColor.error : WindowColor.secondary)
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            trailing
                .frame(minWidth: 78, alignment: .trailing)
        }
        .padding(.horizontal, 12)
        .frame(height: Self.height)
        .background(background)
        .contentShape(Rectangle())
        .onTapGesture { onSelect() }
        .onHover { inside in
            withAnimation(Motion.unlessReduced(Motion.hover, reduceMotion)) { hovered = inside }
        }
        .accessibilityElement(children: .combine)
        .accessibilityLabel(RowText.spoken(torrent))
        .accessibilityAddTraits(selected ? .isSelected : [])
    }

    private var background: Color {
        if highlighted { return WindowColor.selection.opacity(0.55) }
        if selected {
            // Com a janela fora de foco, a mesma cor da paleta, mais apagada.
            return activeState == .inactive ? WindowColor.selection.opacity(0.6) : WindowColor.selection
        }
        return hovered ? WindowColor.hover : .clear
    }

    /// Ícone e número numa coluna de 66, para os nomes alinharem.
    private var unit: some View {
        HStack(spacing: 7) {
            TorrentGlyphView(torrent: torrent, size: 22).equatable()
            let number = RowText.number(torrent)
            Text(verbatim: number.text)
                .font(.system(size: 13, weight: .semibold, design: .rounded))
                .monospacedDigit()
                .lineLimit(1)
                .fixedSize()
                .foregroundStyle(number.color)
                .contentTransition(reduceMotion ? .identity : .numericText())
                .animation(Motion.unlessReduced(Motion.number, reduceMotion), value: number.text)
                .animation(Motion.unlessReduced(Motion.color, reduceMotion), value: torrent.status)
        }
        .frame(width: Self.unitWidth, alignment: .leading)
    }

    @ViewBuilder
    private var trailing: some View {
        if torrent.awaitingSelection == true, torrent.status != .error {
            Button(tr("Escolher arquivos", "Choose files"), action: onChoose)
                .buttonStyle(WindowButtonStyle.primary(height: 24, horizontalPadding: 10, fontSize: 12))
        } else if hovered {
            HStack(spacing: 2) {
                if torrent.status != .error {
                    RowIconButton(
                        symbol: torrent.status == .paused ? "play.fill" : "pause.fill",
                        label: torrent.status == .paused ? tr("Retomar", "Resume") : tr("Pausar", "Pause"),
                        action: onTogglePause
                    )
                }
                RowIconButton(symbol: "magnifyingglass", label: TorrentLocation.revealHelp(torrent)) {
                    TorrentLocation.reveal(torrent)
                }
            }
            .transition(.opacity)
        } else if torrent.status == .error {
            Button(tr("Tentar de novo", "Try again"), action: onRetry)
                .buttonStyle(WindowButtonStyle.secondary(height: 24, fontSize: 12, horizontalPadding: 10))
        } else if let speed = RowText.speed(torrent) {
            Text(verbatim: speed.text)
                .font(.system(size: 12.5, weight: .semibold, design: .rounded))
                .monospacedDigit()
                .lineLimit(1)
                .fixedSize()
                .foregroundStyle(speed.receiving ? WindowColor.receive : WindowColor.send)
                .transition(.opacity)
        }
    }
}

private struct RowIconButton: View {
    let symbol: String
    let label: String
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            Image(systemName: symbol)
                .font(.system(size: 11, weight: .semibold))
                .foregroundStyle(WindowColor.secondary)
                .frame(width: 28, height: 28)
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .help(label)
        .accessibilityLabel(label)
    }
}

/// Textos da linha, nos dois idiomas, separados da vista para os testes.
enum RowText {
    struct Number: Equatable {
        let text: String
        let color: Color
    }

    /// Percentual recebido em Chegando; razão em Prontos e Devolvidos.
    static func number(_ torrent: Torrent) -> Number {
        if torrent.cycleStage == .arriving || torrent.status == .error {
            let text = torrent.isAwaitingChoice || torrent.status == .metadata
                ? Formatters.percent(0) : Formatters.percent(torrent.progress)
            let color: Color
            if torrent.status == .error { color = WindowColor.error }
            else if torrent.status == .paused { color = WindowColor.secondary }
            else if text == Formatters.percent(0) { color = WindowColor.tertiary }
            else { color = WindowColor.receive }
            return Number(text: text, color: color)
        }
        let color = torrent.status == .paused ? WindowColor.secondary : WindowColor.send
        return Number(text: Formatters.ratioShort(torrent.ratio ?? 0), color: color)
    }

    /// Segunda linha: o que importa em cada etapa.
    static func detail(_ torrent: Torrent, error: TorrentErrorText?, source: AddSource?) -> String {
        if torrent.status == .error {
            return error?.short ?? tr("Parou com erro", "Stopped with an error")
        }
        if torrent.isAwaitingChoice {
            let total = torrent.files.reduce(Int64(0)) { $0 + $1.length }
            let base = tr("escolha o que baixar", "choose what to download")
            return "\(base) · \(FileChoicePlan.countText(torrent.files.count)) · \(Formatters.bytes(total))"
        }
        switch torrent.cycleStage {
        case .arriving:
            switch torrent.status {
            case .metadata:
                let fetching = tr("buscando informações", "fetching info")
                return torrent.awaitingSelection == true
                    ? fetching
                    : "\(fetching) · \(tr("vai baixar tudo", "will download everything"))"
            case .moving:
                return tr("passando para \(FolderDisplay.name(torrent.savePath))",
                          "moving to \(FolderDisplay.name(torrent.savePath))")
            case .paused:
                return "\(tr("pausado", "paused")) · \(Formatters.bytes(torrent.totalBytes))"
            case .verifying:
                return "\(tr("verificando", "checking")) \(Formatters.percent(torrent.progress))"
            default:
                let size = Formatters.bytes(torrent.totalBytes)
                guard let eta = torrent.etaSeconds else { return size }
                return "\(size) · \(tr("faltam \(Formatters.eta(eta))", "\(Formatters.eta(eta)) left"))"
            }
        case .ready:
            let sent = Formatters.bytes(torrent.sentBytes ?? 0)
            let missing = Formatters.bytes(torrent.remainingToReturnBytes)
            let base = tr("devolveu \(sent) · falta \(missing)", "gave back \(sent) · \(missing) to go")
            return torrent.status == .paused ? "\(tr("pausado", "paused")) · \(base)" : base
        case .returned:
            let sent = Formatters.bytes(torrent.sentBytes ?? 0)
            let state = torrent.status == .paused ? tr("pausado", "paused") : tr("semeando", "seeding")
            return tr("devolveu \(sent) · \(state)", "gave back \(sent) · \(state)")
        }
    }

    /// Velocidade da linha em MB/s, com a seta da direção.
    static func speed(_ torrent: Torrent) -> (text: String, receiving: Bool)? {
        guard torrent.status != .paused, torrent.status != .error else { return nil }
        if torrent.downloadSpeed > 0 {
            return ("↓ \(Formatters.megabytesPerSecond(torrent.downloadSpeed)) MB/s", true)
        }
        if torrent.uploadSpeed > 0 {
            return ("↑ \(Formatters.megabytesPerSecond(torrent.uploadSpeed)) MB/s", false)
        }
        return nil
    }

    /// A linha lida como uma frase pelo VoiceOver.
    static func spoken(_ torrent: Torrent) -> String {
        var parts = [torrent.name, torrent.cycleStage.title.lowercased()]
        if torrent.cycleStage == .arriving {
            let percent = Int((min(max(torrent.progress, 0), 1) * 100).rounded(.down))
            parts.append(tr("\(percent) por cento", "\(percent) per cent"))
        } else {
            parts.append(tr("razão \(Formatters.ratioShort(torrent.ratio ?? 0))", "ratio \(Formatters.ratioShort(torrent.ratio ?? 0))"))
        }
        if torrent.status == .paused { parts.append(tr("pausado", "paused")) }
        if torrent.status == .error { parts.append(tr("parou com erro", "stopped with an error")) }
        if let speed = speed(torrent) {
            let value = Formatters.megabytesPerSecond(speed.receiving ? torrent.downloadSpeed : torrent.uploadSpeed)
            parts.append(tr("\(value) megabytes por segundo", "\(value) megabytes per second"))
        }
        return parts.joined(separator: ", ")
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
            return tr("Mostrar no Finder", "Show in Finder")
        }
        let folder = FolderDisplay.nearestExisting(torrent.savePath)
        let name = FolderDisplay.name(folder.path)
        return tr("Abre \(name), onde ele vai ficar", "Opens \(name), where it will go")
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
