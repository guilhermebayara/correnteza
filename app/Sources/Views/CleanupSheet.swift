import SwiftUI

struct CleanupPlan: Equatable {
    struct Entry: Identifiable, Equatable {
        let torrent: Torrent
        var included: Bool = true
        var deleteFiles: Bool = false

        var id: String { torrent.id }
    }

    var entries: [Entry]

    init(torrents: [Torrent]) {
        self.entries = torrents.map { Entry(torrent: $0) }
    }

    var selectedCount: Int {
        entries.filter(\.included).count
    }

    var freedBytes: Int64 {
        entries.reduce(Int64(0)) { partial, entry in
            guard entry.included, entry.deleteFiles else { return partial }
            return partial + entry.torrent.diskBytes
        }
    }

    var footerSummary: String {
        tr("Sai da lista: \(selectedCount) · Libera \(Formatters.bytes(freedBytes)) no disco",
           "Leaving the list: \(selectedCount) · Frees \(Formatters.bytes(freedBytes)) on disk")
    }

    /// O que os marcados ocupam no disco, para o botão de apagar dizer quanto libera.
    var includedDiskBytes: Int64 {
        entries.reduce(Int64(0)) { $0 + ($1.included ? $1.torrent.diskBytes : 0) }
    }

    /// A Horizonte escolhe para todos de uma vez: um botão tira da lista, o outro apaga.
    mutating func setDeleteFiles(_ deleteFiles: Bool) {
        for index in entries.indices { entries[index].deleteFiles = deleteFiles }
    }

    var actions: [(torrent: Torrent, deleteFiles: Bool)] {
        entries.compactMap { entry in
            guard entry.included else { return nil }
            return (entry.torrent, entry.deleteFiles)
        }
    }
}

/// Faxina (especificação Horizonte): 520 de largura, linhas de 54 com a marca, o glifo e a
/// razão. Dois botões lado a lado decidem para todos os marcados, sem outra confirmação.
struct CleanupSheet: View {
    @Environment(\.dismiss) private var dismiss
    @State private var plan: CleanupPlan
    @State private var isApplying = false
    let onConfirm: ([(torrent: Torrent, deleteFiles: Bool)]) async -> Void

    init(torrents: [Torrent], onConfirm: @escaping ([(torrent: Torrent, deleteFiles: Bool)]) async -> Void) {
        _plan = State(initialValue: CleanupPlan(torrents: torrents))
        self.onConfirm = onConfirm
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            VStack(alignment: .leading, spacing: 6) {
                Text(tr("Faxina", "Tidy up"))
                    .font(.system(size: 17, weight: .semibold))
                Text(tr("Estes já devolveram o que receberam. Marque os que podem sair.",
                        "These have given back what they received. Tick the ones that can go."))
                    .font(.system(size: 13))
                    .foregroundStyle(WindowColor.secondary)
                    .fixedSize(horizontal: false, vertical: true)
            }

            ScrollView {
                VStack(spacing: 0) {
                    ForEach(Array($plan.entries.enumerated()), id: \.element.id) { index, $entry in
                        if index > 0 { WindowDivider() }
                        CleanupRow(entry: $entry)
                    }
                }
            }
            .frame(maxHeight: 54 * 6)
            .fixedSize(horizontal: false, vertical: true)
            .background(WindowColor.group, in: RoundedRectangle(cornerRadius: 10))
            .clipShape(RoundedRectangle(cornerRadius: 10))
            .overlay { RoundedRectangle(cornerRadius: 10).strokeBorder(WindowColor.divider) }

            Text(tr("Apagar com os arquivos manda tudo para a Lixeira.",
                    "Delete with files moves everything to the Bin."))
                .font(.system(size: 12))
                .foregroundStyle(WindowColor.tertiary)

            HStack(spacing: 10) {
                Button(tr("Cancelar", "Cancel")) { dismiss() }
                    .buttonStyle(WindowButtonStyle.secondary())
                    .keyboardShortcut(.cancelAction)
                    .disabled(isApplying)
                Spacer(minLength: 8)
                Button(tr("Apagar com os arquivos", "Delete with files")) { apply(deleteFiles: true) }
                    .buttonStyle(WindowButtonStyle.delete())
                    .disabled(plan.selectedCount == 0 || isApplying)
                    .help(tr("Libera \(Formatters.bytes(plan.includedDiskBytes)) no disco",
                             "Frees \(Formatters.bytes(plan.includedDiskBytes)) on disk"))
                Button(tr("Tirar da lista", "Remove from list")) { apply(deleteFiles: false) }
                    .buttonStyle(WindowButtonStyle.primary())
                    .disabled(plan.selectedCount == 0 || isApplying)
                    .keyboardShortcut(.defaultAction)
            }
        }
        .padding(22)
        .frame(width: 520)
        .background(WindowColor.content)
        .foregroundStyle(WindowColor.text)
        .interactiveDismissDisabled(isApplying)
    }

    private func apply(deleteFiles: Bool) {
        guard !isApplying, plan.selectedCount > 0 else { return }
        isApplying = true
        plan.setDeleteFiles(deleteFiles)
        let actions = plan.actions
        Task {
            await onConfirm(actions)
            isApplying = false
            dismiss()
        }
    }
}

private struct CleanupRow: View {
    @Binding var entry: CleanupPlan.Entry

    var body: some View {
        let torrent = entry.torrent
        HStack(spacing: 10) {
            WindowCheckbox(label: tr("Incluir \(torrent.name) na faxina", "Include \(torrent.name)"), checked: entry.included) {
                entry.included.toggle()
            }
            TorrentGlyphView(torrent: torrent)
            Text(Formatters.ratioShort(torrent.ratio ?? 0))
                .font(.system(size: 14, weight: .semibold))
                .monospacedDigit()
                .foregroundStyle(WindowColor.send)
                .frame(width: 44, alignment: .leading)
            VStack(alignment: .leading, spacing: 2) {
                Text(torrent.name)
                    .font(.system(size: 13, weight: .medium))
                    .lineLimit(1)
                    .truncationMode(.middle)
                Text(tr("\(Formatters.bytes(torrent.diskBytes)) no disco", "\(Formatters.bytes(torrent.diskBytes)) on disk"))
                    .font(.system(size: 12))
                    .monospacedDigit()
                    .foregroundStyle(WindowColor.secondary)
            }
            .frame(maxWidth: .infinity, alignment: .leading)
        }
        .padding(.horizontal, 12)
        .frame(height: 54)
        .opacity(entry.included ? 1 : 0.55)
        .contentShape(Rectangle())
        .onTapGesture { entry.included.toggle() }
        .accessibilityElement(children: .combine)
    }
}
