import XCTest
@testable import Mare

/// Versões do Maré (decisão de 12/12): versoes.json no pacote, notas uma vez por versão maior.
final class VersoesTests: XCTestCase {
    override func tearDown() {
        AppLanguage.current = .portuguese
        super.tearDown()
    }

    func testCatalogComesWithTheAppAndHasArpoador() throws {
        let catalog = VersionCatalog.load()
        let arpoador = try XCTUnwrap(catalog.major(1))
        XCTAssertEqual(arpoador.nome, "Arpoador")
        XCTAssertEqual(arpoador.title, "1 · Arpoador")
        XCTAssertEqual(arpoador.opening?.versao, "1.0")
        XCTAssertFalse(arpoador.opening?.itens.isEmpty ?? true)
        XCTAssertNotNil(arpoador.icone.image(smooth: false), "O ícone com textura precisa estar no pacote.")
        XCTAssertNotNil(arpoador.icone.image(smooth: true), "O ícone liso precisa estar no pacote.")
        XCTAssertEqual(AppVersion.major, 1, "O pacote está na versão maior 1.")
    }

    func testNotesOpenOnceAfterAMajorVersion() throws {
        let suite = "VersoesTests.\(UUID().uuidString)"
        let defaults = try XCTUnwrap(UserDefaults(suiteName: suite))
        defer { defaults.removePersistentDomain(forName: suite) }
        let catalog = VersionCatalog.load()

        XCTAssertTrue(ReleaseNotesGate.shouldShow(currentMajor: 1, catalog: catalog, defaults: defaults))
        ReleaseNotesGate.markSeen(currentMajor: 1, defaults: defaults)
        XCTAssertFalse(ReleaseNotesGate.shouldShow(currentMajor: 1, catalog: catalog, defaults: defaults))
        XCTAssertFalse(ReleaseNotesGate.shouldShow(currentMajor: 2, catalog: catalog, defaults: defaults),
                       "Sem a versão 2 no catálogo, nada abre.")
        XCTAssertFalse(ReleaseNotesGate.shouldShow(currentMajor: 0, catalog: catalog, defaults: defaults))
    }

    func testLabelsDatesAndOrderInBothLanguages() throws {
        let json = """
        {"versoes":[{"maior":1,"nome":"Arpoador","cidade":"Rio de Janeiro","data":"2026-12-12",
        "frase":{"pt":"Frase","en":"Phrase"},
        "icone":{"svg":"a.svg","liso":"b.svg","png":"a.png","liso_png":"b.png","claro":"#F3B48B","escuro":"#2B2553","textura":"granito"},
        "lancamentos":[
          {"versao":"1.0","data":"2026-12-12","itens":[{"tipo":"novo","pt":"Novo item","en":"New item"}]},
          {"versao":"1.10","data":"2027-03-01","itens":[{"tipo":"corrigido","pt":"Conserto","en":"Fix","em":"1.10.1"}]},
          {"versao":"1.9","data":"2027-02-01","itens":[{"tipo":"mudou","pt":"Mudança","en":"Change"}]}
        ]}]}
        """
        let catalog = try VersionCatalog.decode(Data(json.utf8))
        let version = try XCTUnwrap(catalog.major(1))
        XCTAssertEqual(version.releasesNewestFirst.map(\.versao), ["1.10", "1.9", "1.0"])
        XCTAssertEqual(version.opening?.versao, "1.0")

        let fix = try XCTUnwrap(version.lancamentos[1].itens.first)
        XCTAssertEqual(fix.label, "Corrigido em 1.10.1")
        XCTAssertEqual(version.frase.text, "Frase")
        XCTAssertEqual(VersionDates.long("2026-12-12"), "12 de dezembro de 2026")

        AppLanguage.current = .english
        XCTAssertEqual(fix.label, "Fixed in 1.10.1")
        XCTAssertEqual(version.lancamentos[2].itens.first?.label, "Changed")
        XCTAssertEqual(version.frase.text, "Phrase")
        XCTAssertEqual(VersionDates.long("2026-12-12"), "12 December 2026")
    }
}
