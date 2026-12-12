import AppKit
import SwiftUI

/// Janelas de versão (decisão de 12/12, desenho em https://claude.ai/artifact/NaWcwagKcst7E5E2ug6b5T):
/// notas de versão, histórico de versões e Sobre. As três leem o versoes.json.
@MainActor
final class VersionWindows: NSObject, NSWindowDelegate {
    static let shared = VersionWindows()

    enum Kind: String { case notes, history, about }

    private(set) lazy var catalog = VersionCatalog.load()
    private var windows: [Kind: NSWindow] = [:]

    /// Na abertura do app: as notas aparecem uma vez depois de uma versão maior.
    func showNotesIfNeeded(defaults: UserDefaults = .standard) {
        let major = AppVersion.major
        guard ReleaseNotesGate.shouldShow(currentMajor: major, catalog: catalog, defaults: defaults) else { return }
        ReleaseNotesGate.markSeen(currentMajor: major, defaults: defaults)
        show(.notes)
    }

    func show(_ kind: Kind) {
        NSApp.activate(ignoringOtherApps: true)
        if let existing = windows[kind] {
            existing.makeKeyAndOrderFront(nil)
            return
        }
        guard let current = catalog.major(AppVersion.major) ?? catalog.newestFirst.first else { return }
        let content: AnyView
        let title: String
        switch kind {
        case .notes:
            title = tr("Novidades do Maré", "What’s new in Maré")
            content = AnyView(ReleaseNotesView(version: current, onHistory: { [weak self] in
                self?.close(.notes)
                self?.show(.history)
            }, onContinue: { [weak self] in
                self?.close(.notes)
            }))
        case .history:
            title = tr("Histórico de versões", "Version History")
            content = AnyView(VersionHistoryView(catalog: catalog, expanded: current.maior))
        case .about:
            title = tr("Sobre o \(AppIdentity.current.appName)", "About \(AppIdentity.current.appName)")
            content = AnyView(AboutView(version: current, onBadge: { [weak self] in
                self?.show(.notes)
            }, onHistory: { [weak self] in
                self?.show(.history)
            }))
        }
        let controller = NSHostingController(rootView: content)
        controller.sizingOptions = [.preferredContentSize]
        let window = NSWindow(contentViewController: controller)
        window.styleMask = [.titled, .closable, .fullSizeContentView]
        window.titlebarAppearsTransparent = true
        window.titleVisibility = kind == .history ? .visible : .hidden
        window.title = title
        window.backgroundColor = WindowColor.contentNS
        window.isMovableByWindowBackground = true
        window.isReleasedWhenClosed = false
        window.identifier = NSUserInterfaceItemIdentifier("versao-\(kind.rawValue)")
        window.delegate = self
        windows[kind] = window
        window.center()
        window.makeKeyAndOrderFront(nil)
    }

    func close(_ kind: Kind) {
        guard let window = windows[kind] else { return }
        DispatchQueue.main.async { window.close() }
    }

    func windowWillClose(_ notification: Notification) {
        guard let window = notification.object as? NSWindow else { return }
        windows = windows.filter { $0.value !== window }
    }
}

/// Ícone de versão: com textura a partir de 64 pt, liso de 32 pt para baixo.
struct VersionIconView: View {
    let icon: VersionIcon
    let size: CGFloat

    var body: some View {
        if let image = icon.image(smooth: size <= 32) {
            Image(nsImage: image)
                .resizable()
                .interpolation(.high)
                .frame(width: size, height: size)
                .accessibilityHidden(true)
        } else {
            Circle().fill(WindowColor.divider).frame(width: size, height: size)
        }
    }
}

/// Rótulo de cada item: Novo, Mudou ou Corrigido, em contorno discreto.
struct VersionItemRow: View {
    let item: VersionItem

    var body: some View {
        HStack(alignment: .firstTextBaseline, spacing: 8) {
            Text(item.label)
                .font(.system(size: 11, weight: .semibold))
                .foregroundStyle(WindowColor.secondary)
                .padding(.horizontal, 7)
                .padding(.vertical, 1)
                .overlay(Capsule().strokeBorder(WindowColor.secondary.opacity(0.6), lineWidth: 1))
                .fixedSize()
            Text(item.text)
                .font(.system(size: 13))
                .foregroundStyle(WindowColor.text)
                .fixedSize(horizontal: false, vertical: true)
        }
    }
}

struct ReleaseNotesView: View {
    let version: MajorVersion
    let onHistory: () -> Void
    let onContinue: () -> Void

    var body: some View {
        HStack(alignment: .top, spacing: 22) {
            VersionIconView(icon: version.icone, size: 128)
                .padding(.top, 4)
            VStack(alignment: .leading, spacing: 0) {
                Text(tr("Novidades do Maré", "What’s new in Maré"))
                    .font(.system(size: 12))
                    .foregroundStyle(WindowColor.tertiary)
                Text("\(version.opening?.versao ?? "\(version.maior).0") · \(version.nome)")
                    .font(.system(size: 22, weight: .bold, design: .rounded))
                    .foregroundStyle(WindowColor.text)
                    .padding(.top, 2)
                Text(version.frase.text)
                    .font(.system(size: 13))
                    .foregroundStyle(WindowColor.secondary)
                    .fixedSize(horizontal: false, vertical: true)
                    .padding(.top, 4)
                VStack(alignment: .leading, spacing: 6) {
                    ForEach(version.opening?.itens ?? []) { VersionItemRow(item: $0) }
                }
                .padding(.top, 12)
                HStack(spacing: 8) {
                    Spacer()
                    Button(tr("Ver histórico", "View History"), action: onHistory)
                        .buttonStyle(WindowButtonStyle.secondary())
                    Button(tr("Continuar", "Continue"), action: onContinue)
                        .buttonStyle(WindowButtonStyle.primary())
                        .keyboardShortcut(.defaultAction)
                }
                .padding(.top, 16)
            }
            .frame(width: 440, alignment: .leading)
        }
        .padding(.horizontal, 28)
        .padding(.top, 40)
        .padding(.bottom, 24)
        .background(WindowColor.content)
    }
}

struct VersionHistoryView: View {
    let catalog: VersionCatalog
    @State private var expanded: Set<Int>

    init(catalog: VersionCatalog, expanded: Int) {
        self.catalog = catalog
        _expanded = State(initialValue: [expanded])
    }

    var body: some View {
        // Com poucas versões a janela cresce só o necessário; a rolagem entra quando passa de 520.
        ViewThatFits(in: .vertical) {
            list
            ScrollView { list }
        }
        .frame(width: 560)
        .frame(maxHeight: 520)
        .padding(.top, 28)
        .background(WindowColor.content)
    }

    private var list: some View {
        VStack(alignment: .leading, spacing: 0) {
            ForEach(catalog.newestFirst) { version in
                if version.maior != catalog.newestFirst.first?.maior { WindowDivider() }
                row(version)
            }
        }
        .padding(.horizontal, 22)
        .padding(.bottom, 10)
    }

    private func row(_ version: MajorVersion) -> some View {
        let isOpen = expanded.contains(version.maior)
        return HStack(alignment: .top, spacing: 14) {
            VersionIconView(icon: version.icone, size: 64)
            VStack(alignment: .leading, spacing: 0) {
                Button {
                    if isOpen { expanded.remove(version.maior) } else { expanded.insert(version.maior) }
                } label: {
                    HStack(alignment: .firstTextBaseline, spacing: 10) {
                        Text(version.title)
                            .font(.system(size: 15, weight: .semibold))
                            .foregroundStyle(WindowColor.text)
                        Text(VersionDates.long(version.data))
                            .font(.system(size: 12))
                            .foregroundStyle(WindowColor.tertiary)
                        Spacer()
                        Image(systemName: isOpen ? "chevron.down" : "chevron.right")
                            .font(.system(size: 11, weight: .semibold))
                            .foregroundStyle(WindowColor.tertiary)
                    }
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .accessibilityValue(isOpen ? tr("Aberto", "Expanded") : tr("Fechado", "Collapsed"))
                Text(version.frase.text)
                    .font(.system(size: 13))
                    .foregroundStyle(WindowColor.secondary)
                    .fixedSize(horizontal: false, vertical: true)
                    .padding(.top, 2)
                if isOpen {
                    VStack(alignment: .leading, spacing: 12) {
                        ForEach(version.releasesNewestFirst) { release in
                            VStack(alignment: .leading, spacing: 6) {
                                HStack(alignment: .firstTextBaseline, spacing: 8) {
                                    Text(release.versao)
                                        .font(.system(size: 13, weight: .semibold))
                                        .foregroundStyle(WindowColor.text)
                                    Text(VersionDates.long(release.data))
                                        .font(.system(size: 12))
                                        .foregroundStyle(WindowColor.tertiary)
                                }
                                ForEach(release.itens) { VersionItemRow(item: $0) }
                            }
                        }
                    }
                    .padding(.top, 10)
                }
            }
        }
        .padding(.vertical, 12)
    }
}

struct AboutView: View {
    let version: MajorVersion
    let onBadge: () -> Void
    let onHistory: () -> Void

    var body: some View {
        VStack(spacing: 6) {
            Image(nsImage: NSApp.applicationIconImage)
                .resizable()
                .frame(width: 96, height: 96)
                .accessibilityHidden(true)
            Text(AppIdentity.current.appName)
                .font(.system(size: 20, weight: .bold, design: .rounded))
                .foregroundStyle(WindowColor.text)
            HStack(spacing: 8) {
                Button(action: onBadge) {
                    HStack(spacing: 6) {
                        VersionIconView(icon: version.icone, size: 22)
                        Text(version.nome)
                            .font(.system(size: 13))
                            .foregroundStyle(WindowColor.text)
                    }
                    .padding(.leading, 3)
                    .padding(.trailing, 10)
                    .padding(.vertical, 3)
                    .overlay(Capsule().strokeBorder(WindowColor.buttonEdge, lineWidth: 1))
                    .contentShape(Capsule())
                }
                .buttonStyle(.plain)
                .help(tr("Novidades do \(version.nome)", "What’s new in \(version.nome)"))
                Text(tr("Versão \(AppVersion.full)", "Version \(AppVersion.full)"))
                    .font(.system(size: 13))
                    .foregroundStyle(WindowColor.secondary)
            }
            Button(tr("Histórico de versões", "Version History"), action: onHistory)
                .buttonStyle(.link)
                .font(.system(size: 13))
                .padding(.top, 2)
        }
        .frame(width: 300)
        .padding(.top, 40)
        .padding(.bottom, 24)
        .background(WindowColor.content)
    }
}
