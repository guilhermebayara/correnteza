import AppKit
import SwiftUI

struct TorrentFilesView: View {
    @Environment(TorrentStore.self) private var store
    @State private var tree = FileTree(files: [])
    @State private var anchor: Int?
    let torrent: Torrent
    let compact: Bool

    var body: some View {
        ScrollView {
            LazyVStack(alignment: .leading, spacing: 0) {
                ForEach(tree.rows) { row in
                    switch row.kind {
                    case .folder(let positions):
                        folder(row, positions: positions)
                    case .file(let position):
                        if torrent.files.indices.contains(position) {
                            TorrentFileRow(file: torrent.files[position], torrent: torrent) {
                                markFile(position)
                            }
                            .padding(.leading, CGFloat(row.depth) * 26)
                        }
                    }
                }
            }
            .padding(.trailing, 8)
        }
        .frame(height: min(CGFloat(tree.rows.count) * 27, 320))
        .padding(.leading, compact ? 38 : 54)
        .padding(.trailing, 12)
        .disabled(store.fileUpdates.contains(torrent.id))
        .onChange(of: torrent.files.count, initial: true) { _, _ in
            tree = FileTree(files: torrent.files)
            anchor = nil
        }
    }

    private func folder(_ row: FileTree.Row, positions: Range<Int>) -> some View {
        let files = tree.filePositions[positions].compactMap { position in
            torrent.files.indices.contains(position) ? torrent.files[position] : nil
        }
        let selected = files.filter(\.selected)
        let allMarked = !files.isEmpty && selected.count == files.count
        let size = selected.reduce(Int64(0)) { $0 + $1.length }
        return HStack(spacing: 8) {
            WindowCheckbox(label: tr("Marcar pasta \(row.name)", "Select folder \(row.name)"), checked: allMarked, mixed: !selected.isEmpty && !allMarked) {
                apply(files.filter { $0.selected == allMarked }, selected: !allMarked)
            }
            Text(row.name).font(.system(size: 13, weight: .semibold)).lineLimit(1)
            Spacer(minLength: 4)
            Text(tr("\(selected.count) de \(files.count) · \(Formatters.bytes(size))", "\(selected.count) of \(files.count) · \(Formatters.bytes(size))"))
                .font(.system(size: 12))
                .foregroundStyle(WindowColor.secondary)
                .monospacedDigit()
                .fixedSize()
        }
        .frame(height: 27)
        .padding(.leading, CGFloat(row.depth) * 26)
    }

    private func markFile(_ position: Int) {
        guard let index = tree.rank[position] else { return }
        let selected = !torrent.files[position].selected
        if NSApp.currentEvent?.modifierFlags.contains(.shift) == true, let anchor {
            let positions = tree.filePositions[min(anchor, index)...max(anchor, index)]
            apply(positions.map { torrent.files[$0] }.filter { $0.selected != selected }, selected: selected)
        } else {
            anchor = index
            apply([torrent.files[position]], selected: selected)
        }
    }

    private func apply(_ files: [TorrentFile], selected: Bool) {
        let changes = files.map { FileSelectionUpdate(index: $0.index, selected: selected) }
        Task { await store.updateFiles(torrent, updates: changes) }
    }
}

private struct TorrentFileRow: View {
    @Environment(TorrentStore.self) private var store
    @State private var hovered = false
    let file: TorrentFile
    let torrent: Torrent
    let onMark: () -> Void

    var body: some View {
        HStack(spacing: 8) {
            WindowCheckbox(label: tr("Marcar \(file.fileName)", "Select \(file.fileName)"), checked: file.selected, action: onMark)
            Text(file.fileName)
                .font(.system(size: 13))
                .foregroundStyle(file.selected ? WindowColor.text : WindowColor.tertiary)
                .lineLimit(1)
                .frame(maxWidth: .infinity, alignment: .leading)
                .contentShape(Rectangle())
                .onTapGesture(count: 2) { TorrentLocation.open(file, in: torrent) }

            if hovered || file.priority == .high {
                Button(tr("Primeiro", "First")) {
                    let priority: FilePriority = file.priority == .high ? .normal : .high
                    Task { await store.updateFiles(torrent, updates: [FileSelectionUpdate(index: file.index, priority: priority)]) }
                }
                .buttonStyle(.plain)
                .font(.system(size: 12))
                .foregroundStyle(file.priority == .high ? WindowColor.receive : WindowColor.buttonText)
                .help(file.priority == .high ? tr("Voltar à prioridade normal", "Back to normal priority") : tr("Baixar primeiro", "Download first"))
            }
            Text(Formatters.bytes(file.length))
                .frame(minWidth: 56, alignment: .trailing)
            Text(Formatters.percent(file.progress))
                .frame(width: 37, alignment: .trailing)
        }
        .font(.system(size: 12))
        .foregroundStyle(WindowColor.secondary)
        .monospacedDigit()
        .frame(height: 27)
        .contentShape(Rectangle())
        .onHover { hovered = $0 }
    }
}

private struct FileTree {
    struct Row: Identifiable {
        enum Kind {
            case folder(Range<Int>)
            case file(Int)
        }

        let id: String
        let name: String
        let depth: Int
        let kind: Kind
    }

    private class Folder {
        enum Entry {
            case folder(String)
            case file(Int)
        }

        var children: [String: Folder] = [:]
        var order: [Entry] = []
    }

    var rows: [Row] = []
    var filePositions: [Int] = []
    var rank: [Int: Int] = [:]

    init(files: [TorrentFile]) {
        let root = Folder()
        for (position, file) in files.enumerated() {
            var current = root
            for component in file.path.split(separator: "/").dropLast().map(String.init) {
                if let child = current.children[component] {
                    current = child
                } else {
                    let child = Folder()
                    current.children[component] = child
                    current.order.append(.folder(component))
                    current = child
                }
            }
            current.order.append(.file(position))
        }
        flatten(root, prefix: "", depth: 0)
    }

    private mutating func flatten(_ folder: Folder, prefix: String, depth: Int) {
        for entry in folder.order {
            switch entry {
            case .folder(let name):
                guard let child = folder.children[name] else { continue }
                let path = prefix + "/" + name
                let rowIndex = rows.count
                let first = filePositions.count
                rows.append(Row(id: path, name: name, depth: depth, kind: .folder(first..<first)))
                flatten(child, prefix: path, depth: depth + 1)
                rows[rowIndex] = Row(id: path, name: name, depth: depth, kind: .folder(first..<filePositions.count))
            case .file(let position):
                rank[position] = filePositions.count
                filePositions.append(position)
                rows.append(Row(id: String(position), name: "", depth: depth, kind: .file(position)))
            }
        }
    }
}
