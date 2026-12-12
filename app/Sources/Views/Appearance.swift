import AppKit
import SwiftUI

/// Aparência do Maré (especificação Horizonte, 12/12): segue o sistema, com Escuro e Claro
/// nos Ajustes. Vale para todas as janelas e para o painel da barra de menus.
enum AppearanceChoice: String, CaseIterable, Identifiable {
    case system
    case dark
    case light

    static let defaultsKey = "appearance"

    var id: String { rawValue }

    var label: String {
        switch self {
        case .system: return tr("Sistema", "System")
        case .dark: return tr("Escuro", "Dark")
        case .light: return tr("Claro", "Light")
        }
    }

    var appearance: NSAppearance? {
        switch self {
        case .system: return nil
        case .dark: return NSAppearance(named: .darkAqua)
        case .light: return NSAppearance(named: .aqua)
        }
    }

    static func stored(in defaults: UserDefaults = .standard) -> AppearanceChoice {
        defaults.string(forKey: defaultsKey).flatMap(AppearanceChoice.init(rawValue:)) ?? .system
    }

    @MainActor
    func apply() {
        NSApp.appearance = appearance
    }
}

/// Movimento da Horizonte: até 300 ms, mola sem quique, e nada com Reduzir movimento.
enum Motion {
    static let sidebar = Animation.spring(duration: 0.3, bounce: 0)
    static let number = Animation.easeOut(duration: 0.25)
    static let stageSlide = Animation.spring(duration: 0.4, bounce: 0)
    static let hover = Animation.easeOut(duration: 0.12)
    static let color = Animation.easeOut(duration: 0.2)
    static let fade = Animation.easeOut(duration: 0.15)

    /// A animação pedida, ou nenhuma com Reduzir movimento ligado.
    static func unlessReduced(_ animation: Animation, _ reduce: Bool) -> Animation? {
        reduce ? nil : animation
    }
}
