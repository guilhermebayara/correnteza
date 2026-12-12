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

/// Painel da barra de menus na Horizonte: 340 de largura, o gráfico espelhado de 72 com a
/// coluna de números de 112, Chegando com o glifo e o número, Prontos e Devolvidos numa linha.
struct MenuBarPanel: View {
    @Environment(TorrentStore.self) private var store
    @Environment(\.openWindow) private var openWindow
    let keepAwake: KeepAwake

    static let arrivingLimit = 5

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            FlowGraph(height: 72, gutter: 112, valueSize: 19)
                .padding(.bottom, 4)

            arriving
            readyLine
            returnedLine
            lightModeLine
            if keepAwake.isHolding {
                line {
                    HStack(spacing: 8) {
                        Image(systemName: "clock")
                            .font(.system(size: 11))
                        Text(tr("Mantendo o Mac acordado até terminar de baixar",
                                "Keeping the Mac awake until downloads finish"))
                    }
                    .font(.system(size: 12))
                    .foregroundStyle(WindowColor.secondary)
                }
            }
            buttons
        }
        .padding(16)
        .frame(width: 340)
        .background(WindowColor.content)
        .foregroundStyle(WindowColor.text)
        .onAppear { store.setPanelVisible(true) }
        .onDisappear { store.setPanelVisible(false) }
    }

    @ViewBuilder
    private var arriving: some View {
        let section = store.sections(sortedBy: .recent).first { $0.stage == .arriving }
        if let section {
            VStack(alignment: .leading, spacing: 4) {
                (Text(CycleStage.arriving.title + " ").fontWeight(.semibold)
                    + Text(section.summaryText).foregroundColor(WindowColor.tertiary))
                    .font(.system(size: 12))
                    .monospacedDigit()
                    .padding(.bottom, 4)
                ForEach(section.torrents.prefix(Self.arrivingLimit)) { torrent in
                    Button { openWindow(at: torrent.id) } label: { arrivingRow(torrent) }
                        .buttonStyle(.plain)
                }
                if section.torrents.count > Self.arrivingLimit {
                    Button { openWindow(filter: .arriving) } label: {
                        Text(tr("e mais \(section.torrents.count - Self.arrivingLimit) em Chegando",
                                "and \(section.torrents.count - Self.arrivingLimit) more arriving"))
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
        let number = RowText.number(torrent)
        return HStack(spacing: 8) {
            TorrentGlyphView(torrent: torrent, size: 22, cut: WindowColor.content)
            Text(number.text)
                .font(.system(size: 13, weight: .semibold))
                .foregroundStyle(number.color)
                .frame(width: 44, alignment: .leading)
            VStack(alignment: .leading, spacing: 1) {
                Text(torrent.name)
                    .font(.system(size: 13))
                    .lineLimit(1)
                    .truncationMode(.middle)
                Text(RowText.detail(torrent, error: store.errorText[torrent.id], source: store.sources[torrent.id]))
                    .font(.system(size: 11))
                    .foregroundStyle(WindowColor.secondary)
                    .lineLimit(1)
            }
            .frame(maxWidth: .infinity, alignment: .leading)
        }
        .monospacedDigit()
        .frame(height: 36)
        .contentShape(Rectangle())
        .accessibilityElement(children: .combine)
    }

    @ViewBuilder
    private var readyLine: some View {
        let ready = store.torrents.filter { $0.cycleStage == .ready }
        if !ready.isEmpty {
            line {
                Button { openWindow(filter: .ready) } label: {
                    HStack(spacing: 8) {
                        Text(CycleStage.ready.title).fontWeight(.semibold)
                        Text(tr("\(ready.count) · devolvendo", "\(ready.count) · giving back")).foregroundStyle(WindowColor.tertiary)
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
                            Text(CycleStage.returned.title).fontWeight(.semibold)
                            Text("\(returned.count) · \(Formatters.bytes(returned.reduce(0) { $0 + $1.diskBytes }))")
                                .foregroundStyle(WindowColor.tertiary)
                            Spacer(minLength: 0)
                        }
                        .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                    Button(tr("Fazer faxina", "Tidy up")) {
                        store.show(filter: .returned)
                        store.cleanupRequested = true
                        bringWindow()
                    }
                    .buttonStyle(WindowButtonStyle.secondary(height: 24, fontSize: 12, horizontalPadding: 11))
                }
                .font(.system(size: 12))
                .monospacedDigit()
            }
        }
    }

    private var lightModeLine: some View {
        line {
            HStack {
                Text(tr("Modo leve", "Light mode")).font(.system(size: 13))
                Spacer(minLength: 8)
                Toggle(tr("Modo leve", "Light mode"), isOn: Binding(
                    get: { store.settings?.lightMode == true },
                    set: { enabled in Task { await store.patchSettings(SettingsUpdate(lightMode: enabled)) } }
                ))
                .labelsHidden()
                .toggleStyle(.switch)
                            .tint(WindowColor.receive)
                .controlSize(.small)
                .disabled(store.settings == nil)
            }
        }
    }

    private var buttons: some View {
        HStack(spacing: 8) {
            Button(tr("Abrir o \(AppIdentity.current.appName)", "Open \(AppIdentity.current.appName)")) { bringWindow() }
                .buttonStyle(WindowButtonStyle.primary(horizontalPadding: 12))
                .fixedSize()
            Spacer(minLength: 0)
            Button(tr("Sair e parar de semear", "Quit and stop seeding")) { NSApp.terminate(nil) }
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
