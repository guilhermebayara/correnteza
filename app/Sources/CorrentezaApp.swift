import SwiftUI

@main
struct CorrentezaApp: App {
    @NSApplicationDelegateAdaptor(AppDelegate.self) private var appDelegate

    var body: some Scene {
        WindowGroup(AppIdentity.current.appName) {
            ContentView()
                .environment(appDelegate.engineManager)
                .environment(appDelegate.store)
                .frame(minWidth: 820, minHeight: 520)
        }
        .defaultSize(width: 1080, height: 680)
        .commands {
            CommandGroup(replacing: .newItem) {}
        }
    }
}
