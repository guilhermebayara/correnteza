import SwiftUI

struct TransferSummaryView: View {
    @Environment(TorrentStore.self) private var store
    @State private var showsSpeedPanel = false
    let compact: Bool

    var body: some View {
        Group {
            if store.torrents.isEmpty {
                VStack(alignment: .leading, spacing: 6) {
                    lifetimeSentence.font(.system(size: 18, weight: .semibold))
                    Text("Nada transferindo agora.")
                        .font(.system(size: 12))
                        .foregroundStyle(WindowColor.secondary)
                }
                .frame(maxWidth: .infinity, alignment: .leading)
            } else if compact {
                VStack(alignment: .leading, spacing: 8) {
                    speeds
                    SpeedChart(bands: store.chartBands, compact: true).equatable()
                    Text("Recebeu \(Formatters.bytes(store.lifetimeReceivedBytes)), devolveu \(Formatters.bytes(store.lifetimeSentBytes))")
                        .font(.system(size: 12))
                        .foregroundStyle(WindowColor.secondary)
                        .monospacedDigit()
                }
            } else {
                VStack(spacing: 0) {
                    HStack(spacing: 8) {
                        lifetimeSentence
                            .font(.system(size: 20, weight: .semibold))
                            .fixedSize(horizontal: false, vertical: true)
                        Spacer(minLength: 3)
                        speeds
                    }
                    SpeedChart(bands: store.chartBands, compact: false).equatable()
                }
            }
        }
        .padding(.horizontal, compact ? 16 : 24)
        .padding(.top, compact ? 14 : 22)
        .padding(.bottom, compact ? 14 : 18)
    }

    private var lifetimeSentence: Text {
        let received = Text(Formatters.bytes(store.lifetimeReceivedBytes))
            .foregroundColor(WindowColor.receive).monospacedDigit()
        let sent = Text(Formatters.bytes(store.lifetimeSentBytes))
            .foregroundColor(WindowColor.send).monospacedDigit()
        return Text("Você recebeu \(received) e já devolveu \(sent).")
    }

    private var speeds: some View {
        Button {
            showsSpeedPanel.toggle()
        } label: {
            Group {
                if compact {
                    HStack(spacing: 14) {
                        Text("↓ \(Formatters.speed(store.totalDownloadSpeed))").foregroundStyle(WindowColor.receive)
                        Text("↑ \(Formatters.speed(store.totalUploadSpeed))").foregroundStyle(WindowColor.send)
                    }
                    .font(.system(size: 18, weight: .semibold))
                    .monospacedDigit()
                } else {
                    HStack(spacing: 12) {
                        speed(label: "Recebendo", value: store.totalDownloadSpeed, color: WindowColor.receive)
                        speed(label: "Devolvendo", value: store.totalUploadSpeed, color: WindowColor.send)
                        Image(systemName: "chevron.down")
                            .font(.system(size: 9, weight: .semibold))
                            .foregroundStyle(WindowColor.tertiary)
                    }
                    .padding(7)
                }
            }
            .fixedSize()
            .background(showsSpeedPanel ? WindowColor.rgb(0x1b1f27) : .clear, in: RoundedRectangle(cornerRadius: 7))
            .overlay {
                if showsSpeedPanel { RoundedRectangle(cornerRadius: 7).strokeBorder(WindowColor.rgb(0x3a4f78)) }
            }
        }
        .buttonStyle(.plain)
        .help("Limites de velocidade")
        .popover(isPresented: $showsSpeedPanel,
                 attachmentAnchor: .point(UnitPoint(x: compact ? 0.64 : 0.4, y: 1)),
                 arrowEdge: .bottom) {
            SpeedPanel()
        }
    }

    private func speed(label: String, value: Int64, color: Color) -> some View {
        VStack(alignment: .leading, spacing: 3) {
            Text(label)
                .font(.system(size: 11))
                .foregroundStyle(WindowColor.secondary)
            Text(Formatters.speed(value))
                .font(.system(size: 22, weight: .semibold))
                .monospacedDigit()
                .foregroundStyle(color)
        }
    }
}

private struct SpeedChart: View, Equatable {
    let bands: [SpeedHistory.Band?]
    let compact: Bool

    var body: some View {
        let top: CGFloat = compact ? 14 : 30
        let bottom: CGFloat = compact ? 21 : 43
        let gap: CGFloat = compact ? 2 : 3
        Canvas { context, size in
            let baseline = (size.height - top - bottom - 1) / 2 + top
            let step = size.width / CGFloat(bands.count)
            let width = max(1, step - gap)
            let downloadScale = max(64_000, bands.lazy.compactMap { $0?.downloadSpeed }.max() ?? 0)
            let uploadScale = max(64_000, bands.lazy.compactMap { $0?.uploadSpeed }.max() ?? 0)
            context.fill(Path(CGRect(x: 0, y: baseline, width: size.width, height: 1)),
                         with: .color(WindowColor.baseline))
            for (index, band) in bands.enumerated() {
                guard let band else { continue }
                let x = CGFloat(index) * step
                let opacity = 0.35 + 0.65 * Double(index) / Double(bands.count - 1)
                let upload = top * max(0, band.uploadSpeed) / uploadScale
                let download = bottom * max(0, band.downloadSpeed) / downloadScale
                if upload > 0 {
                    let rect = CGRect(x: x, y: baseline - upload, width: width, height: upload)
                    let radius = min(2, upload, width / 2)
                    let path = UnevenRoundedRectangle(topLeadingRadius: radius, topTrailingRadius: radius).path(in: rect)
                    context.fill(path, with: .color(WindowColor.send.opacity(opacity)))
                }
                if download > 0 {
                    let rect = CGRect(x: x, y: baseline + 1, width: width, height: download)
                    let radius = min(2, download, width / 2)
                    let path = UnevenRoundedRectangle(bottomLeadingRadius: radius, bottomTrailingRadius: radius).path(in: rect)
                    context.fill(path, with: .color(WindowColor.receive.opacity(opacity)))
                }
            }
        }
        .frame(height: compact ? 40 : 80)
        .accessibilityLabel("Histórico de velocidade dos últimos 10 minutos")
    }
}
