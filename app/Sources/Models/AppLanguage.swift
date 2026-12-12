import Foundation

/// Idioma do app (decisão de 11/12): português do Brasil ou inglês britânico, pelo idioma
/// do sistema, sem escolha dentro do app. O pacote declara as duas localizações e o
/// macOS escolhe, como faz com os menus do sistema; outros idiomas caem no português.
enum AppLanguage: String, Sendable {
    case portuguese = "pt-BR"
    case english = "en-GB"

    /// Fixado ao abrir. Os testes trocam para conferir os dois idiomas.
    nonisolated(unsafe) static var current: AppLanguage = resolve()

    static func resolve(
        preferred: [String] = Bundle.main.preferredLocalizations
    ) -> AppLanguage {
        // Os testes conferem os textos em português; os que testam o inglês trocam `current`.
        if ProcessInfo.processInfo.environment["XCTestConfigurationFilePath"] != nil { return .portuguese }
        guard let first = preferred.first?.lowercased() else { return .portuguese }
        return first.hasPrefix("en") ? .english : .portuguese
    }

    var locale: Locale {
        switch self {
        case .portuguese: return Locale(identifier: "pt_BR")
        case .english: return Locale(identifier: "en_GB")
        }
    }
}

/// Texto nos dois idiomas, lado a lado no código: o português primeiro, como foi escrito,
/// e o inglês britânico da especificação Horizonte.
@inline(__always)
func tr(_ portuguese: String, _ english: String) -> String {
    AppLanguage.current == .english ? english : portuguese
}
