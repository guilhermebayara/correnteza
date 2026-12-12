import AppKit
import SwiftUI

struct ContentView: View {
    @Environment(EngineManager.self) private var engineManager
    @Environment(TorrentStore.self) private var store
    @Environment(\.openWindow) private var openWindow

    var onRegisterOpenWindow: (@MainActor @escaping () -> Void) -> Void = { _ in }

    @AppStorage("torrentSort") private var sort: TorrentSort = .recent
    @State private var sidebarHidden = false
    @State private var linkSheet: LinkSheetRequest?
    @State private var isCleanupPresented = false
    @State private var selectionAnchor: String?
    @FocusState private var searchFocused: Bool

    var body: some View {
        GeometryReader { geometry in
            let compact = geometry.size.width < 700
            let showsSidebar = !compact && !sidebarHidden
            HStack(spacing: 0) {
                if showsSidebar { SidebarView() }

                VStack(spacing: 0) {
                    header(compact: compact, showsSidebar: showsSidebar)
                    WindowDivider()
                    TransferSummaryView(compact: compact)
                    WindowDivider()
                    TorrentListView(compact: compact, sort: sort, onSelect: select, onCleanup: {
                        isCleanupPresented = true
                    })
                    TorrentSelectionBar()
                }
                .frame(maxWidth: .infinity, maxHeight: .infinity)
                .modifier(DropVeil())
            }
            .overlay(alignment: .topLeading) {
                if !compact {
                    Button {
                        sidebarHidden.toggle()
                    } label: {
                        Image(systemName: "sidebar.left")
                            .font(.system(size: 14))
                            .foregroundStyle(WindowColor.tertiary)
                            .frame(width: WindowTrafficLights.sidebarButtonSize, height: WindowTrafficLights.sidebarButtonSize)
                            .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                    .help(showsSidebar ? "Ocultar barra lateral" : "Mostrar barra lateral")
                    .accessibilityLabel(showsSidebar ? "Ocultar barra lateral" : "Mostrar barra lateral")
                    .padding(.leading, WindowTrafficLights.sidebarButtonLeading)
                    .padding(.top, (WindowTrafficLights.stripHeight - WindowTrafficLights.sidebarButtonSize) / 2)
                }
            }
            .onChange(of: compact, initial: true) { _, compact in
                store.isSearchAvailable = !compact
                if compact { searchFocused = false }
            }
        }
        .ignoresSafeArea(.container, edges: .top)
        .frame(minWidth: 420, minHeight: 480)
        .background(WindowColor.content)
        .foregroundStyle(WindowColor.text)
        .preferredColorScheme(.dark)
        .sheet(item: $linkSheet) { request in
            AddLinkSheet(initialLink: request.link) { uri in
                Task { await store.addMagnet(uri: uri, source: .pasted) }
            }
        }
        .sheet(item: choosingBinding) { item in
            ChooseFilesSheet(torrent: item.torrent, source: store.sources[item.torrent.id])
                .environment(store)
        }
        .sheet(isPresented: $isCleanupPresented) {
            CleanupSheet(torrents: store.returnedTorrents(sortedBy: sort)) { actions in
                await store.performCleanup(actions)
            }
        }
        .alert("Erro", isPresented: Binding(
            get: { store.lastError != nil },
            set: { if !$0 { store.lastError = nil } }
        )) {
            Button("OK", role: .cancel) { store.lastError = nil }
        } message: {
            Text(store.lastError ?? "")
        }
        .onAppear {
            onRegisterOpenWindow { openWindow(id: "main") }
        }
        .onChange(of: store.cleanupRequested, initial: true) { _, requested in
            guard requested else { return }
            store.cleanupRequested = false
            if !store.returnedTorrents(sortedBy: sort).isEmpty { isCleanupPresented = true }
        }
        .background {
            WindowVisibilityBridge(
                onVisible: { store.setWindowVisible(true) },
                onClose: { store.setWindowVisible(false) },
                onKey: handleKey
            )
            .frame(width: 0, height: 0)
        }
    }

    private var choosingBinding: Binding<ChoosingItem?> {
        Binding(
            get: {
                guard let id = store.choosingTorrentID,
                      let torrent = store.torrents.first(where: { $0.id == id && $0.isAwaitingChoice }) else { return nil }
                return ChoosingItem(torrent: torrent)
            },
            set: { if $0 == nil { store.choosingTorrentID = nil } }
        )
    }

    private func header(compact: Bool, showsSidebar: Bool) -> some View {
        let alignedToTrafficLights = compact || !showsSidebar
        return HStack(spacing: 12) {
            if compact {
                Spacer(minLength: WindowTrafficLights.sidebarButtonLeading)
                filterMenu
            } else if showsSidebar {
                Text(store.selectedFilter.rawValue)
                    .font(.system(size: 15, weight: .semibold))
                Spacer(minLength: 4)
            } else {
                Text(store.selectedFilter.rawValue)
                    .font(.system(size: 15, weight: .semibold))
                    .padding(.leading, 100)
                Spacer(minLength: 4)
            }

            if !compact { searchField }

            Button {
                linkSheet = LinkSheetRequest(link: "")
            } label: {
                if compact {
                    Image(systemName: "plus").accessibilityLabel("Adicionar")
                } else {
                    Text("Adicionar")
                }
            }
            .buttonStyle(WindowButtonStyle.primary(horizontalPadding: compact ? 0 : 14))
            .disabled(!engineManager.state.isRunning)
            .help("Adicionar")
        }
        .padding(.horizontal, compact ? 16 : 24)
        .frame(height: alignedToTrafficLights ? WindowTrafficLights.stripHeight : 52)
        .frame(height: 52, alignment: alignedToTrafficLights ? .top : .center)
    }

    private var filterMenu: some View {
        let counts = store.counts
        return Menu {
            ForEach(SidebarFilter.allCases) { filter in
                Button("\(filter.rawValue) (\(counts[filter, default: 0]))") {
                    store.selectedFilter = filter
                }
            }
        } label: {
            Text(store.selectedFilter.rawValue)
                .font(.system(size: 13, weight: .medium))
        }
        .menuStyle(.borderlessButton)
        .fixedSize()
        .accessibilityLabel("Filtro, \(store.selectedFilter.rawValue)")
    }

    private var searchField: some View {
        @Bindable var store = store
        return HStack(spacing: 7) {
            Image(systemName: "magnifyingglass")
                .foregroundStyle(WindowColor.tertiary)
                .accessibilityHidden(true)
            TextField("Buscar", text: $store.searchText)
                .textFieldStyle(.plain)
                .focused($searchFocused)
        }
        .font(.system(size: 13))
        .padding(.horizontal, 12)
        .frame(width: 200, height: 30)
        .background(WindowColor.field, in: RoundedRectangle(cornerRadius: 15))
        .overlay { RoundedRectangle(cornerRadius: 15).strokeBorder(WindowColor.fieldEdge) }
    }

    private func select(_ id: String, checkbox: Bool, in visible: [String]) {
        searchFocused = false
        let modifiers = NSApp.currentEvent?.modifierFlags ?? []
        if modifiers.contains(.shift), let selectionAnchor,
           let anchor = visible.firstIndex(of: selectionAnchor), let end = visible.firstIndex(of: id) {
            store.selectedTorrentIDs.formUnion(visible[min(anchor, end)...max(anchor, end)])
            return
        }

        if checkbox || modifiers.contains(.command) {
            if store.selectedTorrentIDs.remove(id) == nil { store.selectedTorrentIDs.insert(id) }
        } else {
            store.selectedTorrentIDs = [id]
        }
        selectionAnchor = id
    }

    private func handleKey(_ event: NSEvent) -> Bool {
        guard linkSheet == nil, !isCleanupPresented, store.choosingTorrentID == nil else { return false }
        let modifiers = event.modifierFlags.intersection([.command, .control, .option, .shift])
        // Cmd-V fora de um campo de texto abre a folha com o link: a área de transferência
        // só é lida por ação da pessoa (decisão de 10/12).
        if modifiers == .command, event.charactersIgnoringModifiers == "v",
           !(event.window?.firstResponder is NSTextView), engineManager.state.isRunning {
            if let link = PasteShortcut.magnet(in: .general) {
                linkSheet = LinkSheetRequest(link: link)
                return true
            }
            return false
        }
        if modifiers == .command, event.charactersIgnoringModifiers == "f", store.isSearchAvailable {
            searchFocused = true
            return true
        }
        if modifiers.isEmpty, event.keyCode == 53, !store.selectedTorrentIDs.isEmpty {
            store.selectedTorrentIDs.removeAll()
            selectionAnchor = nil
            return true
        }
        if modifiers == .command, event.charactersIgnoringModifiers == "a",
           !(event.window?.firstResponder is NSTextView) {
            let visible = store.visibleTorrents(sortedBy: sort)
            store.selectedTorrentIDs = Set(visible.map(\.id))
            selectionAnchor = visible.first?.id
            return true
        }
        return false
    }
}

private struct LinkSheetRequest: Identifiable {
    let id = UUID()
    let link: String
}

/// A folha de arquivos guarda uma foto do torrent ao abrir; muda só quando ele muda de id.
private struct ChoosingItem: Identifiable {
    let torrent: Torrent
    var id: String { torrent.id }
}

private struct WindowVisibilityBridge: NSViewRepresentable {
    let onVisible: @MainActor () -> Void
    let onClose: @MainActor () -> Void
    let onKey: @MainActor (NSEvent) -> Bool

    func makeCoordinator() -> Coordinator {
        Coordinator(onVisible: onVisible, onClose: onClose, onKey: onKey)
    }

    func makeNSView(context: Context) -> ObserverView {
        let view = ObserverView()
        view.onWindowChange = { window in
            context.coordinator.attach(to: window)
        }
        return view
    }

    func updateNSView(_ nsView: ObserverView, context: Context) {
        context.coordinator.onKey = onKey
    }

    static func dismantleNSView(_ view: ObserverView, coordinator: Coordinator) {
        view.onWindowChange = nil
        coordinator.detach()
    }

    final class ObserverView: NSView {
        var onWindowChange: ((NSWindow?) -> Void)?

        override func viewDidMoveToWindow() {
            super.viewDidMoveToWindow()
            onWindowChange?(window)
        }
    }

    @MainActor
    final class Coordinator {
        private let onVisible: @MainActor () -> Void
        private let onClose: @MainActor () -> Void
        var onKey: @MainActor (NSEvent) -> Bool
        private let trafficLights = WindowTrafficLights()
        private var keyMonitor: Any?
        private var closeObserver: NSObjectProtocol?
        private var openObservers: [NSObjectProtocol] = []
        private weak var observedWindow: NSWindow?
        private var reportedVisible = false

        init(onVisible: @escaping @MainActor () -> Void, onClose: @escaping @MainActor () -> Void,
             onKey: @escaping @MainActor (NSEvent) -> Bool) {
            self.onVisible = onVisible
            self.onClose = onClose
            self.onKey = onKey
        }

        func attach(to window: NSWindow?) {
            guard window !== observedWindow else { return }
            detach()
            observedWindow = window
            guard let window else { return }
            window.appearance = NSAppearance(named: .darkAqua)
            window.titlebarAppearsTransparent = true
            window.titlebarSeparatorStyle = .none
            window.backgroundColor = NSColor(srgbRed: 20 / 255, green: 20 / 255, blue: 20 / 255, alpha: 1)
            window.isMovableByWindowBackground = true
            reportVisible()

            let center = NotificationCenter.default
            closeObserver = center.addObserver(
                forName: NSWindow.willCloseNotification,
                object: window,
                queue: .main
            ) { [weak self] _ in
                MainActor.assumeIsolated { self?.reportClosed() }
            }

            openObservers = [NSWindow.didBecomeKeyNotification, NSWindow.didChangeOcclusionStateNotification].map { name in
                center.addObserver(forName: name, object: window, queue: .main) { [weak self] _ in
                    MainActor.assumeIsolated { self?.reportVisible() }
                }
            }
        }

        private func reportVisible() {
            guard !reportedVisible, let observedWindow, observedWindow.isVisible else { return }
            reportedVisible = true
            trafficLights.start(in: observedWindow)
            startKeyMonitor()
            onVisible()
        }

        private func reportClosed() {
            guard reportedVisible else { return }
            reportedVisible = false
            trafficLights.stop()
            stopKeyMonitor()
            onClose()
        }

        private func startKeyMonitor() {
            guard keyMonitor == nil else { return }
            keyMonitor = NSEvent.addLocalMonitorForEvents(matching: .keyDown) { [weak self] event in
                guard let self, event.window === observedWindow, onKey(event) else { return event }
                return nil
            }
        }

        private func stopKeyMonitor() {
            if let keyMonitor { NSEvent.removeMonitor(keyMonitor) }
            keyMonitor = nil
        }

        func detach() {
            stopKeyMonitor()
            if let closeObserver {
                NotificationCenter.default.removeObserver(closeObserver)
                self.closeObserver = nil
            }
            let center = NotificationCenter.default
            openObservers.forEach { center.removeObserver($0) }
            openObservers.removeAll()
            reportClosed()
            observedWindow = nil
        }
    }
}
