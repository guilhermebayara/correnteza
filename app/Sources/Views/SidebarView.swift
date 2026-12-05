import AppKit
import SwiftUI

struct SidebarView: View {
    @Environment(EngineManager.self) private var engineManager
    @Environment(TorrentStore.self) private var store

    var body: some View {
        @Bindable var bindableStore = store

        List(SidebarFilter.allCases, selection: $bindableStore.selectedFilter) { filter in
            HStack {
                Label(filter.rawValue, systemImage: filter.systemImage)
                Spacer()
                Text("\(store.count(for: filter))")
                    .font(.caption.monospacedDigit())
                    .foregroundStyle(.secondary)
                    .padding(.horizontal, 6)
                    .padding(.vertical, 2)
                    .background(.quaternary.opacity(0.6), in: Capsule())
            }
            .tag(filter)
        }
        .listStyle(.sidebar)
        .safeAreaInset(edge: .bottom) {
            VStack(alignment: .leading, spacing: 8) {
                Divider()
                HStack(spacing: 6) {
                    Circle()
                        .fill(statusColor)
                        .frame(width: 8, height: 8)
                    Text(engineManager.state.statusLabel)
                        .font(.caption)
                        .foregroundStyle(.secondary)
                        .lineLimit(1)
                    Spacer()
                    if case .failed = engineManager.state {
                        Button("Reiniciar") {
                            engineManager.restartNow()
                        }
                        .buttonStyle(.link)
                        .font(.caption)
                    }
                }

                HStack(spacing: 12) {
                    Label(Formatters.speed(store.totalDownloadSpeed), systemImage: "arrow.down")
                        .font(.caption.monospacedDigit())
                        .foregroundStyle(.secondary)
                    Label(Formatters.speed(store.totalUploadSpeed), systemImage: "arrow.up")
                        .font(.caption.monospacedDigit())
                        .foregroundStyle(.secondary)
                }

                if !store.defaultSavePath.isEmpty {
                    Button {
                        chooseDefaultFolder()
                    } label: {
                        HStack(spacing: 4) {
                            Image(systemName: "folder")
                            Text((store.defaultSavePath as NSString).abbreviatingWithTildeInPath)
                                .lineLimit(1)
                                .truncationMode(.middle)
                        }
                        .font(.caption2)
                        .foregroundStyle(.secondary)
                    }
                    .buttonStyle(.plain)
                    .help("Alterar pasta padrão de downloads")
                }
            }
            .padding(.horizontal, 12)
            .padding(.bottom, 10)
        }
    }

    private var statusColor: Color {
        switch engineManager.state {
        case .running: return .green
        case .starting, .restarting, .idle: return .orange
        case .failed, .stopped: return .red
        }
    }

    private func chooseDefaultFolder() {
        let panel = NSOpenPanel()
        panel.canChooseDirectories = true
        panel.canChooseFiles = false
        panel.canCreateDirectories = true
        panel.prompt = "Selecionar"
        panel.message = "Escolha a pasta padrão de destino para novos torrents"
        if !store.defaultSavePath.isEmpty {
            panel.directoryURL = URL(fileURLWithPath: store.defaultSavePath)
        }
        if panel.runModal() == .OK, let url = panel.url {
            Task {
                await store.setDefaultSavePath(url.path)
            }
        }
    }
}
