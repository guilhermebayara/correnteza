import SwiftUI

@main
struct MareApp: App {
    @NSApplicationDelegateAdaptor(AppDelegate.self) private var appDelegate

    @AppStorage("torrentSort") private var sort: TorrentSort = .recent

    var body: some Scene {
        Window(AppIdentity.current.appName, id: "main") {
            ContentView { openWindowAction in
                appDelegate.registerOpenMainWindow(openWindowAction)
            }
            .environment(appDelegate.engineManager)
            .environment(appDelegate.store)
        }
        .windowStyle(.hiddenTitleBar)
        .windowResizability(.contentMinSize)
        .defaultSize(width: 1080, height: 680)
        .commands {
            CommandGroup(replacing: .newItem) {}
            CommandMenu("Visualizar") {
                Menu("Ordenar por") {
                    Picker("Ordenar por", selection: $sort) {
                        ForEach(TorrentSort.allCases) { order in
                            Text(order.rawValue).tag(order)
                        }
                    }
                }
            }
        }

        Settings {
            SettingsView(watchFolder: appDelegate.watchFolder)
                .environment(appDelegate.store)
        }
    }
}
