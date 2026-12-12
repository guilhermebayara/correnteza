import SwiftUI

/// Barra lateral da Horizonte: 216 de largura, recolhível. O cabeçalho de 52 fica livre para
/// os botões da janela e o botão de recolher, que mora alinhado à direita (ContentView).
struct SidebarView: View {
    @Environment(TorrentStore.self) private var store

    static let width: CGFloat = 216

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            Color.clear.frame(height: WindowTrafficLights.stripHeight)

            HStack(spacing: 9) {
                NacarMark()
                    .frame(width: 22, height: 22)
                    .accessibilityHidden(true)
                Text(AppIdentity.current.appName)
                    .font(.system(size: 20, weight: .semibold, design: .rounded))
                    .lineLimit(1)
                    .minimumScaleFactor(0.85)
            }
            .padding(.horizontal, 18)
            .padding(.top, 4)
            .padding(.bottom, 18)

            let counts = store.counts
            VStack(alignment: .leading, spacing: 2) {
                ForEach(SidebarFilter.allCases) { filter in
                    filterButton(filter, count: counts[filter, default: 0])
                }
            }

            Spacer(minLength: 16)

            if let port = store.settings?.listenPort, port > 0 {
                // A porta aberta (ponto verde) depende do teste de porta da etapa 5;
                // até lá o ponto fica neutro.
                HStack(spacing: 8) {
                    Circle().fill(WindowColor.tertiary).frame(width: 7, height: 7)
                    Text(tr("Porta \(String(port))", "Port \(String(port))"))
                        .font(.system(size: 12))
                        .monospacedDigit()
                        .foregroundStyle(WindowColor.secondary)
                }
                .padding(.horizontal, 18)
                .padding(.vertical, 14)
                .accessibilityElement(children: .combine)
            }
        }
        .frame(width: Self.width)
        .frame(maxHeight: .infinity)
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
            HStack(spacing: 9) {
                SidebarFilterIcon(filter: filter)
                    .frame(width: 18, height: 18)
                Text(filter.title)
                    .font(.system(size: 13, weight: active ? .medium : .regular))
                    .foregroundStyle(WindowColor.text)
                Spacer()
                Text(Formatters.count(count))
                    .font(.system(size: 12))
                    .monospacedDigit()
                    .foregroundStyle(active ? WindowColor.secondary : WindowColor.tertiary)
                    .contentTransition(.numericText())
            }
            .padding(.horizontal, 8)
            .frame(height: 30)
            .background(active ? WindowColor.selection : .clear, in: RoundedRectangle(cornerRadius: 7))
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityLabel("\(filter.title), \(count)")
        .accessibilityAddTraits(active ? .isSelected : [])
        .padding(.horizontal, 10)
    }
}
