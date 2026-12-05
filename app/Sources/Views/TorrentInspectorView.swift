import AppKit
import SwiftUI

struct TorrentInspectorView: View {
    @Environment(TorrentStore.self) private var store
    let torrent: Torrent?

    var body: some View {
        Group {
            if let torrent {
                ScrollView {
                    VStack(alignment: .leading, spacing: 16) {
                        headerSection(torrent)
                        Divider()
                        detailsSection(torrent)
                        Divider()
                        filesSection(torrent)
                    }
                    .padding(14)
                }
            } else {
                ContentUnavailableView(
                    "Nenhum torrent selecionado",
                    systemImage: "info.circle",
                    description: Text("Selecione um torrent na lista para inspecionar detalhes e escolher quais arquivos baixar.")
                )
            }
        }
        .frame(minWidth: 280, idealWidth: 320, maxWidth: 420)
    }

    private func headerSection(_ torrent: Torrent) -> some View {
        VStack(alignment: .leading, spacing: 6) {
            Text(torrent.name)
                .font(.headline)
                .textSelection(.enabled)

            HStack(spacing: 8) {
                Text(torrent.status.displayLabel)
                    .font(.caption.weight(.medium))
                    .foregroundStyle(.secondary)
                Text("•")
                    .foregroundStyle(.tertiary)
                Text(String(format: "%.1f%%", torrent.progress * 100.0))
                    .font(.caption.monospacedDigit())
                    .foregroundStyle(.secondary)
            }

            ProgressView(value: torrent.progress, total: 1.0)
                .progressViewStyle(.linear)
        }
    }

    private func detailsSection(_ torrent: Torrent) -> some View {
        VStack(alignment: .leading, spacing: 8) {
            Text("Detalhes")
                .font(.subheadline.weight(.semibold))

            Grid(alignment: .leading, horizontalSpacing: 12, verticalSpacing: 6) {
                GridRow {
                    Text("Baixado")
                        .foregroundStyle(.secondary)
                    Text("\(Formatters.bytes(torrent.downloadedBytes)) / \(Formatters.bytes(torrent.totalBytes))")
                        .monospacedDigit()
                }
                GridRow {
                    Text("Velocidade")
                        .foregroundStyle(.secondary)
                    Text("↓ \(Formatters.speed(torrent.downloadSpeed))   ↑ \(Formatters.speed(torrent.uploadSpeed))")
                        .monospacedDigit()
                }
                GridRow {
                    Text("Peers")
                        .foregroundStyle(.secondary)
                    Text("\(torrent.activePeers) ativos (\(torrent.totalPeers) conhecidos)")
                        .monospacedDigit()
                }
                GridRow {
                    Text("ETA")
                        .foregroundStyle(.secondary)
                    Text(Formatters.eta(torrent.etaSeconds))
                        .monospacedDigit()
                }
                GridRow {
                    Text("Destino")
                        .foregroundStyle(.secondary)
                    HStack(spacing: 6) {
                        Text((torrent.savePath as NSString).abbreviatingWithTildeInPath)
                            .lineLimit(1)
                            .truncationMode(.middle)
                        Button {
                            revealInFinder(torrent)
                        } label: {
                            Image(systemName: "arrow.up.forward.app")
                        }
                        .buttonStyle(.borderless)
                        .help("Mostrar no Finder")
                    }
                }
                GridRow {
                    Text("InfoHash")
                        .foregroundStyle(.secondary)
                    Text(torrent.infoHash)
                        .font(.caption2.monospaced())
                        .lineLimit(1)
                        .truncationMode(.middle)
                        .textSelection(.enabled)
                }
            }
            .font(.caption)
        }
    }

    private func filesSection(_ torrent: Torrent) -> some View {
        VStack(alignment: .leading, spacing: 8) {
            HStack {
                Text("Arquivos (\(torrent.files.count))")
                    .font(.subheadline.weight(.semibold))
                Spacer()
            }

            if !torrent.hasMetadata {
                Text("Os arquivos aparecerão assim que os metadados do torrent forem obtidos.")
                    .font(.caption)
                    .foregroundStyle(.secondary)
            } else if torrent.files.isEmpty {
                Text("Nenhum arquivo listado.")
                    .font(.caption)
                    .foregroundStyle(.secondary)
            } else {
                LazyVStack(alignment: .leading, spacing: 8) {
                    ForEach(torrent.files) { file in
                        VStack(alignment: .leading, spacing: 4) {
                            HStack(alignment: .top, spacing: 8) {
                                Toggle(
                                    isOn: Binding(
                                        get: { file.selected },
                                        set: { newValue in
                                            Task {
                                                await store.setFileSelected(
                                                    torrent: torrent,
                                                    fileIndex: file.index,
                                                    selected: newValue
                                                )
                                            }
                                        }
                                    )
                                ) {
                                    Text(file.path)
                                        .font(.caption)
                                        .lineLimit(2)
                                        .truncationMode(.middle)
                                }
                                .toggleStyle(.checkbox)

                                Spacer()

                                Text(Formatters.bytes(file.length))
                                    .font(.caption2.monospacedDigit())
                                    .foregroundStyle(.secondary)
                            }

                            if file.selected {
                                HStack(spacing: 8) {
                                    ProgressView(value: file.progress, total: 1.0)
                                        .progressViewStyle(.linear)
                                    Text(String(format: "%.0f%%", file.progress * 100.0))
                                        .font(.caption2.monospacedDigit())
                                        .foregroundStyle(.secondary)
                                        .frame(width: 34, alignment: .trailing)
                                }
                            }
                        }
                        .padding(8)
                        .background(.quaternary.opacity(0.35), in: RoundedRectangle(cornerRadius: 6))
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
