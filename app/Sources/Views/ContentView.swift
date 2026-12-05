import AppKit
import SwiftUI
import UniformTypeIdentifiers

struct ContentView: View {
    @Environment(EngineManager.self) private var engineManager
    @Environment(TorrentStore.self) private var store
    @Environment(\.openWindow) private var openWindow

    var onRegisterOpenWindow: (@MainActor @escaping () -> Void) -> Void = { _ in }

    @State private var isInspectorPresented = true
    @State private var isAddMagnetPresented = false
    @State private var isDropTargeted = false
    @State private var torrentPendingRemoval: Torrent?

    var body: some View {
        @Bindable var bindableStore = store

        NavigationSplitView {
            SidebarView()
                .navigationSplitViewColumnWidth(min: 190, ideal: 215, max: 260)
        } detail: {
            TorrentListView(
                onRequestAddMagnet: { isAddMagnetPresented = true },
                onRequestOpenTorrent: openTorrentPanel,
                onRequestRemove: { torrentPendingRemoval = $0 }
            )
            .navigationTitle(store.selectedFilter.rawValue)
            .searchable(text: $bindableStore.searchText, prompt: "Buscar torrents")
        }
        .inspector(isPresented: $isInspectorPresented) {
            TorrentInspectorView(torrent: store.selectedTorrent)
        }
        .toolbar {
            ToolbarItemGroup(placement: .primaryAction) {
                Button {
                    isAddMagnetPresented = true
                } label: {
                    Label("Magnet Link", systemImage: "link.badge.plus")
                }
                .help("Adicionar via Magnet Link")
                .disabled(!engineManager.state.isRunning)

                Button {
                    openTorrentPanel()
                } label: {
                    Label("Abrir .torrent", systemImage: "doc.badge.plus")
                }
                .help("Abrir arquivo .torrent")
                .disabled(!engineManager.state.isRunning)

                Divider()

                Button {
                    if let t = store.selectedTorrent {
                        Task { await store.togglePause(t) }
                    }
                } label: {
                    let isPaused = store.selectedTorrent?.status == .paused
                    Label(
                        isPaused ? "Retomar" : "Pausar",
                        systemImage: isPaused ? "play.fill" : "pause.fill"
                    )
                }
                .help(store.selectedTorrent?.status == .paused ? "Retomar torrent selecionado" : "Pausar torrent selecionado")
                .disabled(store.selectedTorrent == nil)

                Button {
                    if let t = store.selectedTorrent {
                        torrentPendingRemoval = t
                    }
                } label: {
                    Label("Remover", systemImage: "trash")
                }
                .help("Remover torrent selecionado")
                .disabled(store.selectedTorrent == nil)

                Button {
                    isInspectorPresented.toggle()
                } label: {
                    Label("Inspetor", systemImage: "sidebar.trailing")
                }
                .help("Mostrar ou ocultar inspetor de arquivos")
            }
        }
        .sheet(isPresented: $isAddMagnetPresented) {
            AddMagnetSheet(defaultSavePath: store.defaultSavePath) { uri, savePath in
                Task {
                    await store.addMagnet(uri: uri, savePath: savePath)
                }
            }
        }
        .confirmationDialog(
            "Remover \"\(torrentPendingRemoval?.name ?? "")\"?",
            isPresented: Binding(
                get: { torrentPendingRemoval != nil },
                set: { if !$0 { torrentPendingRemoval = nil } }
            ),
            presenting: torrentPendingRemoval
        ) { torrent in
            Button("Remover apenas da fila") {
                Task { await store.remove(torrent, deleteFiles: false) }
            }
            Button("Remover e apagar arquivos do disco", role: .destructive) {
                Task { await store.remove(torrent, deleteFiles: true) }
            }
            Button("Cancelar", role: .cancel) {}
        } message: { torrent in
            Text("Os arquivos baixados estão em \(torrent.savePath).")
        }
        .alert(
            "Erro",
            isPresented: Binding(
                get: { store.lastError != nil },
                set: { if !$0 { store.lastError = nil } }
            )
        ) {
            Button("OK", role: .cancel) {
                store.lastError = nil
            }
        } message: {
            Text(store.lastError ?? "")
        }
        .onDrop(of: [.fileURL], isTargeted: $isDropTargeted) { providers in
            handleDroppedProviders(providers)
        }
        .onAppear {
            store.setWindowVisible(true)
            onRegisterOpenWindow {
                openWindow(id: "main")
            }
        }
        .background(
            WindowVisibilityBridge(
                onVisible: { store.setWindowVisible(true) },
                onClose: { store.setWindowVisible(false) }
            )
            .frame(width: 0, height: 0)
        )
        .overlay {
            if isDropTargeted {
                RoundedRectangle(cornerRadius: 12)
                    .strokeBorder(Color.accentColor, style: StrokeStyle(lineWidth: 3, dash: [8]))
                    .background(Color.accentColor.opacity(0.08))
                    .overlay {
                        VStack(spacing: 8) {
                            Image(systemName: "arrow.down.doc.fill")
                                .font(.system(size: 36))
                                .foregroundStyle(Color.accentColor)
                            Text("Solte o arquivo .torrent para adicionar")
                                .font(.headline)
                        }
                        .padding(20)
                        .background(.regularMaterial, in: RoundedRectangle(cornerRadius: 12))
                    }
                    .padding(12)
                    .allowsHitTesting(false)
            }
        }
    }

    private func openTorrentPanel() {
        let panel = NSOpenPanel()
        panel.canChooseFiles = true
        panel.canChooseDirectories = false
        panel.allowsMultipleSelection = true
        if let torrentType = UTType(filenameExtension: "torrent") {
            panel.allowedContentTypes = [torrentType]
        }
        panel.prompt = "Adicionar"
        panel.message = "Selecione um ou mais arquivos .torrent"
        if panel.runModal() == .OK {
            for url in panel.urls {
                Task {
                    await store.addTorrentFile(url: url)
                }
            }
        }
    }

    private func handleDroppedProviders(_ providers: [NSItemProvider]) -> Bool {
        var accepted = false
        for provider in providers {
            if provider.hasItemConformingToTypeIdentifier(UTType.fileURL.identifier) {
                accepted = true
                provider.loadItem(forTypeIdentifier: UTType.fileURL.identifier, options: nil) { item, _ in
                    let resolvedURL: URL?
                    if let data = item as? Data {
                        resolvedURL = URL(dataRepresentation: data, relativeTo: nil)
                    } else if let url = item as? URL {
                        resolvedURL = url
                    } else {
                        resolvedURL = nil
                    }
                    guard let url = resolvedURL, url.pathExtension.lowercased() == "torrent" else {
                        return
                    }
                    Task { @MainActor in
                        await store.addTorrentFile(url: url)
                    }
                }
            }
        }
        return accepted
    }
}

private struct WindowVisibilityBridge: NSViewRepresentable {
    let onVisible: @MainActor () -> Void
    let onClose: @MainActor () -> Void

    func makeCoordinator() -> Coordinator {
        Coordinator(onVisible: onVisible, onClose: onClose)
    }

    func makeNSView(context: Context) -> ObserverView {
        let view = ObserverView()
        view.onWindowChange = { window in
            context.coordinator.attach(to: window)
        }
        return view
    }

    func updateNSView(_ nsView: ObserverView, context: Context) {}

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
        private var closeObserver: NSObjectProtocol?
        private var openObserver: NSObjectProtocol?
        private weak var observedWindow: NSWindow?

        init(onVisible: @escaping @MainActor () -> Void, onClose: @escaping @MainActor () -> Void) {
            self.onVisible = onVisible
            self.onClose = onClose
        }

        func attach(to window: NSWindow?) {
            guard let window, window !== observedWindow else { return }
            detach()
            observedWindow = window
            onVisible()

            closeObserver = NotificationCenter.default.addObserver(
                forName: NSWindow.willCloseNotification,
                object: window,
                queue: .main
            ) { [weak self] _ in
                Task { @MainActor in
                    self?.onClose()
                }
            }

            openObserver = NotificationCenter.default.addObserver(
                forName: NSWindow.didBecomeKeyNotification,
                object: window,
                queue: .main
            ) { [weak self] _ in
                Task { @MainActor in
                    self?.onVisible()
                }
            }
        }

        private func detach() {
            if let closeObserver {
                NotificationCenter.default.removeObserver(closeObserver)
                self.closeObserver = nil
            }
            if let openObserver {
                NotificationCenter.default.removeObserver(openObserver)
                self.openObserver = nil
            }
        }
    }
}
