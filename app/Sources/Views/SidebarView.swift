import SwiftUI

struct SidebarView: View {
    @Environment(TorrentStore.self) private var store

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            Color.clear.frame(height: 48)

            HStack(spacing: 9) {
                CorrentezaMark()
                    .frame(width: 25, height: 23)
                Text(AppIdentity.current.appName)
                    .font(.system(size: 17, weight: .semibold))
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
                    .foregroundStyle(WindowColor.tertiary)
            }
            .padding(.vertical, 7)
            .padding(.horizontal, 10)
            .background(active ? WindowColor.activeFilter : .clear, in: RoundedRectangle(cornerRadius: 7))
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

private struct CorrentezaMark: View {
    var body: some View {
        VStack(spacing: 2) {
            HStack(alignment: .bottom, spacing: 3) {
                Capsule().fill(WindowColor.receive).frame(width: 4, height: 8)
                Capsule().fill(WindowColor.receive).frame(width: 4, height: 15)
                Capsule().fill(WindowColor.send).frame(width: 4, height: 19)
                Capsule().fill(WindowColor.send).frame(width: 4, height: 11)
            }
            Rectangle().fill(WindowColor.rgb(0x5d5953)).frame(height: 1)
        }
        .accessibilityHidden(true)
    }
}
