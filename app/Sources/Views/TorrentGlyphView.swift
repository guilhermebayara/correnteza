import SwiftUI

struct MoonPhaseShape: Shape {
    let ratio: Double

    func path(in rect: CGRect) -> Path {
        let clamped = min(max(ratio, 0), 1)
        let radius = min(rect.width, rect.height) / 2
        guard radius > 0, clamped > 0 else { return Path() }

        let cx = rect.midX
        let cy = rect.midY
        if clamped >= 1 {
            return Path(ellipseIn: CGRect(x: cx - radius, y: cy - radius, width: radius * 2, height: radius * 2))
        }

        // Borda direita no semicírculo de -90° (topo) a +90° (base), e terminador como meia elipse
        // de raio horizontal R * |1 - 2r| voltando da base ao topo: curvado à direita se r < 0,5
        // (crescente), reto em r = 0,5 (meia lua) e curvado à esquerda se r > 0,5 (gibosa).
        let signedRx = radius * CGFloat(1 - 2 * clamped)
        let kappa: CGFloat = 0.5522847498

        var path = Path()
        path.addArc(
            center: CGPoint(x: cx, y: cy),
            radius: radius,
            startAngle: .degrees(-90),
            endAngle: .degrees(90),
            clockwise: false
        )
        path.addCurve(
            to: CGPoint(x: cx + signedRx, y: cy),
            control1: CGPoint(x: cx + signedRx * kappa, y: cy + radius),
            control2: CGPoint(x: cx + signedRx, y: cy + radius * kappa)
        )
        path.addCurve(
            to: CGPoint(x: cx, y: cy - radius),
            control1: CGPoint(x: cx + signedRx, y: cy - radius * kappa),
            control2: CGPoint(x: cx + signedRx * kappa, y: cy - radius)
        )
        path.closeSubpath()
        return path
    }
}

struct TorrentGlyphState: Equatable {
    enum Kind: Equatable {
        case error(progress: Double)
        case metadata(returned: Bool)
        /// Lista conhecida, esperando a escolha dos arquivos.
        case awaiting
        case arriving(progress: Double, paused: Bool, returned: Bool)
        case ready(ratio: Double, paused: Bool)
        case returned
    }

    let kind: Kind

    init(kind: Kind) {
        self.kind = kind
    }

    init(torrent: Torrent) {
        if torrent.status == .error {
            kind = .error(progress: Self.quantize(torrent.progress))
            return
        }
        if torrent.isAwaitingChoice {
            kind = .awaiting
            return
        }
        switch torrent.cycleStage {
        case .arriving:
            let returned = torrent.returned == true
            if torrent.status == .metadata {
                kind = .metadata(returned: returned)
            } else {
                kind = .arriving(progress: Self.quantize(torrent.progress), paused: torrent.status == .paused, returned: returned)
            }
        case .ready:
            kind = .ready(ratio: Self.quantize(min(max(torrent.ratio ?? 0, 0), 1)), paused: torrent.status == .paused)
        case .returned:
            kind = .returned
        }
    }

    /// Meio por cento basta para o nível do ícone; evita redesenho a cada byte.
    private static func quantize(_ value: Double) -> Double {
        let clamped = min(max(value, 0), 1)
        return (clamped * 200).rounded() / 200
    }
}

/// Ícone de cada torrent na Horizonte: um disco cortado na linha d'água. A metade de baixo
/// enche de cobalto conforme chega; a de cima enche de nácar conforme devolve, até a razão 1.
/// Devolvido é o disco inteiro, igual ao ícone Nácar. Medidas da especificação, numa caixa de 22.
struct TorrentGlyphView: View, Equatable {
    let state: TorrentGlyphState
    let size: CGFloat
    /// Cor do corte: a do fundo onde o ícone está (grupo, barra lateral ou janela).
    var cut: Color = WindowColor.group

    init(torrent: Torrent, size: CGFloat = 22, cut: Color = WindowColor.group) {
        self.state = TorrentGlyphState(torrent: torrent)
        self.size = size
        self.cut = cut
    }

    init(state: TorrentGlyphState, size: CGFloat = 22, cut: Color = WindowColor.group) {
        self.state = state
        self.size = size
        self.cut = cut
    }

    nonisolated static func == (lhs: TorrentGlyphView, rhs: TorrentGlyphView) -> Bool {
        lhs.state == rhs.state && lhs.size == rhs.size
    }

    private struct Paint {
        var bottom: Double = 0
        var top: Double = 0
        var bottomColor: Color = WindowColor.receive
        var topColor: Color = WindowColor.sendFill
        var ring: Color? = WindowColor.tertiary
        var dashed = false
        var line: Color = WindowColor.tertiary
        var dot = false
        var errorMark = false
    }

    private var paint: Paint {
        var p = Paint()
        switch state.kind {
        case .arriving(let progress, let paused, let returned):
            p.bottom = progress
            if paused { p.bottomColor = WindowColor.tertiary }
            if returned { p.top = 1 }
        case .error(let progress):
            p.bottom = progress
            p.bottomColor = WindowColor.error
            p.ring = WindowColor.error
            p.line = WindowColor.error
            p.errorMark = true
        case .metadata(let returned):
            p.ring = WindowColor.receive
            p.dashed = true
            p.line = WindowColor.receive
            if returned { p.top = 1 }
        case .awaiting:
            p.ring = WindowColor.receive
            p.line = WindowColor.receive
            p.dot = true
        case .ready(let ratio, let paused):
            p.bottom = 1
            p.top = ratio
            if paused {
                p.bottomColor = WindowColor.tertiary
                p.topColor = WindowColor.tertiary
            }
        case .returned:
            p.bottom = 1
            p.top = 1
            p.ring = nil
        }
        return p
    }

    var body: some View {
        let p = paint
        let full = p.ring == nil
        Canvas { context, canvasSize in
            let k = canvasSize.width / 22
            func r(_ x: CGFloat, _ y: CGFloat, _ w: CGFloat, _ h: CGFloat) -> CGRect {
                CGRect(x: x * k, y: y * k, width: w * k, height: h * k)
            }
            let disc = Path(ellipseIn: r(2.5, 2.5, 17, 17))
            var inner = context
            inner.clip(to: disc)
            if p.bottom > 0 {
                let y = 11.6 + 7.9 * (1 - p.bottom)
                inner.fill(Path(r(0, y, 22, 22 - y)), with: .color(p.bottomColor))
            }
            if p.top > 0 {
                let y = 10.4 - 7.9 * min(p.top, 1)
                inner.fill(Path(r(0, y, 22, 10.4 - y)), with: .color(p.topColor))
            }
            if let ring = p.ring {
                let style = StrokeStyle(lineWidth: 1.3 * k, dash: p.dashed ? [2.2 * k, 2.4 * k] : [])
                context.stroke(disc, with: .color(ring), style: style)
            }
            let lineColor: Color = (p.bottom > 0 || full) ? cut : p.line
            context.fill(Path(r(1.5, 10.4, 19, 1.2)), with: .color(lineColor))
            if p.dot {
                context.fill(Path(ellipseIn: r(9.4, 13.4, 3.2, 3.2)), with: .color(WindowColor.receive))
            }
            if p.errorMark {
                context.fill(Path(roundedRect: r(10.3, 4.5, 1.4, 4), cornerRadius: 0.7 * k), with: .color(WindowColor.error))
            }
        }
        .frame(width: size, height: size)
        .accessibilityHidden(true)
    }
}

/// Marca Nácar dentro do app: o ícone em pequeno, nácar perolado em cima e cobalto embaixo.
struct NacarMark: View {
    var body: some View {
        GeometryReader { geometry in
            let s = min(geometry.size.width, geometry.size.height)
            let gap = max(1, s * 0.028)
            ZStack {
                VStack(spacing: gap) {
                    AngularGradient(
                        stops: [
                            .init(color: WindowColor.rgb(0xF8F5EC), location: 0),
                            .init(color: WindowColor.rgb(0xE6E1D6), location: 0.18),
                            .init(color: WindowColor.rgb(0xC8C6C2), location: 0.30),
                            .init(color: WindowColor.rgb(0xAEB3C4), location: 0.45),
                            .init(color: WindowColor.rgb(0xC5CBDA), location: 0.60),
                            .init(color: WindowColor.rgb(0xD9DEE9), location: 0.75),
                            .init(color: WindowColor.rgb(0xF8F5EC), location: 1),
                        ],
                        center: .bottom, angle: .degrees(200)
                    )
                    AngularGradient(
                        stops: [
                            .init(color: WindowColor.rgb(0x5F86E6), location: 0),
                            .init(color: WindowColor.rgb(0x2D4796), location: 0.22),
                            .init(color: WindowColor.rgb(0x14224F), location: 0.42),
                            .init(color: WindowColor.rgb(0x14224F), location: 0.62),
                            .init(color: WindowColor.rgb(0x3A5BB8), location: 0.82),
                            .init(color: WindowColor.rgb(0x5F86E6), location: 1),
                        ],
                        center: .top
                    )
                }
                .frame(width: s, height: s)
                .clipShape(Circle())
            }
            .frame(width: geometry.size.width, height: geometry.size.height)
        }
        .accessibilityHidden(true)
    }
}

/// Ícone dos filtros da barra lateral, em cobalto: lista para Tudo e o disco de cada etapa.
struct SidebarFilterIcon: View {
    let filter: SidebarFilter

    var body: some View {
        switch filter {
        case .all:
            Image(systemName: "list.bullet")
                .font(.system(size: 12, weight: .medium))
                .foregroundStyle(WindowColor.receive)
                .frame(width: 18, height: 18)
                .accessibilityHidden(true)
        case .arriving:
            TorrentGlyphView(state: TorrentGlyphState(kind: .arriving(progress: 0.6, paused: false, returned: false)), size: 18, cut: WindowColor.sidebar)
        case .ready:
            TorrentGlyphView(state: TorrentGlyphState(kind: .ready(ratio: 0.5, paused: false)), size: 18, cut: WindowColor.sidebar)
        case .returned:
            TorrentGlyphView(state: TorrentGlyphState(kind: .returned), size: 18, cut: WindowColor.sidebar)
        }
    }
}
