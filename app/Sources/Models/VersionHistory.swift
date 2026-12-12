import AppKit
import Foundation

/// Versões do Maré (decisão de 12/12): cada versão maior é uma praia, com ícone próprio,
/// e o app lê tudo de `versoes/versoes.json`, o mesmo conteúdo do CHANGELOG.md, nos dois
/// idiomas. A pasta `versoes/` entra inteira no pacote, nos Recursos.
struct VersionCatalog: Decodable, Sendable {
    let versoes: [MajorVersion]

    /// Lê o catálogo de dentro do pacote. Sem o arquivo, a lista fica vazia e as janelas
    /// de versão não abrem; nada mais depende dele.
    static func load(bundle: Bundle = .main) -> VersionCatalog {
        guard let root = bundle.resourceURL,
              let data = try? Data(contentsOf: root.appendingPathComponent("versoes/versoes.json")),
              let catalog = try? decode(data) else {
            return VersionCatalog(versoes: [])
        }
        return catalog
    }

    static func decode(_ data: Data) throws -> VersionCatalog {
        try JSONDecoder().decode(VersionCatalog.self, from: data)
    }

    /// Da mais nova para a mais antiga, como no CHANGELOG.md.
    var newestFirst: [MajorVersion] { versoes.sorted { $0.maior > $1.maior } }

    func major(_ number: Int) -> MajorVersion? { versoes.first { $0.maior == number } }
}

struct MajorVersion: Decodable, Identifiable, Sendable {
    let maior: Int
    let nome: String
    let cidade: String
    let data: String
    let frase: LocalizedText
    let icone: VersionIcon
    let lancamentos: [VersionRelease]

    var id: Int { maior }

    /// "1 · Arpoador", o título da linha no histórico.
    var title: String { "\(maior) · \(nome)" }

    /// O lançamento que abre a versão maior (1.0), que as notas mostram.
    var opening: VersionRelease? {
        lancamentos.first { $0.versao == "\(maior).0" } ?? lancamentos.first
    }

    /// Da mais nova para a mais antiga.
    var releasesNewestFirst: [VersionRelease] {
        lancamentos.sorted { VersionNumber($0.versao) > VersionNumber($1.versao) }
    }
}

struct LocalizedText: Decodable, Sendable {
    let pt: String
    let en: String

    var text: String { tr(pt, en) }
}

struct VersionIcon: Decodable, Sendable {
    let svg: String
    let liso: String
    let png: String
    let liso_png: String
    let claro: String
    let escuro: String
    let textura: String

    /// Com textura, para 64 pt ou mais. Sem textura, de 32 pt para baixo (decisão de 12/12).
    func image(smooth: Bool, bundle: Bundle = .main) -> NSImage? {
        guard let root = bundle.resourceURL else { return nil }
        return NSImage(contentsOf: root.appendingPathComponent(smooth ? liso_png : png))
    }
}

struct VersionRelease: Decodable, Identifiable, Sendable {
    let versao: String
    let data: String
    let itens: [VersionItem]

    var id: String { versao }
}

struct VersionItem: Decodable, Identifiable, Sendable {
    enum Kind: String, Decodable, Sendable { case novo, mudou, corrigido }

    let tipo: Kind
    let pt: String
    let en: String
    /// Só nas correções: a versão que trouxe o conserto ("1.1.1").
    let em: String?

    var id: String { pt }
    var text: String { tr(pt, en) }

    var label: String {
        switch tipo {
        case .novo: return tr("Novo", "New")
        case .mudou: return tr("Mudou", "Changed")
        case .corrigido:
            guard let em else { return tr("Corrigido", "Fixed") }
            return tr("Corrigido em \(em)", "Fixed in \(em)")
        }
    }
}

/// Número de versão comparável parte a parte ("1.10" vem depois de "1.9").
struct VersionNumber: Comparable, Sendable {
    let parts: [Int]

    init(_ text: String) {
        parts = text.split(separator: ".").map { Int($0) ?? 0 }
    }

    var major: Int { parts.first ?? 0 }

    static func < (lhs: VersionNumber, rhs: VersionNumber) -> Bool {
        let count = max(lhs.parts.count, rhs.parts.count)
        for index in 0..<count {
            let left = index < lhs.parts.count ? lhs.parts[index] : 0
            let right = index < rhs.parts.count ? rhs.parts[index] : 0
            if left != right { return left < right }
        }
        return false
    }
}

enum VersionDates {
    /// "12 de dezembro de 2026" ou "12 December 2026", pelo idioma do app.
    static func long(_ iso: String) -> String {
        let parser = DateFormatter()
        parser.locale = Locale(identifier: "en_US_POSIX")
        parser.timeZone = TimeZone(identifier: "UTC")
        parser.dateFormat = "yyyy-MM-dd"
        guard let date = parser.date(from: iso) else { return iso }
        let formatter = DateFormatter()
        formatter.locale = AppLanguage.current.locale
        formatter.timeZone = TimeZone(identifier: "UTC")
        formatter.dateStyle = .long
        formatter.timeStyle = .none
        return formatter.string(from: date)
    }
}

/// Quando abrir as notas sozinhas: uma vez, na primeira abertura depois de uma versão
/// maior. Menores e correções não abrem nada.
enum ReleaseNotesGate {
    static let defaultsKey = "notasVistasMaior"

    static func shouldShow(currentMajor: Int, catalog: VersionCatalog, defaults: UserDefaults) -> Bool {
        guard currentMajor >= 1, catalog.major(currentMajor) != nil else { return false }
        return defaults.integer(forKey: defaultsKey) < currentMajor
    }

    static func markSeen(currentMajor: Int, defaults: UserDefaults) {
        defaults.set(currentMajor, forKey: defaultsKey)
    }
}

enum AppVersion {
    /// A versão completa do pacote ("1.0.0").
    static var full: String {
        Bundle.main.object(forInfoDictionaryKey: "CFBundleShortVersionString") as? String ?? "0"
    }

    static var major: Int { VersionNumber(full).major }
}
