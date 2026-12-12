import AppKit
import Observation

/// Links magnet abrem no Maré (pedido do Gui, 12/12). O pacote já declara o esquema
/// `magnet` no Info.plist; quem decide qual app abre é o macOS, e o pedido para trocar
/// passa pela confirmação do próprio sistema.
@MainActor
@Observable
final class MagnetHandler {
    private(set) var isDefault = false
    private(set) var failed = false

    private static let probe = URL(string: "magnet:?xt=urn:btih:0")!

    func refresh() {
        guard let handler = NSWorkspace.shared.urlForApplication(toOpen: Self.probe) else {
            isDefault = false
            return
        }
        isDefault = handler.standardizedFileURL.resolvingSymlinksInPath()
            == Bundle.main.bundleURL.standardizedFileURL.resolvingSymlinksInPath()
    }

    func makeDefault() {
        failed = false
        NSWorkspace.shared.setDefaultApplication(at: Bundle.main.bundleURL, toOpenURLsWithScheme: "magnet") { [weak self] error in
            Task { @MainActor in
                self?.failed = error != nil
                self?.refresh()
            }
        }
    }
}
