import SwiftUI

/// Faixa do topo da Horizonte: o resumo do que já passou e o gráfico espelhado dos últimos
/// 10 minutos, com a devolução para cima em nácar e o recebimento para baixo em cobalto.
struct TransferSummaryView: View {
    @Environment(TorrentStore.self) private var store
    let compact: Bool

    var body: some View {
        let empty = store.lifetimeReceivedBytes == 0 && store.lifetimeSentBytes == 0
            && store.counts[.all, default: 0] == 0
        VStack(alignment: .leading, spacing: 8) {
            if empty {
                Text(tr("Nada recebido nem devolvido ainda.", "Nothing received or given back yet."))
                    .font(.system(size: 15))
                    .foregroundStyle(WindowColor.secondary)
                    .lineLimit(1)
            } else {
                lifetimeSentence
                    .font(.system(size: 15))
                    .lineLimit(1)
                    .truncationMode(.tail)
            }
            FlowGraph(height: 80, gutter: compact ? 124 : 150, valueSize: 20, showsLimits: true)
        }
        .padding(.top, 12)
        .padding(.horizontal, 24)
        .padding(.bottom, 10)
    }

    private var lifetimeSentence: Text {
        let received = Text(Formatters.bytes(store.lifetimeReceivedBytes))
            .foregroundColor(WindowColor.receive).monospacedDigit()
        let sent = Text(Formatters.bytes(store.lifetimeSentBytes))
            .foregroundColor(WindowColor.send).monospacedDigit()
        if AppLanguage.current == .english {
            return Text("You’ve received \(received) and given back \(sent).")
        }
        return Text("Você recebeu \(received) e já devolveu \(sent).")
    }
}

/// Os números à esquerda, cada um na altura da sua metade, e o gráfico com o eixo de tempo.
/// Usado na janela (80 pt) e no painel da barra de menus (72 pt).
struct FlowGraph: View {
    @Environment(TorrentStore.self) private var store
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @State private var showsSpeedPanel = false
    let height: CGFloat
    let gutter: CGFloat
    let valueSize: CGFloat
    var showsLimits = false

    var body: some View {
        HStack(alignment: .top, spacing: 14) {
            numbers
                .frame(width: gutter, height: height, alignment: .leading)
            VStack(spacing: 3) {
                MirrorChartSection(height: height)
                HStack {
                    Text(tr("10 min atrás", "10 min ago"))
                    Spacer()
                    Text(tr("agora", "now"))
                }
                .font(.system(size: 11))
                .foregroundStyle(WindowColor.tertiary)
            }
        }
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(spokenSummary)
    }

    @ViewBuilder
    private var numbers: some View {
        let column = VStack(alignment: .leading, spacing: 0) {
            metric(tr("Devolvendo", "Giving back"), arrow: "↑", value: store.totalUploadSpeed, color: WindowColor.send)
            Spacer(minLength: 0)
            metric(tr("Recebendo", "Receiving"), arrow: "↓", value: store.totalDownloadSpeed, color: WindowColor.receive)
        }
        if showsLimits {
            Button { showsSpeedPanel.toggle() } label: {
                column.contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .help(tr("Limites de velocidade", "Speed limits"))
            .popover(isPresented: $showsSpeedPanel, arrowEdge: .bottom) { SpeedPanel() }
        } else {
            column
        }
    }

    private func metric(_ label: String, arrow: String, value: Int64, color: Color) -> some View {
        let number = Formatters.megabytesPerSecond(value)
        return VStack(alignment: .leading, spacing: 0) {
            Text(label)
                .font(.system(size: 11.5))
                .foregroundStyle(WindowColor.secondary)
            HStack(alignment: .firstTextBaseline, spacing: 4) {
                Text(verbatim: "\(arrow) \(number)")
                    .font(.system(size: valueSize, weight: .semibold, design: .rounded))
                    .foregroundStyle(color)
                    .contentTransition(reduceMotion ? .identity : .numericText())
                    .animation(Motion.unlessReduced(Motion.number, reduceMotion), value: number)
                Text(verbatim: "MB/s")
                    .font(.system(size: 11.5))
                    .foregroundStyle(WindowColor.secondary)
            }
            .monospacedDigit()
            .lineLimit(1)
        }
    }

    private var spokenSummary: String {
        let up = Formatters.megabytesPerSecond(store.totalUploadSpeed)
        let down = Formatters.megabytesPerSecond(store.totalDownloadSpeed)
        let curve = WaterlineCurve(bands: store.chartBands)
        let peakDown = Formatters.megabytesPerSecond(Int64(curve.downloadPeak))
        let peakUp = Formatters.megabytesPerSecond(Int64(curve.uploadPeak))
        return tr(
            "Recebendo \(down) megabytes por segundo e devolvendo \(up). Pico dos últimos 10 minutos: \(peakDown) recebendo e \(peakUp) devolvendo.",
            "Receiving \(down) megabytes per second and giving back \(up). Peak in the last 10 minutes: \(peakDown) receiving and \(peakUp) giving back."
        )
    }
}

/// Só esta parte lê as faixas: o gráfico redesenha quando chega amostra, a cada 10 s.
private struct MirrorChartSection: View {
    @Environment(TorrentStore.self) private var store
    let height: CGFloat

    var body: some View {
        MirrorChart(curve: WaterlineCurve(bands: store.chartBands), height: height).equatable()
    }
}

/// Gráfico espelhado: cada metade com a própria escala a partir da linha do meio.
struct MirrorChart: View, Equatable {
    let curve: WaterlineCurve
    let height: CGFloat

    var body: some View {
        Canvas { context, size in
            let mid = size.height / 2
            let width = size.width
            let give = WindowColor.sendFill
            let receive = WindowColor.receive
            let idle = !curve.uploadNormalized.contains { $0 > 0 } && !curve.downloadNormalized.contains { $0 > 0 }

            if idle {
                context.stroke(line(at: mid - 2, width: width), with: .color(give.opacity(0.6)), lineWidth: 1.6)
                context.stroke(line(at: mid + 2, width: width), with: .color(receive.opacity(0.6)), lineWidth: 1.6)
            } else {
                let upper = Self.points(curve.uploadNormalized, width: width, base: mid - 2, amplitude: mid - 6, upward: true)
                let lower = Self.points(curve.downloadNormalized, width: width, base: mid + 2, amplitude: mid - 6, upward: false)
                draw(&context, upper, base: mid - 2, color: give, fill: 0.16)
                draw(&context, lower, base: mid + 2, color: receive, fill: 0.18)
            }
            context.stroke(line(at: mid, width: width), with: .color(WindowColor.tertiary.opacity(0.7)), lineWidth: 1)
        }
        .frame(height: height)
        .accessibilityHidden(true)
    }

    private func line(at y: CGFloat, width: CGFloat) -> Path {
        var path = Path()
        path.move(to: CGPoint(x: 0, y: y))
        path.addLine(to: CGPoint(x: width, y: y))
        return path
    }

    private func draw(_ context: inout GraphicsContext, _ points: [CGPoint], base: CGFloat, color: Color, fill: Double) {
        guard let first = points.first, let last = points.last else { return }
        let curve = Self.smooth(points)
        var area = curve
        area.addLine(to: CGPoint(x: last.x, y: base))
        area.addLine(to: CGPoint(x: first.x, y: base))
        area.closeSubpath()
        context.fill(area, with: .color(color.opacity(fill)))
        context.stroke(curve, with: .color(color), style: StrokeStyle(lineWidth: 1.6, lineCap: .round, lineJoin: .round))
        // O ponto no fim marca o agora.
        let dot = Path(ellipseIn: CGRect(x: last.x - 3, y: last.y - 3, width: 6, height: 6))
        context.fill(dot, with: .color(color))
        context.stroke(dot, with: .color(WindowColor.content), lineWidth: 1.5)
    }

    static func points(_ values: [Double], width: CGFloat, base: CGFloat, amplitude: CGFloat, upward: Bool) -> [CGPoint] {
        guard values.count > 1 else { return [] }
        let step = width / CGFloat(values.count - 1)
        let sign: CGFloat = upward ? -1 : 1
        return values.enumerated().map { index, value in
            CGPoint(x: CGFloat(index) * step, y: base + sign * amplitude * CGFloat(min(max(value, 0), 1)))
        }
    }

    static func smooth(_ points: [CGPoint]) -> Path {
        var path = Path()
        guard let first = points.first else { return path }
        path.move(to: first)
        let tangents = WaterlineCurve.monotoneTangents(for: points)
        for index in 0..<(points.count - 1) {
            let p0 = points[index]
            let p1 = points[index + 1]
            let dx = p1.x - p0.x
            path.addCurve(
                to: p1,
                control1: CGPoint(x: p0.x + dx / 3, y: p0.y + tangents[index] * dx / 3),
                control2: CGPoint(x: p1.x - dx / 3, y: p1.y - tangents[index + 1] * dx / 3)
            )
        }
        return path
    }
}
