import SwiftUI
import UniformTypeIdentifiers

/// O que a pessoa arrasta para a janela: um arquivo .torrent ou o texto de um link magnet.
enum DroppedItem: Equatable {
    case torrentFile(URL)
    case magnet(String)

    /// Nome que o véu mostra: o do arquivo, ou o `dn` do link.
    var displayName: String {
        switch self {
        case .torrentFile(let url):
            return url.lastPathComponent
        case .magnet(let link):
            let name = URLComponents(string: link)?.queryItems?
                .first(where: { $0.name.lowercased() == "dn" })?.value
            if let name, !name.isEmpty { return name }
            return tr("Link magnet", "Magnet link")
        }
    }

    static func parse(fileURL: URL) -> DroppedItem? {
        fileURL.pathExtension.lowercased() == "torrent" ? .torrentFile(fileURL) : nil
    }

    static func parse(text: String) -> DroppedItem? {
        let trimmed = text.trimmingCharacters(in: .whitespacesAndNewlines)
        return AddLinkSheet.isMagnet(trimmed) ? .magnet(trimmed) : nil
    }
}

/// Véu de arrastar (A-Arrastar, decisão de 10/12): cobre a área do conteúdo em qualquer
/// filtro e na janela estreita, para .torrent e para link magnet.
struct DropVeil: ViewModifier {
    @Environment(TorrentStore.self) private var store
    @State private var isTargeted = false
    @State private var preview: String?

    static let types: [UTType] = [.fileURL, .url, .plainText]

    func body(content: Content) -> some View {
        content
            .onDrop(of: Self.types, delegate: Delegate(
                isTargeted: $isTargeted,
                preview: $preview,
                onItem: { item in
                    Task { @MainActor in
                        switch item {
                        case .torrentFile(let url): await store.addTorrentFile(url: url, source: .torrentFile)
                        case .magnet(let link): await store.addMagnet(uri: link, source: .pasted)
                        }
                    }
                }
            ))
            .overlay {
                if isTargeted {
                    veil.allowsHitTesting(false)
                        .transition(.opacity)
                }
            }
            .animation(Motion.fade, value: isTargeted)
    }

    /// Horizonte: borda interna de 2 em cobalto e "Solte para adicionar", em 150 ms.
    private var veil: some View {
        ZStack {
            WindowColor.content.opacity(0.88)
            Rectangle()
                .strokeBorder(WindowColor.receive, lineWidth: 2)
            VStack(spacing: 12) {
                TorrentGlyphView(state: TorrentGlyphState(kind: .metadata(returned: false)), size: 44, cut: WindowColor.content)
                Text(tr("Solte para adicionar", "Drop to add"))
                    .font(.system(size: 17, weight: .semibold))
                    .foregroundStyle(WindowColor.text)
                if let preview {
                    Text(tr("\(preview) · entra em Chegando", "\(preview) · goes to Arriving"))
                        .font(.system(size: 13))
                        .foregroundStyle(WindowColor.secondary)
                        .lineLimit(1)
                        .truncationMode(.middle)
                }
            }
            .padding(32)
        }
    }

    private struct Delegate: DropDelegate {
        @Binding var isTargeted: Bool
        @Binding var preview: String?
        let onItem: @MainActor (DroppedItem) -> Void

        func validateDrop(info: DropInfo) -> Bool {
            info.hasItemsConforming(to: DropVeil.types)
        }

        func dropEntered(info: DropInfo) {
            isTargeted = true
            preview = nil
            // O nome chega da área de arrastar enquanto o véu já aparece.
            if let provider = info.itemProviders(for: DropVeil.types).first {
                Self.load(provider) { item in
                    if isTargeted { preview = item?.displayName }
                }
            }
        }

        func dropExited(info: DropInfo) {
            isTargeted = false
            preview = nil
        }

        func dropUpdated(info: DropInfo) -> DropProposal? {
            DropProposal(operation: .copy)
        }

        func performDrop(info: DropInfo) -> Bool {
            isTargeted = false
            preview = nil
            let providers = info.itemProviders(for: DropVeil.types)
            guard !providers.isEmpty else { return false }
            for provider in providers {
                Self.load(provider) { item in
                    if let item { onItem(item) }
                }
            }
            return true
        }

        /// Lê um arquivo, um URL ou um texto, nessa ordem, e entrega na fila principal.
        static func load(_ provider: NSItemProvider, completion: @escaping @MainActor (DroppedItem?) -> Void) {
            func finish(_ item: DroppedItem?) {
                Task { @MainActor in completion(item) }
            }
            if provider.hasItemConformingToTypeIdentifier(UTType.fileURL.identifier) {
                _ = provider.loadObject(ofClass: URL.self) { url, _ in
                    finish(url.flatMap { $0.isFileURL ? DroppedItem.parse(fileURL: $0) : DroppedItem.parse(text: $0.absoluteString) })
                }
            } else if provider.canLoadObject(ofClass: URL.self) {
                _ = provider.loadObject(ofClass: URL.self) { url, _ in
                    finish(url.flatMap { DroppedItem.parse(text: $0.absoluteString) })
                }
            } else if provider.canLoadObject(ofClass: String.self) {
                _ = provider.loadObject(ofClass: String.self) { text, _ in
                    finish(text.flatMap { DroppedItem.parse(text: $0) })
                }
            } else {
                finish(nil)
            }
        }
    }
}
