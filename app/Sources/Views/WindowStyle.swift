import AppKit
import SwiftUI

@MainActor
final class WindowTrafficLights {
    static let stripHeight: CGFloat = 42
    static let sidebarButtonLeading: CGFloat = 84
    static let sidebarButtonSize: CGFloat = 28

    private static let firstCenterX: CGFloat = 24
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

enum WindowColor {
    static let content = rgb(0x141414)
    static let sidebar = rgb(0x18181A)
    static let divider = rgb(0x232326)
    static let text = rgb(0xECE9E4)
    static let secondary = rgb(0xA39F9A)
    static let tertiary = rgb(0x8F8B86)
    static let buttonText = rgb(0xD4D0C9)
    static let receive = rgb(0x86A8F5)
    static let send = rgb(0xEADCBC)
    static let paused = rgb(0x6F6C68)
    static let error = rgb(0xE0796A)
    static let errorText = rgb(0xE0A196)
    static let waterline = rgb(0x4A4A50)
    static let field = rgb(0x1E1E20)
    static let fieldEdge = rgb(0x2D2D30)
    static let primaryButton = rgb(0xEADCBC)
    static let primaryButtonText = rgb(0x1B1914)
    static let activeFilter = rgb(0x1F2433)
    static let activeFilterText = rgb(0xDFE5F5)
    static let activeFilterCount = rgb(0xAAB5D0)
    static let selection = rgb(0x1B2030)
    static let hover = rgb(0x1D1D1F)
    static let check = rgb(0x4F73C9)
    static let secondaryEdge = rgb(0x333336)
    static let delete = rgb(0x3A201C)
    static let deleteEdge = rgb(0x6B3A33)
    static let deleteText = rgb(0xF3C9C2)
    static let glyphTrack = rgb(0x2A2D36)
    static let glyphCenterRing = rgb(0x3A3A3D)
    static let glyphMoonStroke = rgb(0x4A4740)
    static let cleanupButton = rgb(0x2A2722)
    static let card = rgb(0x161618)
    static let cardEdge = rgb(0x29292B)

    static func rgb(_ value: UInt32) -> Color {
        Color(red: Double((value >> 16) & 255) / 255,
              green: Double((value >> 8) & 255) / 255,
              blue: Double(value & 255) / 255)
    }
}

struct WindowButtonStyle: ButtonStyle {
    var height: CGFloat = 30
    var fontSize: CGFloat = 13
    var weight: Font.Weight = .medium
    var horizontalPadding: CGFloat = 14
    var fill: Color = .clear
    var ink: Color = WindowColor.buttonText
    var border: Color = .clear

    static func primary(height: CGFloat = 30, horizontalPadding: CGFloat = 14) -> WindowButtonStyle {
        WindowButtonStyle(
            height: height,
            fontSize: 13,
            weight: .semibold,
            horizontalPadding: horizontalPadding,
            fill: WindowColor.primaryButton,
            ink: WindowColor.primaryButtonText
        )
    }

    static func secondary(height: CGFloat = 30, fontSize: CGFloat = 13, horizontalPadding: CGFloat = 12) -> WindowButtonStyle {
        WindowButtonStyle(
            height: height,
            fontSize: fontSize,
            weight: .medium,
            horizontalPadding: horizontalPadding,
            border: WindowColor.secondaryEdge
        )
    }

    static func delete(height: CGFloat = 30, horizontalPadding: CGFloat = 12) -> WindowButtonStyle {
        WindowButtonStyle(
            height: height,
            fontSize: 13,
            weight: .medium,
            horizontalPadding: horizontalPadding,
            fill: WindowColor.delete,
            ink: WindowColor.deleteText,
            border: WindowColor.deleteEdge
        )
    }

    func makeBody(configuration: Configuration) -> some View {
        configuration.label
            .font(.system(size: fontSize, weight: weight))
            .lineLimit(1)
            .foregroundStyle(ink)
            .padding(.horizontal, horizontalPadding)
            .frame(minWidth: height, minHeight: height, maxHeight: height)
            .background(fill, in: Capsule())
            .overlay {
                Capsule().strokeBorder(border, lineWidth: 1)
            }
            .opacity(configuration.isPressed ? 0.7 : 1)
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
                            .foregroundStyle(WindowColor.text)
                    }
                }
                .frame(width: 16, height: 16)
        }
        .buttonStyle(.plain)
        .accessibilityLabel(label)
        .accessibilityValue(mixed ? "Parcialmente marcado" : checked ? "Marcado" : "Desmarcado")
    }
}

struct WindowDivider: View {
    var color: Color = WindowColor.divider

    var body: some View {
        Rectangle().fill(color).frame(height: 1)
    }
}
