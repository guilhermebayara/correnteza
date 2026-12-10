import AppKit
import SwiftUI

/// Glifo da lua com a linha d'água (A-Barra), em modelo do sistema: segue a barra clara ou escura.
enum MenuBarGlyph {
    static let image: NSImage = {
        let image = NSImage(size: NSSize(width: 16, height: 16), flipped: true) { _ in
            let ring = NSBezierPath(ovalIn: NSRect(x: 1.7, y: 1.7, width: 12.6, height: 12.6))
            ring.lineWidth = 1.3
            NSColor.black.setStroke()
            ring.stroke()
            // Parte de cima cheia até a linha d'água em y = 8,6 (coordenadas do desenho).
            let water = NSBezierPath()
            let radius: CGFloat = 6.3
            let dy = 8.6 - 8.0
            let angle = asin(dy / radius) * 180 / .pi
            water.appendArc(
                withCenter: NSPoint(x: 8, y: 8),
                radius: radius,
                startAngle: 180 - angle,
                endAngle: angle,
                clockwise: false
            )
            water.close()
            NSColor.black.setFill()
            water.fill()
            return true
        }
        image.isTemplate = true
        image.accessibilityDescription = "Maré"
        return image
    }()
}

/// Item da barra: o glifo sempre, e a velocidade ao lado só enquanto algo se move
/// e se o ajuste estiver ligado. Em branco, como o resto da barra.
struct MenuBarLabel: View {
    @Environment(TorrentStore.self) private var store
    let preferences: OutsidePreferences

    var body: some View {
        let speed = preferences.speedInMenuBar
            ? SpeedBadge.text(download: store.totalDownloadSpeed, upload: store.totalUploadSpeed)
            : nil
        if let speed {
            Image(nsImage: MenuBarGlyph.image)
            Text(speed).monospacedDigit()
        } else {
            Image(nsImage: MenuBarGlyph.image)
        }
    }
}

/// Painel da barra de menus (B-Barra, sem o interruptor de velocidade, que fica nos Ajustes).
struct MenuBarPanel: View {
    @Environment(TorrentStore.self) private var store
    @Environment(\.openWindow) private var openWindow
    let keepAwake: KeepAwake

    static let arrivingLimit = 5

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            speeds
            WaterlineChart(curve: WaterlineCurve(bands: store.chartBands), compact: true)
                .equatable()
                .padding(.top, 10)
            HStack {
                Text("10 min")
                Spacer()
                Text("agora")
            }
            .font(.system(size: 11))
            .monospacedDigit()
            .foregroundStyle(WindowColor.tertiary)
            .padding(.top, 2)

            arriving
            readyLine
            returnedLine
            lightModeLine
            if keepAwake.isHolding {
                line {
                    HStack(spacing: 8) {
                        Image(systemName: "clock")
                            .font(.system(size: 11))
                        Text("Mantendo o Mac acordado até terminar de baixar")
                    }
                    .font(.system(size: 12))
                    .foregroundStyle(WindowColor.secondary)
                }
            }
            buttons
        }
        .padding(16)
        .frame(width: 340)
        .background(WindowColor.sidebar)
        .foregroundStyle(WindowColor.text)
        .preferredColorScheme(.dark)
        .onAppear { store.setPanelVisible(true) }
        .onDisappear { store.setPanelVisible(false) }
    }

    private var speeds: some View {
        HStack(spacing: 18) {
            Text("↓ \(Formatters.speed(store.totalDownloadSpeed))")
                .foregroundStyle(WindowColor.receive)
            Text("↑ \(Formatters.speed(store.totalUploadSpeed))")
                .foregroundStyle(WindowColor.send)
        }
        .font(.system(size: 22, weight: .bold, design: .rounded))
        .monospacedDigit()
    }

    @ViewBuilder
    private var arriving: some View {
        let section = store.sections(sortedBy: .recent).first { $0.stage == .arriving }
        if let section {
            VStack(alignment: .leading, spacing: 10) {
                (Text("Chegando ").fontWeight(.semibold)
                    + Text(section.summaryText).foregroundColor(WindowColor.tertiary))
                    .font(.system(size: 12))
                    .monospacedDigit()
                ForEach(section.torrents.prefix(Self.arrivingLimit)) { torrent in
                    Button { openWindow(at: torrent.id) } label: { arrivingRow(torrent) }
                        .buttonStyle(.plain)
                }
                if section.torrents.count > Self.arrivingLimit {
                    Button { openWindow(filter: .arriving) } label: {
                        Text("e mais \(section.torrents.count - Self.arrivingLimit) em Chegando")
                            .font(.system(size: 12))
                            .foregroundStyle(WindowColor.tertiary)
                    }
                    .buttonStyle(.plain)
                }
            }
            .padding(.top, 10)
            .overlay(alignment: .top) { WindowDivider() }
            .padding(.top, 12)
        }
    }

    private func arrivingRow(_ torrent: Torrent) -> some View {
        let paused = torrent.status == .paused
        return VStack(alignment: .leading, spacing: 6) {
            HStack(spacing: 10) {
                Text(torrent.name)
                    .lineLimit(1)
                    .truncationMode(.tail)
                    .frame(maxWidth: .infinity, alignment: .leading)
                Text(arrivingDetail(torrent))
                    .font(.system(size: 12))
                    .foregroundStyle(paused ? WindowColor.tertiary : WindowColor.secondary)
            }
            .font(.system(size: 13))
            .foregroundStyle(paused ? WindowColor.secondary : WindowColor.text)
            GeometryReader { geometry in
                ZStack(alignment: .leading) {
                    Capsule().fill(WindowColor.glyphTrack)
                    Capsule()
                        .fill(paused ? WindowColor.paused : WindowColor.receive)
                        .frame(width: geometry.size.width * min(max(torrent.progress, 0), 1))
                }
            }
            .frame(height: 3)
        }
        .monospacedDigit()
        .contentShape(Rectangle())
    }

    private func arrivingDetail(_ torrent: Torrent) -> String {
        if torrent.isAwaitingChoice { return "espera escolha" }
        switch torrent.status {
        case .paused: return "pausado"
        case .metadata: return "buscando informações"
        case .error: return "parou"
        default:
            let percent = Formatters.percent(torrent.progress)
            return torrent.etaSeconds.map { "\(percent) · \(Formatters.eta($0))" } ?? percent
        }
    }

    @ViewBuilder
    private var readyLine: some View {
        let ready = store.torrents.filter { $0.cycleStage == .ready }
        if !ready.isEmpty {
            line {
                Button { openWindow(filter: .ready) } label: {
                    HStack(spacing: 8) {
                        Text("Prontos").fontWeight(.semibold)
                        Text("\(ready.count) · devolvendo").foregroundStyle(WindowColor.tertiary)
                        Spacer(minLength: 0)
                    }
                    .font(.system(size: 12))
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
            }
        }
    }

    @ViewBuilder
    private var returnedLine: some View {
        let returned = store.torrents.filter { $0.cycleStage == .returned }
        if !returned.isEmpty {
            line {
                HStack(spacing: 8) {
                    Button { openWindow(filter: .returned) } label: {
                        HStack(spacing: 8) {
                            Text("Devolvidos").fontWeight(.semibold)
                            Text("\(returned.count) · \(Formatters.bytes(returned.reduce(0) { $0 + $1.diskBytes }))")
                                .foregroundStyle(WindowColor.tertiary)
                            Spacer(minLength: 0)
                        }
                        .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                    Button("Fazer faxina") {
                        store.show(filter: .returned)
                        store.cleanupRequested = true
                        bringWindow()
                    }
                    .buttonStyle(WindowButtonStyle(
                        height: 24, fontSize: 12, weight: .semibold, horizontalPadding: 11,
                        fill: WindowColor.cleanupButton, ink: WindowColor.text
                    ))
                }
                .font(.system(size: 12))
                .monospacedDigit()
            }
        }
    }

    private var lightModeLine: some View {
        line {
            HStack {
                Text("Modo leve").font(.system(size: 13))
                Spacer(minLength: 8)
                Toggle("Modo leve", isOn: Binding(
                    get: { store.settings?.lightMode == true },
                    set: { enabled in Task { await store.patchSettings(SettingsUpdate(lightMode: enabled)) } }
                ))
                .labelsHidden()
                .toggleStyle(.switch)
                .controlSize(.small)
                .disabled(store.settings == nil)
            }
        }
    }

    private var buttons: some View {
        HStack(spacing: 8) {
            Button("Abrir o Maré") { bringWindow() }
                .buttonStyle(WindowButtonStyle.primary())
            Spacer(minLength: 0)
            Button("Sair e parar de semear") { NSApp.terminate(nil) }
                .buttonStyle(WindowButtonStyle.secondary())
                .fixedSize()
        }
        .padding(.top, 12)
        .overlay(alignment: .top) { WindowDivider() }
    }

    private func line<Content: View>(@ViewBuilder _ content: () -> Content) -> some View {
        content()
            .frame(maxWidth: .infinity, alignment: .leading)
            .padding(.vertical, 9)
            .overlay(alignment: .top) { WindowDivider() }
            .padding(.top, 0)
    }

    private func openWindow(at torrentID: String) {
        store.reveal(torrentID: torrentID)
        bringWindow()
    }

    private func openWindow(filter: SidebarFilter) {
        store.show(filter: filter)
        bringWindow()
    }

    private func bringWindow() {
        NSApp.activate(ignoringOtherApps: true)
        if let window = NSApp.windows.first(where: { $0.identifier?.rawValue.hasPrefix("main") == true && $0.isVisible }) {
            window.makeKeyAndOrderFront(nil)
        } else {
            openWindow(id: "main")
        }
    }
}
