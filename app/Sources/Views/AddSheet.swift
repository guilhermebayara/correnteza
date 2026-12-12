import AppKit
import SwiftUI

/// Escolha dos arquivos na folha Adicionar (B-Folha, decisão de 10/12): arquivos por
/// grupo, com o grupo em três estados, e a contagem do que vai baixar.
struct FileChoicePlan: Equatable {
    struct Entry: Identifiable, Equatable {
        let index: Int
        let name: String
        let length: Int64

        var id: Int { index }
    }

    struct Group: Identifiable, Equatable {
        let name: String
        let entries: [Entry]

        var id: String { name }
    }

    enum Mark: Equatable {
        case all
        case some
        case none
    }

    /// Arquivos soltos na raiz do torrent, fora de qualquer pasta.
    let loose: [Entry]
    let groups: [Group]
    var selected: Set<Int>
    var collapsed: Set<String>

    init(files: [TorrentFile]) {
        // A ordem do caminho é a mesma que o motor usa para baixar em ordem.
        let sorted = files.sorted { $0.path.localizedStandardCompare($1.path) == .orderedAscending }
        var loose: [Entry] = []
        var names: [String] = []
        var members: [String: [Entry]] = [:]
        for file in sorted {
            let parts = file.path.split(separator: "/", maxSplits: 1).map(String.init)
            if parts.count == 2 {
                if members[parts[0]] == nil { names.append(parts[0]) }
                members[parts[0], default: []].append(Entry(index: file.index, name: parts[1], length: file.length))
            } else {
                loose.append(Entry(index: file.index, name: file.path, length: file.length))
            }
        }
        self.loose = loose
        self.groups = names.map { Group(name: $0, entries: members[$0] ?? []) }
        self.selected = Set(files.map(\.index))
        // Com mais de um grupo, o primeiro abre e os outros ficam recolhidos.
        self.collapsed = groups.count > 1 ? Set(groups.dropFirst().map(\.name)) : []
    }

    var allEntries: [Entry] { loose + groups.flatMap(\.entries) }
    /// A ordem em que a folha mostra os arquivos, mandada ao motor para o "Baixar em ordem".
    var displayOrder: [Int] { allEntries.map(\.index) }
    var totalCount: Int { allEntries.count }
    var totalBytes: Int64 { allEntries.reduce(0) { $0 + $1.length } }
    var selectedCount: Int { allEntries.filter { selected.contains($0.index) }.count }
    var selectedBytes: Int64 {
        allEntries.reduce(0) { selected.contains($1.index) ? $0 + $1.length : $0 }
    }

    func mark(_ group: Group) -> Mark {
        let count = group.entries.filter { selected.contains($0.index) }.count
        if count == 0 { return .none }
        return count == group.entries.count ? .all : .some
    }

    func summary(_ group: Group) -> String {
        let marked = group.entries.filter { selected.contains($0.index) }
        let bytes = marked.isEmpty
            ? group.entries.reduce(Int64(0)) { $0 + $1.length }
            : marked.reduce(Int64(0)) { $0 + $1.length }
        return tr("\(marked.count) de \(group.entries.count) · \(Formatters.bytes(bytes))",
                  "\(marked.count) of \(group.entries.count) · \(Formatters.bytes(bytes))")
    }

    /// Grupo inteiro marcado desmarca tudo; parcial ou vazio marca tudo.
    mutating func toggle(_ group: Group) {
        let indices = group.entries.map(\.index)
        if mark(group) == .all {
            selected.subtract(indices)
        } else {
            selected.formUnion(indices)
        }
    }

    mutating func toggle(file index: Int) {
        if selected.remove(index) == nil { selected.insert(index) }
    }

    mutating func toggleCollapsed(_ group: Group) {
        if collapsed.remove(group.name) == nil { collapsed.insert(group.name) }
    }

    mutating func markAll() { selected = Set(allEntries.map(\.index)) }
    mutating func markNone() { selected.removeAll() }

    static func countText(_ count: Int) -> String {
        count == 1 ? tr("1 arquivo", "1 file") : tr("\(count) arquivos", "\(count) files")
    }

    var willDownloadText: String {
        "\(Self.countText(selectedCount)), \(Formatters.bytes(selectedBytes))"
    }
}

enum FolderDisplay {
    /// Nome que o Finder mostra para a pasta.
    static func name(_ path: String) -> String {
        guard !path.isEmpty else { return "" }
        return FileManager.default.displayName(atPath: path)
    }

    /// A pasta que existe mais perto do caminho, subindo até a raiz.
    static func nearestExisting(_ path: String) -> URL {
        var url = URL(fileURLWithPath: path.isEmpty ? NSHomeDirectory() : path, isDirectory: true)
        var isDirectory: ObjCBool = false
        while url.path != "/" {
            if FileManager.default.fileExists(atPath: url.path, isDirectory: &isDirectory), isDirectory.boolValue {
                return url
            }
            url = url.deletingLastPathComponent()
        }
        return url
    }

    static func freeBytes(near path: String) -> Int64? {
        let url = nearestExisting(path)
        let values = try? url.resourceValues(forKeys: [.volumeAvailableCapacityForImportantUsageKey])
        return values?.volumeAvailableCapacityForImportantUsage
    }

    /// Painel do Finder para escolher uma pasta.
    @MainActor
    static func choose(startingAt path: String, message: String? = nil, prompt: String = tr("Escolher", "Choose")) -> URL? {
        let panel = NSOpenPanel()
        panel.canChooseDirectories = true
        panel.canChooseFiles = false
        panel.canCreateDirectories = true
        panel.allowsMultipleSelection = false
        panel.prompt = prompt
        if let message { panel.message = message }
        panel.directoryURL = nearestExisting(path)
        return panel.runModal() == .OK ? panel.url : nil
    }
}

/// Botão de pasta da folha e dos Ajustes: mostra a pasta e abre o painel do Finder.
struct FolderButton: View {
    let path: String
    var enabled = true
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            HStack(spacing: 8) {
                Image(systemName: "folder")
                    .font(.system(size: 12))
                    .foregroundStyle(WindowColor.tertiary)
                Text(FolderDisplay.name(path))
                    .font(.system(size: 13))
                    .foregroundStyle(WindowColor.text)
                    .lineLimit(1)
                    .truncationMode(.middle)
                    .frame(maxWidth: .infinity, alignment: .leading)
                Image(systemName: "chevron.down")
                    .font(.system(size: 9, weight: .semibold))
                    .foregroundStyle(WindowColor.tertiary)
            }
            .padding(.horizontal, 10)
            .frame(height: 28)
            .background(WindowColor.field, in: RoundedRectangle(cornerRadius: 8))
            .overlay { RoundedRectangle(cornerRadius: 8).strokeBorder(WindowColor.fieldEdge) }
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .disabled(!enabled)
        .help(path)
        .accessibilityLabel(FolderDisplay.name(path))
    }
}

/// Primeiro passo da folha quando ainda não há torrent: o link magnet. Abre vazio pelo
/// botão Adicionar ou com o link do Cmd-V. A folha nunca lê a área de transferência
/// sozinha (decisão de 10/12).
struct AddLinkSheet: View {
    @Environment(\.dismiss) private var dismiss
    let onAdd: (String) -> Void

    @State private var magnetURI: String

    init(initialLink: String = "", onAdd: @escaping (String) -> Void) {
        self.onAdd = onAdd
        _magnetURI = State(initialValue: initialLink)
    }

    static func isMagnet(_ text: String) -> Bool {
        text.trimmingCharacters(in: .whitespacesAndNewlines).lowercased().hasPrefix("magnet:?")
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            Text(tr("Adicionar link magnet", "Add magnet link"))
                .font(.system(size: 21, weight: .bold, design: .rounded))

            VStack(alignment: .leading, spacing: 6) {
                Text(tr("Link magnet", "Magnet link"))
                    .font(.system(size: 12))
                    .foregroundStyle(WindowColor.secondary)
                TextEditor(text: $magnetURI)
                    .font(.system(size: 12, design: .monospaced))
                    .scrollContentBackground(.hidden)
                    .frame(height: 84)
                    .padding(6)
                    .background(WindowColor.field, in: RoundedRectangle(cornerRadius: 8))
                    .overlay { RoundedRectangle(cornerRadius: 8).strokeBorder(WindowColor.fieldEdge) }
            }

            HStack(spacing: 10) {
                Spacer()
                Button(tr("Cancelar", "Cancel")) { dismiss() }
                    .buttonStyle(WindowButtonStyle.secondary(height: 32, horizontalPadding: 14))
                    .keyboardShortcut(.cancelAction)
                Button(tr("Adicionar", "Add")) {
                    onAdd(magnetURI.trimmingCharacters(in: .whitespacesAndNewlines))
                    dismiss()
                }
                .buttonStyle(WindowButtonStyle.primary(height: 32, horizontalPadding: 18))
                .disabled(!Self.isMagnet(magnetURI))
                .keyboardShortcut(.defaultAction)
            }
        }
        .padding(24)
        .frame(width: 520)
        .background(WindowColor.content)
        .foregroundStyle(WindowColor.text)
    }
}

/// Cmd-V na janela: lê a área de transferência só por ação da pessoa e devolve o link magnet.
enum PasteShortcut {
    static func magnet(in pasteboard: NSPasteboard) -> String? {
        guard let text = pasteboard.string(forType: .string)?.trimmingCharacters(in: .whitespacesAndNewlines),
              AddLinkSheet.isMagnet(text) else { return nil }
        return text
    }
}
