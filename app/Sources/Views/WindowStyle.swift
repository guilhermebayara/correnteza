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
    static let content = rgb(0x151413)
    static let sidebar = rgb(0x1a1917)
    static let edge = rgb(0x2a2825)
    static let divider = rgb(0x24221f)
    static let text = rgb(0xece9e4)
    static let secondary = rgb(0xa39e96)
    static let tertiary = rgb(0x8f8a83)
    static let buttonText = rgb(0xd4d0c9)
    static let receive = rgb(0x8fb2ee)
    static let send = rgb(0xe7b56e)
    static let paused = rgb(0x6f6a63)
    static let error = rgb(0xe0796a)
    static let errorText = rgb(0xe0a196)
    static let field = rgb(0x1f1e1b)
    static let fieldEdge = rgb(0x2e2c28)
    static let primaryButton = rgb(0x2c4a80)
    static let primaryButtonText = rgb(0xeef3fc)
    static let activeFilter = rgb(0x22324f)
    static let activeFilterText = rgb(0xdbe6fa)
    static let selection = rgb(0x1d2534)
    static let hover = rgb(0x1d1c1a)
    static let check = rgb(0x4a73b8)
    static let secondaryEdge = rgb(0x34322e)
    static let delete = rgb(0x3a201c)
    static let deleteEdge = rgb(0x6b3a33)
    static let deleteText = rgb(0xf3c9c2)
    static let baseline = rgb(0x3a3833)

    static func rgb(_ value: UInt32) -> Color {
        Color(red: Double((value >> 16) & 255) / 255,
              green: Double((value >> 8) & 255) / 255,
              blue: Double(value & 255) / 255)
    }
}

struct WindowButtonStyle: ButtonStyle {
    var height: CGFloat = 30
    var fill: Color = .clear
    var ink: Color = WindowColor.buttonText
    var border: Color = .clear

    func makeBody(configuration: Configuration) -> some View {
        configuration.label
            .font(.system(size: 13, weight: .medium))
            .lineLimit(1)
            .foregroundStyle(ink)
            .padding(.horizontal, 10)
            .frame(height: height)
            .background(fill, in: RoundedRectangle(cornerRadius: 7))
            .overlay {
                RoundedRectangle(cornerRadius: 7).strokeBorder(border, lineWidth: 1)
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
            RoundedRectangle(cornerRadius: 4)
                .fill(checked || mixed ? WindowColor.check : WindowColor.field)
                .strokeBorder(checked || mixed ? WindowColor.check : WindowColor.secondaryEdge)
                .overlay {
                    if checked || mixed {
                        Image(systemName: mixed ? "minus" : "checkmark")
                            .font(.system(size: 9, weight: .bold))
                            .foregroundStyle(WindowColor.primaryButtonText)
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
