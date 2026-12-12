import AppKit
import Foundation
import SwiftUI

@MainActor
final class AppDelegate: NSObject, NSApplicationDelegate {
    let engineManager = EngineManager()
    let store = TorrentStore(windowVisible: false)
    lazy var watchFolder = WatchFolder { [weak self] url in
        guard let self else { return false }
        return await self.store.addTorrentFile(url: url, source: .watched)
    }
    let outside = OutsidePreferences()
    let keepAwake = KeepAwake()
    private let dockBadge = DockBadge()
    private var openMainWindowHandler: (@MainActor () -> Void)?

    func registerOpenMainWindow(_ handler: @escaping @MainActor () -> Void) {
        openMainWindowHandler = handler
    }

    func applicationDidFinishLaunching(_ notification: Notification) {
        AppearanceChoice.stored(in: .standard).apply()
        store.onAwaitingChoice = { [weak self] id in
            guard let self else { return }
            ChooserWindows.shared.open(torrentID: id, store: self.store)
        }
        engineManager.onStateChange = { [weak self] state in
            self?.store.handleEngineState(state)
        }
        if ProcessInfo.processInfo.environment["XCTestConfigurationFilePath"] != nil {
            return
        }
        NotificationManager.shared.configure()
        startOutsideWindow()
        // Notas de versão: uma vez, na primeira abertura depois de uma versão maior. Quem
        // abre no login sem janela vê na próxima abertura.
        if !LoginItem.launchedAtLogin() {
            VersionWindows.shared.showNotesIfNeeded()
        }
        engineManager.start { [weak self] url, token in
            guard let self else { return }
            self.store.connect(baseURL: url, token: token)
            // Com o motor pronto, a pasta vigiada pega o que chegou com o app fechado.
            if self.watchFolder.isRunning {
                self.watchFolder.scan()
            } else {
                self.watchFolder.start()
            }
        }
        #if DEBUG
        registerDebugWindowTestHooks()
        #endif
    }

    /// Selo do Dock, sono e abrir no login (etapa 4). Tudo reage a mudanças, sem timer.
    private func startOutsideWindow() {
        let notifications = NotificationManager.shared
        notifications.torrentLookup = { [weak self] id in
            self?.store.torrents.first { $0.id == id }
        }
        notifications.onShowItem = { [weak self] id in
            self?.store.reveal(torrentID: id)
            self?.showMainWindow()
        }
        observeChanges({ [store] in [store.totalDownloadSpeed, store.totalUploadSpeed] }) { [weak self] speeds in
            self?.dockBadge.update(download: speeds[0], upload: speeds[1])
        }
        observeChanges({ [store, outside] in [outside.keepAwake, store.isArriving] }) { [weak self] flags in
            self?.keepAwake.update(enabled: flags[0], arriving: flags[1])
        }
        outside.applyLoginDefaultOnce()
        outside.refreshDockBadgePermission()
        // Ao voltar para o app, relê se o sistema deixa pôr o selo (a pessoa pode ter mudado nos Ajustes do Sistema).
        NotificationCenter.default.addObserver(
            forName: NSApplication.didBecomeActiveNotification, object: nil, queue: .main
        ) { [weak self] _ in
            Task { @MainActor in self?.outside.refreshDockBadgePermission() }
        }
        if LoginItem.launchedAtLogin() {
            // Abre sem janela: a cena principal abre sozinha, e a janela é fechada logo depois.
            DispatchQueue.main.async {
                for window in NSApp.windows where window.identifier?.rawValue.hasPrefix("main") == true {
                    window.close()
                }
            }
        }
    }

    func showMainWindow() {
        NSApp.activate(ignoringOtherApps: true)
        if let existing = NSApp.windows.first(where: { $0.identifier?.rawValue.hasPrefix("main") == true && $0.isVisible }) {
            existing.makeKeyAndOrderFront(nil)
        } else {
            openMainWindowHandler?()
        }
    }

    func application(_ application: NSApplication, open urls: [URL]) {
        store.handleIncomingURLs(urls)
    }

    func applicationShouldHandleReopen(_ sender: NSApplication, hasVisibleWindows flag: Bool) -> Bool {
        if !flag {
            sender.activate(ignoringOtherApps: true)
            if let existing = sender.windows.first(where: { $0.canBecomeMain && $0.isVisible }) {
                existing.makeKeyAndOrderFront(nil)
            } else {
                openMainWindowHandler?()
            }
        }
        return true
    }

    func applicationWillTerminate(_ notification: Notification) {
        watchFolder.stop()
        keepAwake.update(enabled: false, arriving: false)
        store.disconnect()
        engineManager.stopSync()
    }

    func applicationShouldTerminateAfterLastWindowClosed(_ sender: NSApplication) -> Bool {
        false
    }

    #if DEBUG
    private var debugPanel: NSPanel?

    private func registerDebugWindowTestHooks() {
        let center = DistributedNotificationCenter.default()
        center.addObserver(
            forName: Notification.Name("com.mare.app.debug.test.closeWindows"),
            object: nil,
            queue: .main
        ) { _ in
            Task { @MainActor in
                for window in NSApplication.shared.windows where window.canBecomeMain {
                    window.close()
                }
            }
        }
        center.addObserver(
            forName: Notification.Name("com.mare.app.debug.test.reopenWindow"),
            object: nil,
            queue: .main
        ) { [weak self] _ in
            Task { @MainActor in
                guard let self else { return }
                let hasVisible = NSApplication.shared.windows.contains { $0.canBecomeMain && $0.isVisible }
                _ = self.applicationShouldHandleReopen(NSApplication.shared, hasVisibleWindows: hasVisible)
            }
        }
        // Repete o aviso de concluído do primeiro item pronto, para capturas da prévia.
        center.addObserver(
            forName: Notification.Name("com.mare.app.debug.test.notifyCompleted"),
            object: nil,
            queue: .main
        ) { [weak self] _ in
            Task { @MainActor in
                guard let torrent = self?.store.torrents.first(where: { $0.cycleStage == .ready }) else { return }
                NotificationManager.shared.notifyDownloadCompleted(torrentName: torrent.name, infoHash: torrent.infoHash)
            }
        }
        // Simula os avisos negados, para a captura da linha dos Ajustes.
        center.addObserver(
            forName: Notification.Name("com.mare.app.debug.test.badgeBlocked"),
            object: nil,
            queue: .main
        ) { [weak self] _ in
            Task { @MainActor in self?.outside.setDockBadgeBlocked(true) }
        }
        // Troca a aparência (system, dark, light) para as capturas da prévia.
        center.addObserver(
            forName: Notification.Name("com.mare.app.debug.test.appearance"),
            object: nil,
            queue: .main
        ) { note in
            let raw = note.object as? String ?? ""
            Task { @MainActor in (AppearanceChoice(rawValue: raw) ?? .system).apply() }
        }
        // Abre a janela de escolha do primeiro torrent que espera, e a faxina.
        center.addObserver(
            forName: Notification.Name("com.mare.app.debug.test.openChooser"),
            object: nil,
            queue: .main
        ) { [weak self] _ in
            Task { @MainActor in
                guard let self,
                      let torrent = self.store.torrents.first(where: { $0.awaitingSelection == true }) else { return }
                ChooserWindows.shared.open(torrentID: torrent.id, store: self.store)
            }
        }
        center.addObserver(
            forName: Notification.Name("com.mare.app.debug.test.openCleanup"),
            object: nil,
            queue: .main
        ) { [weak self] _ in
            Task { @MainActor in self?.store.cleanupRequested = true }
        }
        // Abre as janelas de versão (notes, history, about) para capturas da prévia.
        center.addObserver(
            forName: Notification.Name("com.mare.app.debug.test.openVersion"),
            object: nil,
            queue: .main
        ) { note in
            let raw = note.object as? String ?? ""
            Task { @MainActor in
                guard let kind = VersionWindows.Kind(rawValue: raw) else { return }
                VersionWindows.shared.show(kind)
            }
        }
        // Abre o painel da barra de menus para capturas da prévia.
        center.addObserver(
            forName: Notification.Name("com.mare.app.debug.test.openMenuBarPanel"),
            object: nil,
            queue: .main
        ) { [weak self] _ in
            Task { @MainActor in
                guard let self else { return }
                // O item da barra não abre por evento sintético: o conteúdo do painel
                // vai numa janela própria, com o mesmo store.
                let panel = NSPanel(
                    contentRect: NSRect(x: 900, y: 300, width: 340, height: 600),
                    styleMask: [.titled, .nonactivatingPanel], backing: .buffered, defer: false
                )
                panel.title = "Painel da barra (prévia)"
                panel.backgroundColor = WindowColor.contentNS
                panel.contentView = NSHostingView(
                    rootView: MenuBarPanel(keepAwake: self.keepAwake).environment(self.store)
                )
                panel.setContentSize(panel.contentView!.fittingSize)
                panel.orderFrontRegardless()
                self.debugPanel = panel
            }
        }
    }

    private static func findButton(in view: NSView?) -> NSStatusBarButton? {
        guard let view else { return nil }
        if let button = view as? NSStatusBarButton { return button }
        for sub in view.subviews { if let found = findButton(in: sub) { return found } }
        return nil
    }
    #endif
}
