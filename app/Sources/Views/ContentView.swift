import AppKit
import SwiftUI

/// Janela principal da Horizonte: barra lateral recolhível, barra de ferramentas de 52,
/// gráfico espelhado e a lista por etapa. A aparência segue o que está nos Ajustes.
struct ContentView: View {
    @Environment(EngineManager.self) private var engineManager
    @Environment(TorrentStore.self) private var store
    @Environment(\.openWindow) private var openWindow
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    var onRegisterOpenWindow: (@MainActor @escaping () -> Void) -> Void = { _ in }

    @AppStorage("torrentSort") private var sort: TorrentSort = .recent
    @State private var linkSheet: LinkSheetRequest?
    @State private var isCleanupPresented = false
    @State private var selectionAnchor: String?
    @FocusState private var searchFocused: Bool

    var body: some View {
        GeometryReader { geometry in
            let compact = geometry.size.width < 700
            let showsSidebar = !compact && !store.sidebarHidden
            HStack(spacing: 0) {
                SidebarView()
                    .frame(width: showsSidebar ? SidebarView.width : 0, alignment: .trailing)
                    .clipped()
                    .accessibilityHidden(!showsSidebar)

                VStack(spacing: 0) {
                    toolbar(compact: compact, showsSidebar: showsSidebar)
                    TransferSummaryView(compact: compact)
                    TorrentListView(
                        compact: compact, sort: sort, onSelect: select,
                        onCleanup: { isCleanupPresented = true },
                        onAdd: { MainActions.chooseTorrentFiles(store: store) }
                    )
                    TorrentSelectionBar()
                }
                .frame(maxWidth: .infinity, maxHeight: .infinity)
                .modifier(DropVeil())
            }
            .overlay(alignment: .topLeading) {
                if !compact { sidebarButton(showsSidebar: showsSidebar) }
            }
            .animation(Motion.unlessReduced(Motion.sidebar, reduceMotion), value: showsSidebar)
            .onChange(of: compact, initial: true) { _, compact in
                store.isSearchAvailable = !compact
                if compact { searchFocused = false }
            }
        }
        .ignoresSafeArea(.container, edges: .top)
        .frame(minWidth: 620, minHeight: 480)
        .background(WindowColor.content)
        .foregroundStyle(WindowColor.text)
        .sheet(item: $linkSheet) { request in
            AddLinkSheet(initialLink: request.link) { uri in
                Task { await store.addMagnet(uri: uri, source: .pasted) }
            }
        }
        .sheet(isPresented: $isCleanupPresented) {
            CleanupSheet(torrents: store.returnedTorrents(sortedBy: sort)) { actions in
                await store.performCleanup(actions)
            }
        }
        .alert(tr("Erro", "Error"), isPresented: Binding(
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
        .onChange(of: store.linkSheetRequested, initial: true) { _, requested in
            guard requested else { return }
            store.linkSheetRequested = false
            linkSheet = LinkSheetRequest(link: "")
        }
        .onChange(of: store.searchFocusRequest) {
            if store.isSearchAvailable { searchFocused = true }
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

    /// Botão de recolher: alinhado à direita no cabeçalho da barra lateral (10 da borda);
    /// com ela recolhida, vai para logo depois dos botões da janela.
    private func sidebarButton(showsSidebar: Bool) -> some View {
        let size = WindowTrafficLights.sidebarButtonSize
        let leading = showsSidebar ? SidebarView.width - 10 - size : WindowTrafficLights.sidebarButtonLeading
        let label = showsSidebar
            ? tr("Ocultar barra lateral", "Hide sidebar")
            : tr("Mostrar barra lateral", "Show sidebar")
        return Button {
            store.sidebarHidden.toggle()
        } label: {
            Image(systemName: "sidebar.left")
                .font(.system(size: 14))
                .foregroundStyle(WindowColor.tertiary)
                .frame(width: size, height: size)
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .help(label + " (⌃⌘S)")
        .accessibilityLabel(label)
        .padding(.leading, leading)
        .padding(.top, (WindowTrafficLights.stripHeight - size) / 2)
    }

    private func toolbar(compact: Bool, showsSidebar: Bool) -> some View {
        let leading: CGFloat
        if compact {
            leading = WindowTrafficLights.sidebarButtonLeading
        } else if showsSidebar {
            leading = 20
        } else {
            leading = WindowTrafficLights.sidebarButtonLeading + WindowTrafficLights.sidebarButtonSize + 10
        }
        return HStack(spacing: 10) {
            if compact {
                filterMenu
            } else {
                Text(store.selectedFilter.title)
                    .font(.system(size: 15, weight: .semibold))
                    .lineLimit(1)
            }
            Spacer(minLength: 8)
            if !compact { searchField }
            Button {
                MainActions.chooseTorrentFiles(store: store)
            } label: {
                if compact {
                    Image(systemName: "plus").accessibilityLabel(tr("Adicionar", "Add"))
                } else {
                    Text(tr("Adicionar", "Add"))
                }
            }
            .buttonStyle(WindowButtonStyle.primary(horizontalPadding: compact ? 9 : 14))
            .disabled(!engineManager.state.isRunning)
            .help(tr("Adicionar arquivos .torrent (⌘O). Para magnet, ⌘V.", "Add .torrent files (⌘O). For a magnet link, ⌘V."))
        }
        .padding(.leading, leading)
        .padding(.trailing, 14)
        .frame(height: WindowTrafficLights.stripHeight)
    }

    private var filterMenu: some View {
        let counts = store.counts
        return Menu {
            ForEach(SidebarFilter.allCases) { filter in
                Button("\(filter.title) (\(Formatters.count(counts[filter, default: 0])))") {
                    store.selectedFilter = filter
                }
            }
        } label: {
            Text(store.selectedFilter.title)
                .font(.system(size: 13, weight: .medium))
        }
        .menuStyle(.borderlessButton)
        .fixedSize()
        .accessibilityLabel(tr("Filtro, \(store.selectedFilter.title)", "Filter, \(store.selectedFilter.title)"))
    }

    private var searchField: some View {
        @Bindable var store = store
        return HStack(spacing: 7) {
            Image(systemName: "magnifyingglass")
                .foregroundStyle(WindowColor.tertiary)
                .accessibilityHidden(true)
            TextField(tr("Buscar", "Search"), text: $store.searchText)
                .textFieldStyle(.plain)
                .focused($searchFocused)
        }
        .font(.system(size: 13))
        .padding(.horizontal, 12)
        .frame(width: 200, height: 30)
        .background(WindowColor.field, in: Capsule())
        .overlay { Capsule().strokeBorder(WindowColor.fieldEdge) }
        .modifier(GlassCapsule())
    }

    /// Clique escolhe um; Cmd soma ou tira; Shift estende a partir do último.
    private func select(_ id: String, in visible: [String]) {
        searchFocused = false
        let modifiers = NSApp.currentEvent?.modifierFlags ?? []
        if modifiers.contains(.shift), let selectionAnchor,
           let anchor = visible.firstIndex(of: selectionAnchor), let end = visible.firstIndex(of: id) {
            store.selectedTorrentIDs.formUnion(visible[min(anchor, end)...max(anchor, end)])
            return
        }
        if modifiers.contains(.command) {
            if store.selectedTorrentIDs.remove(id) == nil { store.selectedTorrentIDs.insert(id) }
        } else {
            store.selectedTorrentIDs = [id]
        }
        selectionAnchor = id
    }

    /// Teclas que dependem de onde está o foco: fora de um campo de texto, Cmd-V adiciona o
    /// magnet, Delete tira da lista e Cmd-Delete apaga com os arquivos.
    private func handleKey(_ event: NSEvent) -> Bool {
        guard linkSheet == nil, !isCleanupPresented else { return false }
        let modifiers = event.modifierFlags.intersection([.command, .control, .option, .shift])
        let editingText = event.window?.firstResponder is NSTextView
        if modifiers == .command, event.charactersIgnoringModifiers == "v", !editingText,
           engineManager.state.isRunning {
            return MainActions.pasteMagnet(store: store)
        }
        // Delete (51) e Delete para a frente (117).
        if !editingText, event.keyCode == 51 || event.keyCode == 117, !store.selectedTorrentIDs.isEmpty {
            if modifiers.isEmpty {
                MainActions.removeSelection(store: store, deleteFiles: false)
                return true
            }
            if modifiers == .command {
                MainActions.removeSelection(store: store, deleteFiles: true)
                return true
            }
        }
        if modifiers.isEmpty, event.keyCode == 53, !store.selectedTorrentIDs.isEmpty {
            store.selectedTorrentIDs.removeAll()
            selectionAnchor = nil
            return true
        }
        if modifiers == .command, event.charactersIgnoringModifiers == "a", !editingText {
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
            // A aparência vem do app (Ajustes > Aparência); a janela não força escuro nem claro.
            window.titlebarAppearsTransparent = true
            window.titlebarSeparatorStyle = .none
            window.backgroundColor = WindowColor.contentNS
            window.isMovableByWindowBackground = true
            // A busca não começa com o cursor: o foco só vai para ela por clique ou Cmd-F.
            DispatchQueue.main.async { [weak window] in window?.makeFirstResponder(nil) }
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
