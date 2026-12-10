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
        case error
        case metadata(returned: Bool)
        /// Lista conhecida, esperando a escolha dos arquivos (B-Lista).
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
            kind = .error
            return
        }
        if torrent.isAwaitingChoice {
            kind = .awaiting
            return
        }
        let stage = torrent.cycleStage
        switch stage {
        case .arriving:
            let returned = torrent.returned == true
            if torrent.status == .metadata {
                kind = .metadata(returned: returned)
            } else {
                let quantized = Self.quantize(torrent.progress)
                kind = .arriving(progress: quantized, paused: torrent.status == .paused, returned: returned)
            }
        case .ready:
            let quantized = Self.quantize(min(max(torrent.ratio ?? 0, 0), 1))
            kind = .ready(ratio: quantized, paused: torrent.status == .paused)
        case .returned:
            kind = .returned
        }
    }

    private static func quantize(_ value: Double) -> Double {
        let clamped = min(max(value, 0), 1)
        return (clamped * 200).rounded() / 200
    }
}

struct TorrentGlyphView: View, Equatable {
    let state: TorrentGlyphState
    let size: CGFloat

    init(torrent: Torrent, size: CGFloat = 28) {
        self.state = TorrentGlyphState(torrent: torrent)
        self.size = size
    }

    init(state: TorrentGlyphState, size: CGFloat = 28) {
        self.state = state
        self.size = size
    }

    var body: some View {
        let scale = size / 28
        let ringDiameter = 24 * scale
        let ringStroke = 2.5 * scale

        ZStack {
            switch state.kind {
            case .error:
                Circle()
                    .stroke(WindowColor.error, lineWidth: ringStroke)
                    .frame(width: ringDiameter, height: ringDiameter)
                Text("!")
                    .font(.system(size: 13 * scale, weight: .bold, design: .rounded))
                    .foregroundStyle(WindowColor.error)

            case .metadata(let returned):
                Circle()
                    .stroke(
                        WindowColor.receive,
                        style: StrokeStyle(lineWidth: ringStroke, lineCap: .round, dash: [3 * scale, 4.2 * scale])
                    )
                    .rotationEffect(.degrees(-90))
                    .frame(width: ringDiameter, height: ringDiameter)
                arrivingCenter(scale: scale, paused: false, returned: returned)

            case .awaiting:
                Circle()
                    .stroke(WindowColor.glyphTrack, lineWidth: ringStroke)
                    .frame(width: ringDiameter, height: ringDiameter)
                Circle()
                    .stroke(WindowColor.receive, lineWidth: 1.5 * scale)
                    .frame(width: 13 * scale, height: 13 * scale)
                Circle()
                    .fill(WindowColor.receive)
                    .frame(width: 5 * scale, height: 5 * scale)

            case .arriving(let progress, let paused, let returned):
                Circle()
                    .stroke(WindowColor.glyphTrack, lineWidth: ringStroke)
                    .frame(width: ringDiameter, height: ringDiameter)
                if progress > 0 {
                    Circle()
                        .trim(from: 0, to: progress)
                        .stroke(
                            paused ? WindowColor.paused : WindowColor.receive,
                            style: StrokeStyle(lineWidth: ringStroke, lineCap: .round)
                        )
                        .rotationEffect(.degrees(-90))
                        .frame(width: ringDiameter, height: ringDiameter)
                }
                arrivingCenter(scale: scale, paused: paused, returned: returned)

            case .ready(let ratio, let paused):
                Circle()
                    .stroke(WindowColor.receive.opacity(0.35), lineWidth: ringStroke)
                    .frame(width: ringDiameter, height: ringDiameter)
                moonCenter(scale: scale, ratio: ratio, color: paused ? WindowColor.paused : WindowColor.send)

            case .returned:
                Circle()
                    .stroke(WindowColor.receive.opacity(0.35), lineWidth: ringStroke)
                    .frame(width: ringDiameter, height: ringDiameter)
                moonCenter(scale: scale, ratio: 1, color: WindowColor.send)
            }
        }
        .frame(width: size, height: size)
        .accessibilityHidden(true)
    }

    @ViewBuilder
    private func arrivingCenter(scale: CGFloat, paused: Bool, returned: Bool) -> some View {
        let innerDiameter = 13 * scale
        if paused {
            HStack(spacing: 2.5 * scale) {
                RoundedRectangle(cornerRadius: 0.75 * scale)
                    .fill(WindowColor.tertiary)
                    .frame(width: 2 * scale, height: 8 * scale)
                RoundedRectangle(cornerRadius: 0.75 * scale)
                    .fill(WindowColor.tertiary)
                    .frame(width: 2 * scale, height: 8 * scale)
            }
        } else if returned {
            Circle()
                .fill(WindowColor.send)
                .frame(width: innerDiameter, height: innerDiameter)
        } else {
            Circle()
                .stroke(WindowColor.glyphCenterRing, lineWidth: 1 * scale)
                .frame(width: innerDiameter, height: innerDiameter)
        }
    }

    private func moonCenter(scale: CGFloat, ratio: Double, color: Color) -> some View {
        let moonDiameter = 14 * scale
        return ZStack {
            MoonPhaseShape(ratio: ratio)
                .fill(color)
                .frame(width: moonDiameter, height: moonDiameter)
            Circle()
                .stroke(WindowColor.glyphMoonStroke, lineWidth: 1 * scale)
                .frame(width: moonDiameter, height: moonDiameter)
        }
    }
}

struct SidebarFilterIcon: View {
    let filter: SidebarFilter

    var body: some View {
        switch filter {
        case .all:
            EmptyView()
        case .arriving:
            ZStack {
                Circle()
                    .stroke(WindowColor.glyphTrack, lineWidth: 1.8)
                Circle()
                    .trim(from: 0, to: 2.0 / 3.0)
                    .stroke(WindowColor.receive, style: StrokeStyle(lineWidth: 1.8, lineCap: .round))
                    .rotationEffect(.degrees(-90))
            }
            .frame(width: 12, height: 12)
            .frame(width: 14, height: 14)
            .accessibilityHidden(true)
        case .ready:
            ZStack {
                MoonPhaseShape(ratio: 0.5)
                    .fill(WindowColor.send)
                Circle()
                    .stroke(WindowColor.glyphMoonStroke, lineWidth: 1)
            }
            .frame(width: 13, height: 13)
            .frame(width: 14, height: 14)
            .accessibilityHidden(true)
        case .returned:
            Circle()
                .fill(WindowColor.send)
                .frame(width: 13, height: 13)
                .frame(width: 14, height: 14)
                .accessibilityHidden(true)
        }
    }
}
