import XCTest
@testable import Mare

/// Interface Horizonte (especificação de 12/12): idiomas, textos da linha, faxina e Baixar tudo.
final class HorizonteTests: XCTestCase {
    override func tearDown() {
        AppLanguage.current = .portuguese
        super.tearDown()
    }

    func testLanguageFollowsTheSystemAndFallsBackToPortuguese() {
        XCTAssertEqual(AppLanguage.resolve(preferred: ["en-GB"]), .portuguese, "Nos testes o padrão é português.")
        AppLanguage.current = .english
        XCTAssertEqual(tr("Chegando", "Arriving"), "Arriving")
        AppLanguage.current = .portuguese
        XCTAssertEqual(tr("Chegando", "Arriving"), "Chegando")
    }

    func testNumbersUseTheLanguageLocale() {
        XCTAssertEqual(Formatters.ratioShort(0.42), "0,42")
        XCTAssertEqual(Formatters.ratioShort(1.234), "1,2")
        XCTAssertEqual(Formatters.megabytesPerSecond(12_400_000), "12,4")
        XCTAssertEqual(Formatters.megabytesPerSecond(0), "0")
        XCTAssertEqual(Formatters.percent(0.999), "99%")
        AppLanguage.current = .english
        XCTAssertEqual(Formatters.ratioShort(0.42), "0.42")
        XCTAssertEqual(Formatters.megabytesPerSecond(12_400_000), "12.4")
    }

    @MainActor
    func testRowTextInBothLanguages() throws {
        let ready = try torrent(.seeding, completed: true, sent: 318_000_000, ratio: 0.42, total: 756_000_000)
        XCTAssertEqual(RowText.number(ready).text, "0,42")
        XCTAssertEqual(RowText.detail(ready, error: nil, source: nil), "devolveu 318 MB · falta 438 MB")
        AppLanguage.current = .english
        XCTAssertEqual(RowText.number(ready).text, "0.42")
        XCTAssertEqual(RowText.detail(ready, error: nil, source: nil), "gave back 318 MB · 438 MB to go")

        let returned = try torrent(.seeding, completed: true, sent: 800_000_000, ratio: 1.06, total: 756_000_000, returned: true)
        XCTAssertEqual(RowText.detail(returned, error: nil, source: nil), "gave back 800 MB · seeding")
    }

    func testDownloadAllRequestCarriesSelectAll() throws {
        let request = UpdateFilesRequest(files: [], savePath: "/tmp", selectAll: true)
        let json = try JSONSerialization.jsonObject(with: JSONEncoder().encode(request)) as? [String: Any]
        XCTAssertEqual(json?["selectAll"] as? Bool, true)
        let plain = try JSONSerialization.jsonObject(with: JSONEncoder().encode(UpdateFilesRequest(files: []))) as? [String: Any]
        XCTAssertNil(plain?["selectAll"])
    }

    func testCleanupButtonsDecideForEveryTickedItem() throws {
        let first = try torrent(.seeding, completed: true, sent: 1, ratio: 1.2, total: 1_000, returned: true)
        let second = try torrent(.seeding, completed: true, sent: 1, ratio: 1.5, total: 2_000, returned: true)
        var plan = CleanupPlan(torrents: [first, second])
        plan.entries[1].included = false
        plan.setDeleteFiles(true)
        XCTAssertEqual(plan.actions.map(\.deleteFiles), [true])
        XCTAssertEqual(plan.actions.map(\.torrent.id), [first.id])
        plan.setDeleteFiles(false)
        XCTAssertEqual(plan.actions.map(\.deleteFiles), [false])
    }

    func testAppearanceChoiceDefaultsToSystem() {
        let defaults = UserDefaults(suiteName: "horizonte-\(UUID().uuidString)")!
        XCTAssertEqual(AppearanceChoice.stored(in: defaults), .system)
        defaults.set("light", forKey: AppearanceChoice.defaultsKey)
        XCTAssertEqual(AppearanceChoice.stored(in: defaults), .light)
    }

    private func torrent(
        _ status: TorrentStatus,
        completed: Bool,
        sent: Int64,
        ratio: Double,
        total: Int64,
        returned: Bool = false
    ) throws -> Torrent {
        let data = try JSONSerialization.data(withJSONObject: [
            "infoHash": UUID().uuidString, "name": "Amostra", "status": status.rawValue,
            "isCompleted": completed, "progress": completed ? 1.0 : 0.0, "totalBytes": total,
            "downloadedBytes": total, "downloadSpeed": 0, "uploadSpeed": 0, "activePeers": 0,
            "totalPeers": 0, "savePath": "/tmp", "addedAt": "2026-12-05T15:00:00Z", "hasMetadata": true,
            "returned": returned, "sentBytes": sent, "ratio": ratio, "files": [],
        ])
        return try JSONDecoder().decode(Torrent.self, from: data)
    }
}
