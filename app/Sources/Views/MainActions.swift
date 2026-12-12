import AppKit
import SwiftUI
import UniformTypeIdentifiers

/// Ações da janela principal que também têm atalho no menu.
@MainActor
enum MainActions {
    /// Adicionar abre direto o painel do Finder para escolher arquivos .torrent (pedido de 11/12).
    static func chooseTorrentFiles(store: TorrentStore) {
        let panel = NSOpenPanel()
        panel.canChooseFiles = true
        panel.canChooseDirectories = false
        panel.allowsMultipleSelection = true
        if let type = UTType(filenameExtension: "torrent") {
            panel.allowedContentTypes = [type]
        }
        panel.prompt = tr("Adicionar", "Add")
        panel.message = tr(
            "Escolha um ou mais arquivos .torrent. Para um link magnet, copie e tecle ⌘V na janela.",
            "Choose one or more .torrent files. For a magnet link, copy it and press ⌘V in the window."
        )
        guard panel.runModal() == .OK else { return }
        let urls = panel.urls
        Task {
            for url in urls {
                await store.addTorrentFile(url: url, source: .other)
            }
        }
    }

    /// Cmd-V com um magnet na área de transferência adiciona direto (pedido de 11/12).
    /// A área de transferência só é lida por ação da pessoa.
    @discardableResult
    static func pasteMagnet(store: TorrentStore) -> Bool {
        guard let link = PasteShortcut.magnet(in: .general) else { return false }
        Task { await store.addMagnet(uri: link, source: .pasted) }
        return true
    }

    static func togglePauseSelection(store: TorrentStore) {
        let targets = store.selectedTorrents
        guard !targets.isEmpty else { return }
        let allPaused = targets.allSatisfy { $0.status == .paused }
        Task { await store.setPaused(targets, paused: !allPaused) }
    }

    static func revealSelection(store: TorrentStore) {
        guard let torrent = store.selectedTorrents.first else { return }
        TorrentLocation.reveal(torrent)
    }

    static func removeSelection(store: TorrentStore, deleteFiles: Bool) {
        let targets = store.selectedTorrents
        guard !targets.isEmpty else { return }
        Task { await store.remove(targets, deleteFiles: deleteFiles) }
    }
}
