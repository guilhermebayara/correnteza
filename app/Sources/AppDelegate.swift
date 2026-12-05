import AppKit
import Foundation

@MainActor
final class AppDelegate: NSObject, NSApplicationDelegate {
    let engineManager = EngineManager()
    let store = TorrentStore()

    func applicationDidFinishLaunching(_ notification: Notification) {
        NotificationManager.shared.configure()
        engineManager.start { [weak self] url, token in
            self?.store.connect(baseURL: url, token: token)
        }
    }

    func application(_ application: NSApplication, open urls: [URL]) {
        store.handleIncomingURLs(urls)
    }

    func applicationWillTerminate(_ notification: Notification) {
        store.disconnect()
        engineManager.stopSync()
    }

    func applicationShouldTerminateAfterLastWindowClosed(_ sender: NSApplication) -> Bool {
        false
    }
}
