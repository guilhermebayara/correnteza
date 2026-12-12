import AppKit
import SwiftUI

/// Janelas de escolha (especificação Horizonte): cada torrent que entra esperando a escolha
/// ganha uma janela própria, aberta na hora em que é adicionado. Uma por torrent; fecha sozinha
/// quando ele sai da lista ou deixa de esperar.
@MainActor
final class ChooserWindows: NSObject, NSWindowDelegate {
    static let shared = ChooserWindows()

    private var windows: [String: NSWindow] = [:]

    func open(torrentID: String, store: TorrentStore) {
        NSApp.activate(ignoringOtherApps: true)
        if let existing = windows[torrentID] {
            existing.makeKeyAndOrderFront(nil)
            return
        }
        let view = ChooseFilesView(torrentID: torrentID) { [weak self] in
            self?.close(torrentID: torrentID)
        }
        .environment(store)
        let controller = NSHostingController(rootView: view)
        controller.sizingOptions = [.preferredContentSize]
        let window = NSWindow(contentViewController: controller)
        window.styleMask = [.titled, .closable, .fullSizeContentView]
        window.titlebarAppearsTransparent = true
        window.titleVisibility = .hidden
        window.title = tr("Novo torrent", "New torrent")
        window.backgroundColor = WindowColor.contentNS
        window.isMovableByWindowBackground = true
        window.isReleasedWhenClosed = false
        window.identifier = NSUserInterfaceItemIdentifier("chooser-\(torrentID)")
        window.delegate = self
        windows[torrentID] = window
        window.center()
        window.makeKeyAndOrderFront(nil)
    }

    /// Fecha depois da atualização em curso: o pedido pode vir de dentro de um onChange.
    func close(torrentID: String) {
        guard let window = windows[torrentID] else { return }
        DispatchQueue.main.async { window.close() }
    }

    var openTorrentIDs: [String] { Array(windows.keys) }

    func windowWillClose(_ notification: Notification) {
        guard let window = notification.object as? NSWindow else { return }
        windows = windows.filter { $0.value !== window }
    }
}

/// Conteúdo da janela de escolha. Sem metadados (magnet recém-colado), mostra "buscando
/// informações" com Baixar tudo; quando a lista chega, troca para os arquivos com um esmaecer.
struct ChooseFilesView: View {
    @Environment(TorrentStore.self) private var store
    @Environment(\.openSettings) private var openSettings
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    let torrentID: String
    let onClose: () -> Void

    @State private var plan: FileChoicePlan?
    @State private var isSaving = false
    @State private var savePath: String?
    @State private var inOrder: Bool?

    static let width: CGFloat = 580
    static let maxListHeight: CGFloat = 420

    private var torrent: Torrent? { store.torrents.first { $0.id == torrentID } }

    /// Ainda esperando a escolha, com ou sem a lista de arquivos.
    private static func isWaiting(_ torrent: Torrent) -> Bool {
        torrent.awaitingSelection == true && torrent.status != .error
    }

    var body: some View {
        Group {
            if let torrent {
                content(torrent)
            } else {
                Color.clear.frame(width: Self.width, height: 1)
            }
        }
        .frame(width: Self.width)
        .ignoresSafeArea(.container, edges: .top)
        .background(WindowColor.content)
        .foregroundStyle(WindowColor.text)
        .onChange(of: store.torrents, initial: true) { _, current in
            guard let live = current.first(where: { $0.id == torrentID }), Self.isWaiting(live) else {
                if !isSaving { onClose() }
                return
            }
            if plan == nil, live.hasMetadata, !live.files.isEmpty {
                withAnimation(Motion.unlessReduced(.easeInOut(duration: 0.25), reduceMotion)) {
                    plan = FileChoicePlan(files: live.files)
                }
            }
            if savePath == nil { savePath = live.savePath }
            if inOrder == nil { inOrder = live.sequential ?? false }
        }
    }

    @ViewBuilder
    private func content(_ torrent: Torrent) -> some View {
        let destination = savePath ?? torrent.savePath
        VStack(alignment: .leading, spacing: 0) {
            header(torrent)

            if let plan {
                fileArea(plan)
                    .transition(.opacity)
            } else {
                fetching(torrent)
                    .transition(.opacity)
            }

            VStack(alignment: .leading, spacing: 14) {
                destinationRow(destination)
                footer(torrent, destination: destination)
            }
            .font(.system(size: 13))
            .padding(.horizontal, 24)
            .padding(.top, 16)
            .padding(.bottom, 20)
        }
    }

    private func header(_ torrent: Torrent) -> some View {
        HStack(alignment: .top, spacing: 12) {
            TorrentGlyphView(torrent: torrent, size: 28, cut: WindowColor.content)
                .padding(.top, 2)
            VStack(alignment: .leading, spacing: 3) {
                if let label = store.sources[torrent.id]?.label {
                    Text(label)
                        .font(.system(size: 12))
                        .foregroundStyle(WindowColor.secondary)
                }
                Text(torrent.name.isEmpty ? tr("Novo torrent", "New torrent") : torrent.name)
                    .font(.system(size: 17, weight: .semibold))
                    .lineLimit(2)
                Group {
                    if let plan {
                        Text("\(FileChoicePlan.countText(plan.totalCount)) · \(Formatters.bytes(plan.totalBytes))")
                    } else {
                        Text(tr("buscando informações · vai baixar tudo", "fetching info · will download everything"))
                    }
                }
                .font(.system(size: 12))
                .monospacedDigit()
                .foregroundStyle(WindowColor.secondary)
            }
            Spacer(minLength: 0)
        }
        .padding(.horizontal, 24)
        .padding(.top, 40)
        .padding(.bottom, 14)
    }

    private func fetching(_ torrent: Torrent) -> some View {
        HStack(spacing: 10) {
            ProgressView().controlSize(.small)
            Text(tr(
                "Assim que a lista de arquivos chegar, ela aparece aqui. Baixar tudo começa sem esperar.",
                "The file list will show up here as soon as it arrives. Download all starts without waiting."
            ))
            .font(.system(size: 12))
            .foregroundStyle(WindowColor.secondary)
            .fixedSize(horizontal: false, vertical: true)
        }
        .padding(14)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(WindowColor.group, in: RoundedRectangle(cornerRadius: 10))
        .overlay { RoundedRectangle(cornerRadius: 10).strokeBorder(WindowColor.divider) }
        .padding(.horizontal, 20)
    }

    private func fileArea(_ plan: FileChoicePlan) -> some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack(spacing: 12) {
                if !plan.groups.isEmpty {
                    Text(tr("Marque o grupo inteiro ou abra para escolher um por um.",
                            "Tick a whole group, or open it to pick one by one."))
                        .foregroundStyle(WindowColor.secondary)
                        .lineLimit(1)
                }
                Spacer(minLength: 0)
                Button(tr("Marcar tudo", "Select all")) { self.plan?.markAll() }
                    .buttonStyle(.plain)
                    .foregroundStyle(WindowColor.receive)
                Button(tr("Nada", "None")) { self.plan?.markNone() }
                    .buttonStyle(.plain)
                    .foregroundStyle(WindowColor.receive)
            }
            .font(.system(size: 12))
            .padding(.horizontal, 24)
            .padding(.bottom, 8)

            fileList(plan)
                .padding(.horizontal, 20)

            (Text(tr("Vai baixar ", "Will download ")) + Text(plan.willDownloadText).foregroundColor(WindowColor.receive).fontWeight(.semibold) + Text("."))
                .font(.system(size: 13))
                .monospacedDigit()
                .foregroundStyle(WindowColor.secondary)
                .padding(.horizontal, 24)
                .padding(.top, 10)

            HStack(alignment: .top, spacing: 10) {
                WindowCheckbox(label: tr("Baixar em ordem", "Download in order"), checked: inOrder == true) {
                    inOrder = !(inOrder ?? false)
                }
                VStack(alignment: .leading, spacing: 2) {
                    Text(tr("Baixar em ordem", "Download in order"))
                        .font(.system(size: 13))
                    Text(tr(
                        "Os arquivos chegam um depois do outro, na ordem da lista, para começar a usar antes do resto.",
                        "Files arrive one after another, in list order, so you can start using them before the rest."
                    ))
                    .font(.system(size: 12))
                    .foregroundStyle(WindowColor.tertiary)
                }
                .contentShape(Rectangle())
                .onTapGesture { inOrder = !(inOrder ?? false) }
            }
            .padding(.horizontal, 24)
            .padding(.top, 14)
        }
    }

    private func fileList(_ plan: FileChoicePlan) -> some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 0) {
                ForEach(plan.loose) { entry in
                    fileRow(entry, plan: plan, indent: 12)
                }
                ForEach(Array(plan.groups.enumerated()), id: \.element.id) { position, group in
                    if position > 0 || !plan.loose.isEmpty {
                        WindowDivider()
                    }
                    groupRow(group, plan: plan)
                    if !plan.collapsed.contains(group.name) {
                        ForEach(group.entries) { entry in
                            fileRow(entry, plan: plan, indent: 40)
                        }
                    }
                }
            }
            .padding(.vertical, 2)
        }
        .frame(maxHeight: Self.maxListHeight)
        .fixedSize(horizontal: false, vertical: true)
        .font(.system(size: 13))
        .background(WindowColor.group, in: RoundedRectangle(cornerRadius: 10))
        .overlay { RoundedRectangle(cornerRadius: 10).strokeBorder(WindowColor.divider) }
    }

    private func groupRow(_ group: FileChoicePlan.Group, plan: FileChoicePlan) -> some View {
        let mark = plan.mark(group)
        let collapsed = plan.collapsed.contains(group.name)
        return HStack(spacing: 8) {
            Button {
                self.plan?.toggleCollapsed(group)
            } label: {
                Image(systemName: collapsed ? "chevron.right" : "chevron.down")
                    .font(.system(size: 9, weight: .semibold))
                    .foregroundStyle(WindowColor.tertiary)
                    .frame(width: 16, height: 16)
                    .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .accessibilityLabel(collapsed ? tr("Abrir \(group.name)", "Open \(group.name)") : tr("Recolher \(group.name)", "Collapse \(group.name)"))
            WindowCheckbox(label: tr("Marcar \(group.name)", "Select \(group.name)"), checked: mark == .all, mixed: mark == .some) {
                self.plan?.toggle(group)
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
        .frame(height: 40)
    }

    private func fileRow(_ entry: FileChoicePlan.Entry, plan: FileChoicePlan, indent: CGFloat) -> some View {
        let marked = plan.selected.contains(entry.index)
        return HStack(spacing: 10) {
            WindowCheckbox(label: tr("Marcar \(entry.name)", "Select \(entry.name)"), checked: marked) {
                self.plan?.toggle(file: entry.index)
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
        .frame(height: 32)
        .contentShape(Rectangle())
        .onTapGesture { self.plan?.toggle(file: entry.index) }
    }

    private func destinationRow(_ path: String) -> some View {
        VStack(alignment: .leading, spacing: 6) {
            HStack(spacing: 10) {
                Text(tr("Salvar em", "Save to"))
                    .foregroundStyle(WindowColor.secondary)
                    .frame(width: 72, alignment: .leading)
                FolderButton(path: path) {
                    if let url = FolderDisplay.choose(startingAt: path) {
                        savePath = url.path
                    }
                }
            }
            if store.settings?.useIncompletePath == true {
                HStack(spacing: 4) {
                    Text(tr("Baixa em Incompletos e passa para \(FolderDisplay.name(path)) ao terminar.",
                            "Downloads to Incomplete and moves to \(FolderDisplay.name(path)) when done."))
                        .foregroundStyle(WindowColor.tertiary)
                    Button(tr("Ajustes", "Settings")) { openSettings() }
                        .buttonStyle(.plain)
                        .foregroundStyle(WindowColor.receive)
                }
                .font(.system(size: 12))
                .padding(.leading, 82)
            }
        }
    }

    private func footer(_ torrent: Torrent, destination: String) -> some View {
        HStack(spacing: 10) {
            Group {
                if let plan, let free = FolderDisplay.freeBytes(near: destination) {
                    Text(tr("\(Formatters.bytes(plan.selectedBytes)) de \(Formatters.bytes(free)) livres",
                            "\(Formatters.bytes(plan.selectedBytes)) of \(Formatters.bytes(free)) free"))
                } else if let free = FolderDisplay.freeBytes(near: destination) {
                    Text(tr("\(Formatters.bytes(free)) livres", "\(Formatters.bytes(free)) free"))
                } else {
                    Text(verbatim: "")
                }
            }
            .font(.system(size: 12))
            .monospacedDigit()
            .foregroundStyle(WindowColor.tertiary)
            .frame(maxWidth: .infinity, alignment: .leading)

            Button(tr("Cancelar", "Cancel")) { onClose() }
                .buttonStyle(WindowButtonStyle.secondary(height: 30, horizontalPadding: 14))
                .keyboardShortcut(.cancelAction)
            if let plan {
                Button(tr("Baixar", "Download")) { save(torrent, plan: plan, destination: destination) }
                    .buttonStyle(WindowButtonStyle.primary(height: 30, horizontalPadding: 18))
                    .keyboardShortcut(.defaultAction)
                    .disabled(plan.selected.isEmpty || isSaving)
            } else {
                Button(tr("Baixar tudo", "Download all")) { downloadAll(torrent, destination: destination) }
                    .buttonStyle(WindowButtonStyle.primary(height: 30, horizontalPadding: 18))
                    .keyboardShortcut(.defaultAction)
                    .disabled(isSaving)
            }
        }
    }

    private func save(_ torrent: Torrent, plan: FileChoicePlan, destination: String) {
        guard !isSaving else { return }
        isSaving = true
        let sequential = inOrder ?? false
        Task {
            let saved = await store.chooseFiles(
                torrent, selected: plan.selected, savePath: destination,
                sequential: sequential, order: plan.displayOrder
            )
            isSaving = false
            if saved { onClose() }
        }
    }

    private func downloadAll(_ torrent: Torrent, destination: String) {
        guard !isSaving else { return }
        isSaving = true
        Task {
            let saved = await store.downloadAll(torrent, savePath: destination)
            isSaving = false
            if saved { onClose() }
        }
    }
}
