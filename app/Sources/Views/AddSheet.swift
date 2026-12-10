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
        return "\(marked.count) de \(group.entries.count) · \(Formatters.bytes(bytes))"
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
        count == 1 ? "1 arquivo" : "\(count) arquivos"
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
    static func choose(startingAt path: String, message: String? = nil, prompt: String = "Escolher") -> URL? {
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

/// Folha Adicionar com a lista de arquivos (B-Folha).
struct ChooseFilesSheet: View {
    @Environment(TorrentStore.self) private var store
    @Environment(\.dismiss) private var dismiss
    @Environment(\.openSettings) private var openSettings
    let torrent: Torrent
    let source: AddSource?

    @State private var plan: FileChoicePlan
    @State private var isSaving = false
    @State private var savePath: String
    @State private var inOrder: Bool

    init(torrent: Torrent, source: AddSource?) {
        self.torrent = torrent
        self.source = source
        _plan = State(initialValue: FileChoicePlan(files: torrent.files))
        _savePath = State(initialValue: torrent.savePath)
        _inOrder = State(initialValue: torrent.sequential ?? false)
    }

    private var sourceLabel: String? { source?.label }

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            VStack(alignment: .leading, spacing: 4) {
                if let sourceLabel {
                    Text(sourceLabel)
                        .font(.system(size: 12))
                        .foregroundStyle(WindowColor.secondary)
                }
                Text(torrent.name)
                    .font(.system(size: 21, weight: .bold, design: .rounded))
                    .lineLimit(2)
                Text("\(FileChoicePlan.countText(plan.totalCount)) · \(Formatters.bytes(plan.totalBytes))")
                    .font(.system(size: 13))
                    .monospacedDigit()
                    .foregroundStyle(WindowColor.secondary)
            }
            .padding(.horizontal, 24)
            .padding(.top, 22)
            .padding(.bottom, 14)

            HStack(spacing: 12) {
                if !plan.groups.isEmpty {
                    Text("Marque o grupo inteiro ou abra para escolher um por um.")
                        .foregroundStyle(WindowColor.secondary)
                        .lineLimit(1)
                }
                Spacer(minLength: 0)
                Button("Marcar tudo") { plan.markAll() }
                    .buttonStyle(.plain)
                    .foregroundStyle(WindowColor.receive)
                Button("Nada") { plan.markNone() }
                    .buttonStyle(.plain)
                    .foregroundStyle(WindowColor.receive)
            }
            .font(.system(size: 12))
            .padding(.horizontal, 24)
            .padding(.bottom, 8)

            fileList
                .padding(.horizontal, 20)

            (Text("Vai baixar ") + Text(plan.willDownloadText).foregroundColor(WindowColor.receive).fontWeight(.semibold) + Text("."))
                .font(.system(size: 13))
                .monospacedDigit()
                .foregroundStyle(WindowColor.buttonText)
                .padding(.horizontal, 24)
                .padding(.top, 10)

            HStack(alignment: .top, spacing: 10) {
                WindowCheckbox(label: "Baixar em ordem", checked: inOrder) { inOrder.toggle() }
                VStack(alignment: .leading, spacing: 2) {
                    Text("Baixar em ordem")
                        .font(.system(size: 13))
                    Text("Os arquivos chegam um depois do outro, na ordem da lista, para começar a usar antes do resto.")
                        .font(.system(size: 12))
                        .foregroundStyle(WindowColor.tertiary)
                }
                .contentShape(Rectangle())
                .onTapGesture { inOrder.toggle() }
            }
            .padding(.horizontal, 24)
            .padding(.top, 14)

            VStack(alignment: .leading, spacing: 14) {
                destination
                footer
                    .padding(.top, 6)
            }
            .font(.system(size: 13))
            .padding(.horizontal, 24)
            .padding(.top, 16)
            .padding(.bottom, 20)
        }
        .frame(width: 640)
        .background(WindowColor.sidebar)
        .foregroundStyle(WindowColor.text)
        .preferredColorScheme(.dark)
        .onChange(of: store.torrents) { _, current in
            // A folha fecha se o torrent sair da lista ou deixar de esperar a escolha.
            if !current.contains(where: { $0.id == torrent.id && $0.isAwaitingChoice }), !isSaving {
                dismiss()
            }
        }
    }

    private var fileList: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 0) {
                ForEach(plan.loose) { entry in
                    fileRow(entry, indent: 12)
                }
                ForEach(Array(plan.groups.enumerated()), id: \.element.id) { position, group in
                    if position > 0 || !plan.loose.isEmpty {
                        WindowDivider()
                    }
                    groupRow(group)
                    if !plan.collapsed.contains(group.name) {
                        ForEach(group.entries) { entry in
                            fileRow(entry, indent: 40)
                        }
                    }
                }
            }
            .padding(.vertical, 2)
        }
        .frame(maxHeight: 300)
        .fixedSize(horizontal: false, vertical: true)
        .font(.system(size: 13))
        .background(WindowColor.card, in: RoundedRectangle(cornerRadius: 10))
        .overlay { RoundedRectangle(cornerRadius: 10).strokeBorder(WindowColor.cardEdge) }
    }

    private func groupRow(_ group: FileChoicePlan.Group) -> some View {
        let mark = plan.mark(group)
        let collapsed = plan.collapsed.contains(group.name)
        return HStack(spacing: 8) {
            Button {
                plan.toggleCollapsed(group)
            } label: {
                Image(systemName: collapsed ? "chevron.right" : "chevron.down")
                    .font(.system(size: 9, weight: .semibold))
                    .foregroundStyle(WindowColor.tertiary)
                    .frame(width: 16, height: 16)
                    .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .accessibilityLabel(collapsed ? "Abrir \(group.name)" : "Recolher \(group.name)")
            WindowCheckbox(label: "Marcar \(group.name)", checked: mark == .all, mixed: mark == .some) {
                plan.toggle(group)
            }
            Text(group.name)
                .fontWeight(.semibold)
                .lineLimit(1)
                .frame(maxWidth: .infinity, alignment: .leading)
            Text(plan.summary(group))
                .monospacedDigit()
                .foregroundStyle(mark == .none ? WindowColor.tertiary : WindowColor.secondary)
        }
        .foregroundStyle(mark == .none ? WindowColor.tertiary : WindowColor.text)
        .padding(.horizontal, 12)
        .padding(.vertical, 9)
    }

    private func fileRow(_ entry: FileChoicePlan.Entry, indent: CGFloat) -> some View {
        let marked = plan.selected.contains(entry.index)
        return HStack(spacing: 10) {
            WindowCheckbox(label: "Marcar \(entry.name)", checked: marked) {
                plan.toggle(file: entry.index)
            }
            Text(entry.name)
                .lineLimit(1)
                .truncationMode(.middle)
                .frame(maxWidth: .infinity, alignment: .leading)
            Text(Formatters.bytes(entry.length))
                .monospacedDigit()
                .foregroundStyle(marked ? WindowColor.secondary : WindowColor.tertiary)
        }
        .foregroundStyle(marked ? WindowColor.text : WindowColor.tertiary)
        .padding(.leading, indent)
        .padding(.trailing, 12)
        .padding(.vertical, 6)
        .contentShape(Rectangle())
        .onTapGesture { plan.toggle(file: entry.index) }
    }

    private var destination: some View {
        VStack(alignment: .leading, spacing: 6) {
            HStack(spacing: 10) {
                Text("Salvar em")
                    .foregroundStyle(WindowColor.secondary)
                    .frame(width: 72, alignment: .leading)
                FolderButton(path: savePath) {
                    if let url = FolderDisplay.choose(startingAt: savePath) {
                        savePath = url.path
                    }
                }
            }
            if store.settings?.useIncompletePath == true {
                HStack(spacing: 4) {
                    Text("Baixa em Incompletos e passa para \(FolderDisplay.name(savePath)) ao terminar.")
                        .foregroundStyle(WindowColor.tertiary)
                    Button("Ajustes") { openSettings() }
                        .buttonStyle(.plain)
                        .foregroundStyle(WindowColor.receive)
                }
                .font(.system(size: 12))
                .padding(.leading, 82)
            }
        }
    }

    private var footer: some View {
        HStack(spacing: 10) {
            Group {
                if let free = FolderDisplay.freeBytes(near: savePath) {
                    Text("\(Formatters.bytes(plan.selectedBytes)) de \(Formatters.bytes(free)) livres")
                } else {
                    Text(verbatim: "")
                }
            }
            .font(.system(size: 12))
            .monospacedDigit()
            .foregroundStyle(WindowColor.tertiary)
            .frame(maxWidth: .infinity, alignment: .leading)

            Button("Cancelar") { dismiss() }
                .buttonStyle(WindowButtonStyle.secondary(height: 32, horizontalPadding: 14))
                .keyboardShortcut(.cancelAction)
            Button("Baixar") { save() }
                .buttonStyle(WindowButtonStyle.primary(height: 32, horizontalPadding: 18))
                .keyboardShortcut(.defaultAction)
                .disabled(plan.selected.isEmpty || isSaving)
        }
    }

    private func save() {
        guard !isSaving else { return }
        isSaving = true
        let selection = plan.selected
        let destination = savePath
        let sequential = inOrder
        let order = plan.displayOrder
        Task {
            let saved = await store.chooseFiles(
                torrent, selected: selection, savePath: destination, sequential: sequential, order: order
            )
            isSaving = false
            if saved { dismiss() }
        }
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
            Text("Adicionar Magnet Link")
                .font(.system(size: 21, weight: .bold, design: .rounded))

            VStack(alignment: .leading, spacing: 6) {
                Text("Link Magnet")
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
                Button("Cancelar") { dismiss() }
                    .buttonStyle(WindowButtonStyle.secondary(height: 32, horizontalPadding: 14))
                    .keyboardShortcut(.cancelAction)
                Button("Adicionar") {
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
        .background(WindowColor.sidebar)
        .foregroundStyle(WindowColor.text)
        .preferredColorScheme(.dark)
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
