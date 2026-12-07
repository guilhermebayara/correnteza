import SwiftUI

struct TransferSummaryView: View {
    @Environment(TorrentStore.self) private var store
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
                    WaterlineChartSection(compact: true)
                    Text("Recebeu \(Formatters.bytes(store.lifetimeReceivedBytes)), devolveu \(Formatters.bytes(store.lifetimeSentBytes))")
                        .font(.system(size: 12))
                        .foregroundStyle(WindowColor.secondary)
                        .monospacedDigit()
                }
            } else {
                VStack(spacing: 14) {
                    HStack(spacing: 12) {
                        lifetimeSentence
                            .font(.system(size: 20, weight: .semibold, design: .rounded))
                            .fixedSize(horizontal: false, vertical: true)
                        Spacer(minLength: 8)
                        speeds
                    }
                    VStack(spacing: 5) {
                        WaterlineChartSection(compact: false)
                        HStack {
                            Text("10 min")
                            Spacer()
                            Text("agora")
                        }
                        .font(.system(size: 11))
                        .monospacedDigit()
                        .foregroundStyle(WindowColor.tertiary)
                    }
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
            HStack(spacing: compact ? 12 : 16) {
                Text("↓ \(Formatters.speed(store.totalDownloadSpeed))")
                    .foregroundStyle(WindowColor.receive)
                Text("↑ \(Formatters.speed(store.totalUploadSpeed))")
                    .foregroundStyle(WindowColor.send)
                Image(systemName: "chevron.down")
                    .font(.system(size: 9, weight: .semibold))
                    .foregroundStyle(WindowColor.tertiary)
            }
            .font(.system(size: compact ? 18 : 20, weight: .heavy, design: .rounded))
            .monospacedDigit()
            .fixedSize()
            .padding(.horizontal, compact ? 4 : 8)
            .padding(.vertical, compact ? 2 : 5)
            .background(showsSpeedPanel ? WindowColor.activeFilter : .clear, in: RoundedRectangle(cornerRadius: 8))
            .overlay {
                if showsSpeedPanel {
                    RoundedRectangle(cornerRadius: 8).strokeBorder(WindowColor.check.opacity(0.6))
                }
            }
        }
        .buttonStyle(.plain)
        .help("Limites de velocidade")
        .popover(
            isPresented: $showsSpeedPanel,
            attachmentAnchor: .point(UnitPoint(x: compact ? 0.64 : 0.5, y: 1)),
            arrowEdge: .bottom
        ) {
            SpeedPanel()
        }
    }
}

private struct WaterlineChartSection: View {
    @Environment(TorrentStore.self) private var store
    let compact: Bool

    var body: some View {
        let curve = WaterlineCurve(bands: store.chartBands)
        WaterlineChart(curve: curve, compact: compact).equatable()
    }
}

struct WaterlineChart: View, Equatable {
    let curve: WaterlineCurve
    let compact: Bool

    private var above: CGFloat { compact ? 13 : 22 }
    private var below: CGFloat { compact ? 22 : 37 }
    private var totalHeight: CGFloat { above + 1 + below }

    var body: some View {
        let uploadGradient = LinearGradient(
            colors: [WindowColor.send.opacity(0.2), WindowColor.send.opacity(0.9)],
            startPoint: .leading,
            endPoint: .trailing
        )
        let downloadGradient = LinearGradient(
            colors: [WindowColor.receive.opacity(0.2), WindowColor.receive.opacity(0.9)],
            startPoint: .leading,
            endPoint: .trailing
        )

        ZStack(alignment: .topLeading) {
            WaterlineAreaShape(
                curve: curve,
                values: curve.uploadNormalized,
                baseline: above,
                amplitude: above,
                upward: true
            )
            .fill(uploadGradient)

            WaterlineAreaShape(
                curve: curve,
                values: curve.downloadNormalized,
                baseline: above + 1,
                amplitude: below,
                upward: false
            )
            .fill(downloadGradient)

            Rectangle()
                .fill(WindowColor.waterline)
                .frame(height: 1)
                .offset(y: above)

            HStack {
                Spacer(minLength: 0)
                Circle()
                    .fill(WindowColor.text)
                    .frame(width: 3, height: 3)
            }
            .offset(y: above - 1)
        }
        .frame(height: totalHeight)
        .accessibilityLabel("Histórico de velocidade dos últimos 10 minutos")
    }
}

struct WaterlineAreaShape: Shape {
    let curve: WaterlineCurve
    let values: [Double]
    let baseline: CGFloat
    let amplitude: CGFloat
    let upward: Bool

    func path(in rect: CGRect) -> Path {
        guard rect.width > 0, !values.isEmpty, values.contains(where: { $0 > 0 }) else {
            return Path()
        }

        let pts = curve.points(
            values: values,
            width: rect.width,
            baseline: baseline,
            amplitude: amplitude,
            upward: upward
        )
        guard let first = pts.first, let last = pts.last else { return Path() }

        let tangents = WaterlineCurve.monotoneTangents(for: pts)
        var path = Path()
        path.move(to: CGPoint(x: first.x, y: baseline))
        path.addLine(to: first)

        for index in 0..<(pts.count - 1) {
            let p0 = pts[index]
            let p1 = pts[index + 1]
            let dx = p1.x - p0.x
            let c1 = CGPoint(x: p0.x + dx / 3, y: p0.y + tangents[index] * dx / 3)
            let c2 = CGPoint(x: p1.x - dx / 3, y: p1.y - tangents[index + 1] * dx / 3)
            path.addCurve(to: p1, control1: c1, control2: c2)
        }

        path.addLine(to: CGPoint(x: last.x, y: baseline))
        path.closeSubpath()
        return path
    }
}
