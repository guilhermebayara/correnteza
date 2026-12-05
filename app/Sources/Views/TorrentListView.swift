import AppKit
import SwiftUI

struct TorrentListView: View {
    @Environment(TorrentStore.self) private var store
    let onRequestAddMagnet: () -> Void
    let onRequestOpenTorrent: () -> Void
    let onRequestRemove: (Torrent) -> Void

    var body: some View {
        @Bindable var bindableStore = store

        Group {
            if store.filteredTorrents.isEmpty {
                emptyState
            } else {
                List(selection: $bindableStore.selectedTorrentID) {
                    ForEach(store.filteredTorrents) { torrent in
                        TorrentRowView(torrent: torrent) {
                            Task { await store.togglePause(torrent) }
                        }
                        .tag(torrent.id)
                        .contextMenu {
                            Button(torrent.status == .paused ? "Retomar" : "Pausar") {
                                Task { await store.togglePause(torrent) }
                            }
                            Button("Mostrar no Finder") {
                                revealInFinder(torrent)
                            }
                            Divider()
                            Button("Remover da fila", role: .destructive) {
                                Task { await store.remove(torrent, deleteFiles: false) }
                            }
                            Button("Remover e apagar arquivos", role: .destructive) {
                                onRequestRemove(torrent)
                            }
                        }
                    }
                }
                .listStyle(.inset(alternatesRowBackgrounds: true))
            }
        }
    }

    private var emptyState: some View {
        ContentUnavailableView {
            Label(
                store.torrents.isEmpty ? "Nenhum torrent na fila" : "Nenhum resultado encontrado",
                systemImage: store.torrents.isEmpty ? "arrow.down.doc" : "magnifyingglass"
            )
        } description: {
            if store.torrents.isEmpty {
                Text("Arraste um arquivo .torrent para esta janela ou cole um link magnet para começar.")
            } else {
                Text("Ajuste o filtro da barra lateral ou o termo de busca.")
            }
        } actions: {
            if store.torrents.isEmpty {
                HStack(spacing: 10) {
                    Button("Colar Magnet Link") {
                        onRequestAddMagnet()
                    }
                    .buttonStyle(.borderedProminent)

                    Button("Abrir .torrent") {
                        onRequestOpenTorrent()
                    }
                }
            }
        }
    }

    private func revealInFinder(_ torrent: Torrent) {
        let base = URL(fileURLWithPath: torrent.savePath)
        let target = base.appendingPathComponent(torrent.name)
        if FileManager.default.fileExists(atPath: target.path) {
            NSWorkspace.shared.activateFileViewerSelecting([target])
        } else {
            NSWorkspace.shared.open(base)
        }
    }
}
