import SwiftUI

struct SidebarView: View {
    @Environment(TorrentStore.self) private var store

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            Color.clear.frame(height: 48)

            HStack(spacing: 9) {
                MareMark()
                    .frame(width: 24, height: 24)
                Text(AppIdentity.current.appName)
                    .font(.system(size: 21, weight: .bold, design: .rounded))
                    .lineLimit(1)
            }
            .padding(.horizontal, 14)
            .padding(.bottom, 22)

            let counts = store.counts
            ForEach(SidebarFilter.allCases) { filter in
                filterButton(filter, count: counts[filter, default: 0])
            }

            Spacer()

            if let port = store.settings?.listenPort, port > 0 {
                HStack(spacing: 8) {
                    Circle().fill(WindowColor.paused).frame(width: 7, height: 7)
                    Text("Porta \(String(port))")
                        .font(.system(size: 12))
                        .monospacedDigit()
                        .foregroundStyle(WindowColor.secondary)
                }
                .padding(16)
            }
        }
        .frame(width: 216)
        .background(WindowColor.sidebar)
        .overlay(alignment: .trailing) {
            Rectangle().fill(WindowColor.divider).frame(width: 1)
        }
    }

    private func filterButton(_ filter: SidebarFilter, count: Int) -> some View {
        let active = store.selectedFilter == filter
        return Button {
            store.selectedFilter = filter
        } label: {
            HStack(spacing: 8) {
                if let color = filter.dotColor {
                    Circle().fill(color).frame(width: 7, height: 7)
                }
                Text(filter.rawValue)
                    .font(.system(size: 13))
                    .foregroundStyle(active ? WindowColor.activeFilterText : WindowColor.text)
                Spacer()
                Text(count.formatted(.number.locale(Formatters.brazil)))
                    .font(.system(size: 12))
                    .monospacedDigit()
                    .foregroundStyle(active ? WindowColor.activeFilterCount : WindowColor.tertiary)
            }
            .padding(.vertical, 7)
            .padding(.horizontal, 10)
            .background(active ? WindowColor.activeFilter : .clear, in: RoundedRectangle(cornerRadius: 8))
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityAddTraits(active ? .isSelected : [])
        .padding(.horizontal, 12)
    }
}

extension SidebarFilter {
    var dotColor: Color? {
        switch self {
        case .all: return nil
        case .downloading: return WindowColor.receive
        case .seeding, .returned: return WindowColor.send
        case .paused: return WindowColor.paused
        }
    }
}

struct MareMark: View {
    var body: some View {
        ZStack {
            MareWaterShape()
                .fill(WindowColor.receive)
            MareMoonRingShape()
                .fill(WindowColor.send, style: FillStyle(eoFill: true))
        }
        .accessibilityHidden(true)
    }
}

private struct MareWaterShape: Shape {
    func path(in rect: CGRect) -> Path {
        let scale = min(rect.width, rect.height) / 670
        let cx = rect.midX
        let cy = rect.midY
        func pt(_ x: CGFloat, _ y: CGFloat) -> CGPoint {
            CGPoint(x: cx + (x - 512) * scale, y: cy + (y - 512) * scale)
        }
        let radius = 265 * scale
        let startAngle = Angle(radians: atan2(540 - 512, 775.5 - 512))
        let endAngle = Angle(radians: atan2(540 - 512, 248.5 - 512))

        var path = Path()
        path.move(to: pt(248.5, 540))
        path.addCurve(to: pt(512, 540), control1: pt(330, 490), control2: pt(410, 490))
        path.addCurve(to: pt(775.5, 540), control1: pt(614, 590), control2: pt(690, 590))
        path.addArc(center: CGPoint(x: cx, y: cy), radius: radius,
                    startAngle: startAngle, endAngle: endAngle, clockwise: false)
        path.closeSubpath()
        return path
    }
}

private struct MareMoonRingShape: Shape {
    func path(in rect: CGRect) -> Path {
        let scale = min(rect.width, rect.height) / 670
        let center = CGPoint(x: rect.midX, y: rect.midY)
        let outer = 335 * scale
        let inner = 265 * scale
        var path = Path()
        path.addEllipse(in: CGRect(x: center.x - outer, y: center.y - outer, width: outer * 2, height: outer * 2))
        path.addEllipse(in: CGRect(x: center.x - inner, y: center.y - inner, width: inner * 2, height: inner * 2))
        return path
    }
}
