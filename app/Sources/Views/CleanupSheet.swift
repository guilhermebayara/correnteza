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
        "Sai da lista: \(selectedCount) · Libera \(Formatters.bytes(freedBytes)) no disco"
    }

    var actions: [(torrent: Torrent, deleteFiles: Bool)] {
        entries.compactMap { entry in
            guard entry.included else { return nil }
            return (entry.torrent, entry.deleteFiles)
        }
    }
}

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
        VStack(alignment: .leading, spacing: 16) {
            VStack(alignment: .leading, spacing: 6) {
                Text("Faxina")
                    .font(.system(size: 21, weight: .bold, design: .rounded))
                    .foregroundStyle(WindowColor.text)
                Text("Estes já devolveram o que receberam. Para cada um, escolha se sai só da lista ou leva os arquivos junto.")
                    .font(.system(size: 13))
                    .foregroundStyle(WindowColor.secondary)
                    .fixedSize(horizontal: false, vertical: true)
            }

            ScrollView {
                VStack(spacing: 8) {
                    ForEach($plan.entries) { $entry in
                        CleanupRowCard(entry: $entry)
                    }
                }
            }
            .frame(maxHeight: 360)

            WindowDivider()

            HStack(spacing: 10) {
                Text(plan.footerSummary)
                    .font(.system(size: 13))
                    .monospacedDigit()
                    .foregroundStyle(WindowColor.secondary)
                    .lineLimit(1)
                Spacer(minLength: 8)
                Button("Cancelar") {
                    dismiss()
                }
                .buttonStyle(WindowButtonStyle.secondary())
                .keyboardShortcut(.cancelAction)
                .disabled(isApplying)

                Button("Fazer faxina") {
                    guard !isApplying, !plan.actions.isEmpty else { return }
                    isApplying = true
                    let actions = plan.actions
                    Task {
                        await onConfirm(actions)
                        isApplying = false
                        dismiss()
                    }
                }
                .buttonStyle(WindowButtonStyle.primary())
                .disabled(plan.selectedCount == 0 || isApplying)
                .keyboardShortcut(.defaultAction)
            }
        }
        .padding(24)
        .frame(width: 560)
        .background(WindowColor.content)
        .foregroundStyle(WindowColor.text)
        .preferredColorScheme(.dark)
        .interactiveDismissDisabled(isApplying)
    }
}

private struct CleanupRowCard: View {
    @Binding var entry: CleanupPlan.Entry

    private var subtitle: String {
        let base = "razão \(Formatters.ratio(entry.torrent.ratio ?? 1)) · \(Formatters.bytes(entry.torrent.totalBytes))"
        return entry.included ? base : "\(base) · fica semeando"
    }

    var body: some View {
        HStack(spacing: 12) {
            WindowCheckbox(label: "Incluir \(entry.torrent.name) na faxina", checked: entry.included) {
                entry.included.toggle()
            }

            VStack(alignment: .leading, spacing: 3) {
                Text(entry.torrent.name)
                    .font(.system(size: 14, weight: .medium))
                    .lineLimit(1)
                    .foregroundStyle(entry.included ? WindowColor.text : WindowColor.tertiary)
                Text(subtitle)
                    .font(.system(size: 12))
                    .monospacedDigit()
                    .lineLimit(1)
                    .foregroundStyle(entry.included ? WindowColor.secondary : WindowColor.tertiary)
            }
            .frame(maxWidth: .infinity, alignment: .leading)

            if entry.included {
                CleanupOptionSwitch(deleteFiles: $entry.deleteFiles)
            }
        }
        .padding(.horizontal, 14)
        .padding(.vertical, 12)
        .background(WindowColor.card, in: RoundedRectangle(cornerRadius: 10))
        .overlay {
            RoundedRectangle(cornerRadius: 10).strokeBorder(WindowColor.cardEdge, lineWidth: 1)
        }
        .opacity(entry.included ? 1 : 0.6)
    }
}

private struct CleanupOptionSwitch: View {
    @Binding var deleteFiles: Bool

    var body: some View {
        HStack(spacing: 2) {
            optionButton(title: "Só da lista", selected: !deleteFiles, destructive: false) {
                deleteFiles = false
            }
            optionButton(title: "Com os arquivos", selected: deleteFiles, destructive: true) {
                deleteFiles = true
            }
        }
        .padding(2)
        .background(WindowColor.field, in: Capsule())
        .overlay {
            Capsule().strokeBorder(WindowColor.fieldEdge, lineWidth: 1)
        }
    }

    private func optionButton(
        title: String,
        selected: Bool,
        destructive: Bool,
        action: @escaping () -> Void
    ) -> some View {
        let fill: Color = if selected {
            destructive ? WindowColor.delete : WindowColor.activeFilter
        } else {
            .clear
        }
        let border: Color = if selected && destructive {
            WindowColor.deleteEdge
        } else {
            .clear
        }
        let ink: Color = if selected {
            destructive ? WindowColor.deleteText : WindowColor.activeFilterText
        } else {
            WindowColor.tertiary
        }

        return Button(title, action: action)
            .buttonStyle(.plain)
            .font(.system(size: 12, weight: selected ? .medium : .regular))
            .foregroundStyle(ink)
            .padding(.horizontal, 10)
            .frame(height: 24)
            .background(fill, in: Capsule())
            .overlay {
                Capsule().strokeBorder(border, lineWidth: 1)
            }
            .contentShape(Capsule())
    }
}
