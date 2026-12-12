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
        .defaultSize(width: 900, height: 600)
        .commands { MainCommands(store: appDelegate.store, engine: appDelegate.engineManager, sort: $sort) }

        Settings {
            SettingsView(watchFolder: appDelegate.watchFolder, outside: appDelegate.outside)
                .environment(appDelegate.store)
        }

        // Item da barra de menus: presente por padrão; a pessoa pode ocultar nos Ajustes (pedido de 11/12).
        MenuBarExtra(isInserted: Binding(
            get: { appDelegate.outside.showInMenuBar },
            set: { appDelegate.outside.showInMenuBar = $0 }
        )) {
            MenuBarPanel(keepAwake: appDelegate.keepAwake)
                .environment(appDelegate.store)
        } label: {
            MenuBarLabel(preferences: appDelegate.outside)
                .environment(appDelegate.store)
        }
        .menuBarExtraStyle(.window)
    }
}

/// Atalhos da especificação Horizonte. Delete, Cmd-Delete e Cmd-V ficam no monitor de teclas
/// da janela, porque dentro da busca valem para o texto.
private struct MainCommands: Commands {
    let store: TorrentStore
    let engine: EngineManager
    @Binding var sort: TorrentSort

    var body: some Commands {
        // Sobre e histórico de versões (decisão de 12/12): leem o versoes.json.
        CommandGroup(replacing: .appInfo) {
            Button(tr("Sobre o \(AppIdentity.current.appName)", "About \(AppIdentity.current.appName)")) {
                VersionWindows.shared.show(.about)
            }
        }
        CommandGroup(replacing: .help) {
            Button(tr("Histórico de versões", "Version History")) { VersionWindows.shared.show(.history) }
        }
        CommandGroup(replacing: .newItem) {
            Button(tr("Adicionar…", "Add…")) { MainActions.chooseTorrentFiles(store: store) }
                .keyboardShortcut("o", modifiers: .command)
                .disabled(!engine.state.isRunning)
            Button(tr("Adicionar link magnet…", "Add magnet link…")) { store.linkSheetRequested = true }
                .disabled(!engine.state.isRunning)
        }
        CommandGroup(after: .textEditing) {
            Button(tr("Buscar", "Search")) { store.searchFocusRequest += 1 }
                .keyboardShortcut("f", modifiers: .command)
        }
        CommandGroup(before: .sidebar) {
            Button(store.sidebarHidden ? tr("Mostrar barra lateral", "Show Sidebar") : tr("Ocultar barra lateral", "Hide Sidebar")) {
                store.sidebarHidden.toggle()
            }
            .keyboardShortcut("s", modifiers: [.control, .command])
            Divider()
            ForEach(SidebarFilter.allCases) { filter in
                Button(filter.title) { store.selectedFilter = filter }
                    .keyboardShortcut(KeyEquivalent(filter.shortcutKey), modifiers: .command)
            }
            Divider()
            Picker(tr("Ordenar por", "Sort By"), selection: $sort) {
                ForEach(TorrentSort.allCases) { order in
                    Text(order.title).tag(order)
                }
            }
            Divider()
        }
        CommandMenu(tr("Torrent", "Torrent")) {
            let hasSelection = !store.selectedTorrentIDs.isEmpty
            Button(tr("Pausar ou retomar", "Pause or Resume")) { MainActions.togglePauseSelection(store: store) }
                .keyboardShortcut("p", modifiers: [.command, .shift])
                .disabled(!hasSelection)
            Button(tr("Mostrar no Finder", "Show in Finder")) { MainActions.revealSelection(store: store) }
                .keyboardShortcut("r", modifiers: [.command, .shift])
                .disabled(!hasSelection)
            Divider()
            Button(tr("Tirar da lista (⌫)", "Remove from List (⌫)")) {
                MainActions.removeSelection(store: store, deleteFiles: false)
            }
            .disabled(!hasSelection)
            Button(tr("Apagar com os arquivos (⌘⌫)", "Delete with Files (⌘⌫)")) {
                MainActions.removeSelection(store: store, deleteFiles: true)
            }
            .disabled(!hasSelection)
            Divider()
            Button(tr("Fazer faxina…", "Tidy Up…")) { store.cleanupRequested = true }
                .keyboardShortcut("k", modifiers: [.command, .shift])
        }
    }
}
