import AppKit
import Foundation

@MainActor
final class AppDelegate: NSObject, NSApplicationDelegate {
    let engineManager = EngineManager()
    let store = TorrentStore(windowVisible: false)
    lazy var watchFolder = WatchFolder { [weak self] url in
        guard let self else { return false }
        return await self.store.addTorrentFile(url: url, source: .watched)
    }
    private var openMainWindowHandler: (@MainActor () -> Void)?

    func registerOpenMainWindow(_ handler: @escaping @MainActor () -> Void) {
        openMainWindowHandler = handler
    }

    func applicationDidFinishLaunching(_ notification: Notification) {
        engineManager.onStateChange = { [weak self] state in
            self?.store.handleEngineState(state)
        }
        if ProcessInfo.processInfo.environment["XCTestConfigurationFilePath"] != nil {
            return
        }
        NotificationManager.shared.configure()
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
        store.disconnect()
        engineManager.stopSync()
    }

    func applicationShouldTerminateAfterLastWindowClosed(_ sender: NSApplication) -> Bool {
        false
    }

    #if DEBUG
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
    }
    #endif
}
