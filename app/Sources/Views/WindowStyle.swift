import AppKit
import SwiftUI

@MainActor
final class WindowTrafficLights {
    /// Cabeçalho de 52 da Horizonte: semáforo a 20 da borda, centrado na altura.
    static let stripHeight: CGFloat = 52
    /// Com a barra lateral fechada, o botão dela fica logo depois do semáforo.
    static let sidebarButtonLeading: CGFloat = 88
    static let sidebarButtonSize: CGFloat = 28

    private static let firstCenterX: CGFloat = 27
    private static let spacing: CGFloat = 23
    private static let buttonTypes: [NSWindow.ButtonType] = [.closeButton, .miniaturizeButton, .zoomButton]

    private weak var window: NSWindow?
    private var observers: [NSObjectProtocol] = []
    private var enabledFrameNotifications: [NSView] = []
    private var isPositioning = false
    private var hasScheduledPosition = false

    func start(in window: NSWindow) {
        self.window = window
        let center = NotificationCenter.default

        // Roda sozinho: repõe os botões quando o AppKit reorganiza a faixa, sem timer.
        // Os observadores são removidos ao fechar a janela.
        observers = [NSWindow.didResizeNotification, NSWindow.didExitFullScreenNotification,
                     NSWindow.didBecomeKeyNotification, NSWindow.didResignKeyNotification].map { name in
            center.addObserver(forName: name, object: window, queue: .main) { [weak self] _ in
                MainActor.assumeIsolated { self?.positionAfterLayout() }
            }
        }
        if let (strip, buttons) = Self.views(in: window) {
            for view in [strip] + buttons {
                if !view.postsFrameChangedNotifications {
                    view.postsFrameChangedNotifications = true
                    enabledFrameNotifications.append(view)
                }
                observers.append(center.addObserver(
                    forName: NSView.frameDidChangeNotification, object: view, queue: .main
                ) { [weak self] _ in
                    MainActor.assumeIsolated { self?.positionAfterLayout() }
                })
            }
        }
        positionAfterLayout()
    }

    func stop() {
        window = nil
        observers.forEach(NotificationCenter.default.removeObserver)
        observers.removeAll()
        enabledFrameNotifications.forEach { $0.postsFrameChangedNotifications = false }
        enabledFrameNotifications.removeAll()
    }

    private static func views(in window: NSWindow) -> (NSView, [NSButton])? {
        let buttons = buttonTypes.compactMap { window.standardWindowButton($0) }
        guard buttons.count == buttonTypes.count, let strip = buttons.first?.superview?.superview else { return nil }
        return (strip, buttons)
    }

    private func positionAfterLayout() {
        guard !isPositioning, !hasScheduledPosition else { return }
        // O AppKit pode reposicionar vários botões no mesmo ciclo de layout.
        hasScheduledPosition = true
        DispatchQueue.main.async { [weak self] in
            guard let self else { return }
            hasScheduledPosition = false
            position()
        }
    }

    private func position() {
        guard let window, !window.styleMask.contains(.fullScreen),
              let (strip, buttons) = Self.views(in: window) else { return }
        isPositioning = true
        defer { isPositioning = false }

        var frame = strip.frame
        frame.size.height = Self.stripHeight
        frame.origin.y = window.frame.height - Self.stripHeight
        if strip.frame != frame { strip.frame = frame }
        for (index, button) in buttons.enumerated() {
            let origin = NSPoint(
                x: Self.firstCenterX + Self.spacing * CGFloat(index) - button.frame.width / 2,
                y: (Self.stripHeight - button.frame.height) / 2
            )
            if button.frame.origin != origin { button.setFrameOrigin(origin) }
        }
    }
}

/// Paleta Horizonte (especificação de 12/12): nácar e cobalto do ícone, nas duas aparências.
/// Cada cor resolve pela aparência da janela, então a mesma vista serve ao escuro e ao claro.
enum WindowColor {
    // Superfícies
    static let content = dynamic(dark: 0x0F1218, light: 0xF6F5F2)
    static let sidebar = dynamic(dark: 0x141822, light: 0xECEAE5)
    static let group = dynamic(dark: 0x1A1F2B, light: 0xFFFFFF)
    static let selection = dynamic(dark: 0x22304F, light: 0xDCE4F8)
    /// Com Aumentar contraste, as linhas ficam na cor do texto secundário.
    static let divider = dynamic(dark: 0x262C3A, light: 0xE2DFD8, contrastDark: 0xA2A9B8, contrastLight: 0x5B606C)

    // Texto
    static let text = dynamic(dark: 0xE8EAF0, light: 0x16181D)
    static let secondary = dynamic(dark: 0xA2A9B8, light: 0x5B606C)
    static let tertiary = dynamic(dark: 0x7C8395, light: 0x767A84)

    // Recebe e devolve
    static let receive = dynamic(dark: 0x7398F2, light: 0x2F5BD3)
    /// Nácar como texto: no claro escurece para dar 4,5:1 sobre o branco.
    static let send = dynamic(dark: 0xE4DDCF, light: 0x8A6A33)
    /// Nácar como preenchimento: metade de cima do ícone e do gráfico.
    static let sendFill = dynamic(dark: 0xE4DDCF, light: 0xC4B289)
    static let error = dynamic(dark: 0xF08A72, light: 0xC2452D)
    static let portOpen = rgb(0x4CB872)

    // Botões
    static let primaryButtonText = dynamic(dark: 0x10131A, light: 0xFFFFFF)
    static let primaryButtonLight = rgb(0x2F5BD3)

    // Nomes antigos, mantidos para as vistas que ainda os usam
    static var buttonText: Color { text }
    static var paused: Color { tertiary }
    static var errorText: Color { error }
    static var waterline: Color { tertiary }
    static var field: Color { group }
    static var fieldEdge: Color { divider }
    static var activeFilterText: Color { text }
    static var activeFilterCount: Color { secondary }
    static var check: Color { receive }
    static var secondaryEdge: Color { divider }
    /// Contorno dos botões secundários: mais forte que a linha, para ler como botão no escuro.
    static let buttonEdge = dynamic(dark: 0x3C4457, light: 0xD3CFC6, contrastDark: 0xA2A9B8, contrastLight: 0x5B606C)
    static var deleteText: Color { error }
    static var deleteEdge: Color { divider }
    static var glyphTrack: Color { divider }
    static var card: Color { group }
    static var cardEdge: Color { divider }
    static let activeFilter = dynamic(dark: 0xFFFFFF, light: 0x000000, darkAlpha: 0.09, lightAlpha: 0.07)
    static let hover = dynamic(dark: 0xFFFFFF, light: 0x000000, darkAlpha: 0.04, lightAlpha: 0.035)
    static let cleanupButton = dynamic(dark: 0xFFFFFF, light: 0x000000, darkAlpha: 0.08, lightAlpha: 0.06)
    static let delete = Color.clear

    static func rgb(_ value: UInt32) -> Color {
        Color(nsColor: nsRGB(value))
    }

    static func nsRGB(_ value: UInt32, alpha: CGFloat = 1) -> NSColor {
        NSColor(srgbRed: CGFloat((value >> 16) & 255) / 255,
                green: CGFloat((value >> 8) & 255) / 255,
                blue: CGFloat(value & 255) / 255,
                alpha: alpha)
    }

    static func dynamic(
        dark: UInt32, light: UInt32,
        darkAlpha: CGFloat = 1, lightAlpha: CGFloat = 1,
        contrastDark: UInt32? = nil, contrastLight: UInt32? = nil
    ) -> Color {
        Color(nsColor: nsDynamic(dark: dark, light: light, darkAlpha: darkAlpha, lightAlpha: lightAlpha,
                                 contrastDark: contrastDark, contrastLight: contrastLight))
    }

    /// Fundo da janela em AppKit, para a área atrás das vistas acompanhar a aparência.
    static let contentNS = nsDynamic(dark: 0x0F1218, light: 0xF6F5F2)

    static func nsDynamic(
        dark: UInt32, light: UInt32,
        darkAlpha: CGFloat = 1, lightAlpha: CGFloat = 1,
        contrastDark: UInt32? = nil, contrastLight: UInt32? = nil
    ) -> NSColor {
        NSColor(name: nil) { appearance in
            let match = appearance.bestMatch(from: [
                .darkAqua, .aqua, .accessibilityHighContrastDarkAqua, .accessibilityHighContrastAqua,
            ])
            switch match {
            case .accessibilityHighContrastDarkAqua: return nsRGB(contrastDark ?? dark, alpha: darkAlpha)
            case .accessibilityHighContrastAqua: return nsRGB(contrastLight ?? light, alpha: lightAlpha)
            case .darkAqua: return nsRGB(dark, alpha: darkAlpha)
            default: return nsRGB(light, alpha: lightAlpha)
            }
        }
    }
}

/// Fundo do botão principal: nácar perolado no escuro, cobalto no claro.
struct PrimaryButtonFill: View {
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        if scheme == .dark {
            LinearGradient(
                stops: [
                    .init(color: WindowColor.rgb(0xF7F3EA), location: 0),
                    .init(color: WindowColor.rgb(0xD9D6CF), location: 0.55),
                    .init(color: WindowColor.rgb(0xBCC2D2), location: 1),
                ],
                startPoint: .topLeading, endPoint: .bottomTrailing
            )
        } else {
            WindowColor.primaryButtonLight
        }
    }
}

struct WindowButtonStyle: ButtonStyle {
    enum Kind { case plain, primary, secondary, delete }

    var height: CGFloat = 30
    var fontSize: CGFloat = 13
    var weight: Font.Weight = .medium
    var horizontalPadding: CGFloat = 14
    var fill: Color = .clear
    var ink: Color = WindowColor.buttonText
    var border: Color = .clear
    var kind: Kind = .plain

    static func primary(height: CGFloat = 30, horizontalPadding: CGFloat = 14, fontSize: CGFloat = 13) -> WindowButtonStyle {
        WindowButtonStyle(
            height: height,
            fontSize: fontSize,
            weight: .semibold,
            horizontalPadding: horizontalPadding,
            ink: WindowColor.primaryButtonText,
            kind: .primary
        )
    }

    static func secondary(height: CGFloat = 30, fontSize: CGFloat = 13, horizontalPadding: CGFloat = 12) -> WindowButtonStyle {
        WindowButtonStyle(
            height: height,
            fontSize: fontSize,
            weight: .medium,
            horizontalPadding: horizontalPadding,
            border: WindowColor.buttonEdge,
            kind: .secondary
        )
    }

    static func delete(height: CGFloat = 30, horizontalPadding: CGFloat = 12, fontSize: CGFloat = 13) -> WindowButtonStyle {
        WindowButtonStyle(
            height: height,
            fontSize: fontSize,
            weight: .medium,
            horizontalPadding: horizontalPadding,
            ink: WindowColor.error,
            border: WindowColor.buttonEdge,
            kind: .delete
        )
    }

    func makeBody(configuration: Configuration) -> some View {
        StyledButton(configuration: configuration, style: self)
    }

    private struct StyledButton: View {
        let configuration: ButtonStyleConfiguration
        let style: WindowButtonStyle
        @Environment(\.isEnabled) private var isEnabled

        var body: some View {
            configuration.label
                .font(.system(size: style.fontSize, weight: style.weight))
                .lineLimit(1)
                .foregroundStyle(style.ink)
                .padding(.horizontal, style.horizontalPadding)
                .frame(minWidth: style.height, minHeight: style.height, maxHeight: style.height)
                .background {
                    if style.kind == .primary {
                        PrimaryButtonFill().clipShape(Capsule())
                    } else {
                        Capsule().fill(style.fill)
                    }
                }
                .overlay {
                    Capsule().strokeBorder(style.border, lineWidth: 1)
                }
                .modifier(GlassCapsule(enabled: style.kind == .secondary || style.kind == .delete))
                .contentShape(Capsule())
                .opacity(!isEnabled ? 0.45 : configuration.isPressed ? 0.7 : 1)
        }
    }
}

/// Cápsula de vidro do sistema nos botões secundários e na busca, a partir do macOS 26
/// (especificação Horizonte: vidro no macOS novo, botões simples no 14).
struct GlassCapsule: ViewModifier {
    var enabled = true

    func body(content: Content) -> some View {
        #if compiler(>=6.2)
        if enabled, #available(macOS 26, *) {
            content.glassEffect(.regular, in: Capsule())
        } else {
            content
        }
        #else
        content
        #endif
    }
}

struct WindowCheckbox: View {
    let label: String
    let checked: Bool
    var mixed = false
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            RoundedRectangle(cornerRadius: 5)
                .fill(checked || mixed ? WindowColor.check : WindowColor.field)
                .strokeBorder(checked || mixed ? WindowColor.check : WindowColor.secondaryEdge)
                .overlay {
                    if checked || mixed {
                        Image(systemName: mixed ? "minus" : "checkmark")
                            .font(.system(size: 9, weight: .bold))
                            .foregroundStyle(Color.white)
                    }
                }
                .frame(width: 16, height: 16)
        }
        .buttonStyle(.plain)
        .accessibilityLabel(label)
        .accessibilityValue(mixed ? tr("Parcialmente marcado", "Partly selected") : checked ? tr("Marcado", "Selected") : tr("Desmarcado", "Not selected"))
    }
}

struct WindowDivider: View {
    var color: Color = WindowColor.divider

    var body: some View {
        Rectangle().fill(color).frame(height: 1)
    }
}
