import SwiftUI

struct TransferSummaryView: View {
    @Environment(TorrentStore.self) private var store
    @Environment(\.displayScale) private var displayScale
    @State private var showsSpeedPanel = false
    let compact: Bool

    var body: some View {
        Group {
            if store.counts[.all, default: 0] == 0 {
                VStack(alignment: .leading, spacing: 6) {
                    lifetimeSentence.font(.system(size: 18, weight: .semibold, design: .rounded))
                    Text("Nada transferindo agora.")
                        .font(.system(size: 12))
                        .foregroundStyle(WindowColor.secondary)
                }
                .frame(maxWidth: .infinity, alignment: .leading)
            } else if compact {
                VStack(alignment: .leading, spacing: 8) {
                    speeds
                    chart
                    Text("Recebeu \(Formatters.bytes(store.lifetimeReceivedBytes)), devolveu \(Formatters.bytes(store.lifetimeSentBytes))")
                        .font(.system(size: 12))
                        .foregroundStyle(WindowColor.secondary)
                        .monospacedDigit()
                }
            } else {
                VStack(spacing: 0) {
                    HStack(spacing: 8) {
                        lifetimeSentence
                            .font(.system(size: 20, weight: .semibold, design: .rounded))
                            .fixedSize(horizontal: false, vertical: true)
                        Spacer(minLength: 3)
                        speeds
                    }
                    chart
                }
            }
        }
        .padding(.horizontal, compact ? 16 : 24)
        .padding(.top, compact ? 14 : 22)
        .padding(.bottom, compact ? 14 : 18)
    }

    private var chart: some View {
        let heights = SpeedChartHeights(bands: store.chartBands, compact: compact, displayScale: displayScale)
        return SpeedChart(heights: heights, compact: compact).equatable()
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
                    .font(.system(size: 18, weight: .semibold, design: .rounded))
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
                .font(.system(size: 22, weight: .semibold, design: .rounded))
                .monospacedDigit()
                .foregroundStyle(color)
        }
    }
}

private struct SpeedChartHeights: Equatable {
    let upload: [CGFloat]
    let download: [CGFloat]

    static func aboveBaseline(compact: Bool) -> CGFloat { compact ? 14 : 30 }
    static func belowBaseline(compact: Bool) -> CGFloat { compact ? 21 : 43 }

    init(bands: [SpeedHistory.Band?], compact: Bool, displayScale: CGFloat) {
        let uploadScale = max(64_000, bands.lazy.compactMap { $0?.uploadSpeed }.max() ?? 0)
        let downloadScale = max(64_000, bands.lazy.compactMap { $0?.downloadSpeed }.max() ?? 0)
        let above = Self.aboveBaseline(compact: compact)
        let below = Self.belowBaseline(compact: compact)

        // A média continua a considerar toda amostra. O Canvas só recebe
        // mudanças nas alturas que aparecem em pixels no monitor.
        upload = bands.map { band in
            (above * max(0, band?.uploadSpeed ?? 0) / uploadScale * displayScale).rounded() / displayScale
        }
        download = bands.map { band in
            (below * max(0, band?.downloadSpeed ?? 0) / downloadScale * displayScale).rounded() / displayScale
        }
    }
}

private struct SpeedChart: View, Equatable {
    let heights: SpeedChartHeights
    let compact: Bool

    var body: some View {
        let top = SpeedChartHeights.aboveBaseline(compact: compact)
        let bottom = SpeedChartHeights.belowBaseline(compact: compact)
        let gap: CGFloat = compact ? 2 : 3
        Canvas(opaque: true) { context, size in
            let baseline = (size.height - top - bottom - 1) / 2 + top
            let step = size.width / CGFloat(heights.download.count)
            let width = max(1, step - gap)
            context.fill(Path(CGRect(origin: .zero, size: size)), with: .color(WindowColor.content))
            context.fill(Path(CGRect(x: 0, y: baseline, width: size.width, height: 1)),
                         with: .color(WindowColor.waterline))
            for index in heights.download.indices {
                let upload = heights.upload[index]
                let download = heights.download[index]
                guard upload > 0 || download > 0 else { continue }
                let x = CGFloat(index) * step
                let opacity = 0.35 + 0.65 * Double(index) / Double(heights.download.count - 1)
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
