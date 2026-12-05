import AppKit
import XCTest
@testable import Correnteza

final class MainWindowTests: XCTestCase {
    func testStateFiltersAreDisjoint() throws {
        let examples: [(TorrentStatus, Bool, SidebarFilter?)] = [
            (.metadata, false, .downloading), (.metadata, true, .downloading),
            (.downloading, false, .downloading), (.downloading, true, .downloading),
            (.seeding, false, .seeding), (.seeding, true, .returned),
            (.paused, false, .paused), (.paused, true, .paused),
            (.verifying, false, nil), (.verifying, true, nil),
            (.error, false, nil), (.error, true, nil),
        ]
        let stateFilters = SidebarFilter.allCases.filter { $0 != .all }
        let torrents = try examples.map { status, returned, expected in
            let item = try torrent(status, returned: returned)
            XCTAssertTrue(SidebarFilter.all.matches(item))
            XCTAssertEqual(stateFilters.filter { $0.matches(item) }, expected.map { [$0] } ?? [],
                           "\(status.rawValue), devolvido: \(returned)")
            return item
        }
        let counts = SidebarFilter.counts(in: torrents)
        XCTAssertEqual(counts, [.all: 12, .downloading: 4, .seeding: 1, .returned: 1, .paused: 2])
        for filter in SidebarFilter.allCases {
            XCTAssertEqual(torrents.filter(filter.matches).count, counts[filter])
        }
    }

    func testSpeedLimitInBrazilianNotation() throws {
        for value in ["Sem limite", "  ", "0"] {
            XCTAssertEqual(try SpeedLimit.parse(value), 0)
        }
        XCTAssertEqual(try SpeedLimit.parse("2 MB/s"), 2_000_000)
        XCTAssertEqual(try SpeedLimit.parse("500 KB/s"), 500_000)
        XCTAssertEqual(try SpeedLimit.parse("2"), 2_000_000)
        XCTAssertEqual(try SpeedLimit.parse("0,032 MB/s"), 32_000)
        XCTAssertEqual(try SpeedLimit.parse("1 GB/s"), 1_000_000_000)
        XCTAssertEqual(SpeedLimit.fieldText(64_000), "64 KB/s")
        XCTAssertEqual(Formatters.speed(12_400_000), "12,4 MB/s")
        XCTAssertThrowsError(try SpeedLimit.parse("1,01 GB/s")) {
            XCTAssertEqual($0.localizedDescription, "O máximo é 1 GB/s")
        }
    }

    func testSpeedBandsUseTimeAndPreserveHoles() throws {
        var history = SpeedHistory()
        let first = SpeedSample(timestamp: "2026-12-05T15:00:01Z", downloadSpeed: 10, uploadSpeed: 40)
        XCTAssertTrue(history.append(first))
        XCTAssertFalse(history.append(first))
        XCTAssertTrue(history.append(SpeedSample(timestamp: "2026-12-05T15:00:09Z", downloadSpeed: 30, uploadSpeed: 20)))
        XCTAssertTrue(history.append(SpeedSample(timestamp: "2026-12-05T15:00:21Z", downloadSpeed: 60, uploadSpeed: 70)))
        XCTAssertEqual(history.bands.count, 60)
        XCTAssertNil(history.bands[56])
        XCTAssertEqual(history.bands[57], SpeedHistory.Band(downloadSpeed: 20, uploadSpeed: 30))
        XCTAssertNil(history.bands[58])
        XCTAssertEqual(history.bands[59], SpeedHistory.Band(downloadSpeed: 60, uploadSpeed: 70))

        let reopening = try Date.ISO8601FormatStyle().parse("2026-12-05T15:00:35Z")
        history.advance(to: reopening)
        XCTAssertEqual(history.bands[58], SpeedHistory.Band(downloadSpeed: 60, uploadSpeed: 70))
        XCTAssertNil(history.bands[59])
        history.advance(to: reopening.addingTimeInterval(600))
        XCTAssertTrue(history.bands.allSatisfy { $0 == nil })
    }

    func testSpeedBandsReplaceASecondAndExpireOnlyOlderBands() {
        var history = SpeedHistory()
        XCTAssertTrue(history.append(SpeedSample(timestamp: "2026-12-05T15:00:01Z", downloadSpeed: 10, uploadSpeed: 40)))
        XCTAssertTrue(history.append(SpeedSample(timestamp: "2026-12-05T15:00:01.500Z", downloadSpeed: 30, uploadSpeed: 20)))
        XCTAssertTrue(history.append(SpeedSample(timestamp: "2026-12-05T15:00:09Z", downloadSpeed: 50, uploadSpeed: 60)))
        let secondBand = SpeedSample(timestamp: "2026-12-05T15:00:11Z", downloadSpeed: 80, uploadSpeed: 90)
        XCTAssertTrue(history.append(secondBand))
        XCTAssertEqual(history.bands[58], SpeedHistory.Band(downloadSpeed: 40, uploadSpeed: 40))
        XCTAssertFalse(history.advance(to: "2026-12-05T15:00:19Z"))
        XCTAssertTrue(history.advance(to: "2026-12-05T15:10:00Z"))
        XCTAssertEqual(history.bands[0], SpeedHistory.Band(downloadSpeed: 80, uploadSpeed: 90))
        XCTAssertEqual(history.bands.compactMap { $0 }.count, 1)
        XCTAssertFalse(history.append(SpeedSample(timestamp: "2026-12-05T15:00:09Z", downloadSpeed: 50, uploadSpeed: 60)))
    }

    @MainActor
    func testFinderSelectsDestinationWhenTargetHasNotBeenDownloaded() throws {
        let folder = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString, isDirectory: true)
        try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: false)
        defer { try? FileManager.default.removeItem(at: folder) }
        let file = TorrentFile(index: 0, path: "Amostra", length: 32, completedBytes: 0,
                               progress: 0, selected: true, priority: .normal)
        let item = try torrent(.downloading, savePath: folder.path, files: [file])

        var selected: [URL] = []
        var opened: [URL] = []
        TorrentLocation.reveal(item, select: { selected = $0 }, open: { opened.append($0) })
        XCTAssertEqual(selected, [folder])
        XCTAssertTrue(opened.isEmpty)

        let target = folder.appendingPathComponent(file.path)
        try Data().write(to: target)
        TorrentLocation.reveal(item, select: { selected = $0 }, open: { opened.append($0) })
        XCTAssertEqual(selected, [target])
        XCTAssertTrue(opened.isEmpty)
    }

    @MainActor
    func testSelectionSummaryUsesSingularAndPlural() {
        XCTAssertEqual(TorrentSelectionBar.summary(count: 1, totalBytes: 2_000_000), "1 selecionado · 2 MB")
        XCTAssertEqual(TorrentSelectionBar.summary(count: 2, totalBytes: 4_000_000), "2 selecionados · 4 MB")
    }

    @MainActor
    func testTrafficLightsRetainTheNativeWindowInsetAfterLayoutChanges() async throws {
        let window = NSWindow(
            contentRect: NSRect(x: 0, y: 0, width: 1080, height: 680),
            styleMask: [.titled, .closable, .miniaturizable, .resizable, .fullSizeContentView],
            backing: .buffered,
            defer: false
        )
        window.isReleasedWhenClosed = false
        window.titlebarAppearsTransparent = true
        let trafficLights = WindowTrafficLights()
        trafficLights.start(in: window)
        defer {
            trafficLights.stop()
            window.close()
        }

        let types: [NSWindow.ButtonType] = [.closeButton, .miniaturizeButton, .zoomButton]
        let buttons = try types.map { try XCTUnwrap(window.standardWindowButton($0)) }
        for width in [1080, 640] {
            window.setContentSize(NSSize(width: CGFloat(width), height: 680))
            buttons[0].setFrameOrigin(NSPoint(x: 3, y: 3))
            await withCheckedContinuation { (continuation: CheckedContinuation<Void, Never>) in
                DispatchQueue.main.async { continuation.resume() }
            }
            for (button, centerX) in zip(buttons, [24.0, 47.0, 70.0]) {
                let frame = button.convert(button.bounds, to: nil)
                XCTAssertEqual(frame.midX, centerX, accuracy: 0.5)
                XCTAssertEqual(window.frame.height - frame.midY, 21, accuracy: 0.5)
            }
        }
    }

    func testErrorTextForEachCode() {
        let offline = TorrentErrorText(error: TorrentError(code: .volumeOffline, message: ""),
                                       savePath: "/Volumes/Acervo/Pasta")
        XCTAssertEqual(offline.short, "Disco desconectado")
        XCTAssertEqual(offline.explanation, "A pasta dele fica no disco “Acervo”, que não está conectado. Conecte o disco e tente de novo.")

        let folder = TorrentErrorText(error: TorrentError(code: .missingFolder, message: ""), savePath: "/tmp/Pasta")
        XCTAssertEqual(folder.short, "Pasta não encontrada")
        XCTAssertEqual(folder.explanation, "A pasta dele (/tmp/Pasta) não existe mais. Recrie a pasta ou mova os arquivos de volta e tente de novo.")

        let diskError = TorrentError(code: .diskFull, message: "")
        let full = TorrentErrorText(error: diskError, savePath: "/tmp", missingBytes: 2_100_000_000)
        XCTAssertEqual(full.short, "Disco cheio · faltam 2,1 GB")
        XCTAssertEqual(full.explanation, "O disco onde ele baixa ficou sem espaço. Libere espaço e tente de novo.")
        XCTAssertEqual(TorrentErrorText(error: diskError, savePath: "/tmp").short, "Disco cheio")

        let other = TorrentErrorText(error: TorrentError(code: .other, message: "Falha de leitura."), savePath: "/tmp")
        XCTAssertEqual(other.short, "Parou com erro")
        XCTAssertEqual(other.explanation, "Falha de leitura.")
    }

    private func torrent(
        _ status: TorrentStatus, returned: Bool = false, savePath: String = "/tmp", files: [TorrentFile] = []
    ) throws -> Torrent {
        let encodedFiles = try JSONSerialization.jsonObject(with: JSONEncoder().encode(files))
        let data = try JSONSerialization.data(withJSONObject: [
            "infoHash": UUID().uuidString, "name": "Amostra", "status": status.rawValue,
            "isCompleted": false, "progress": 0, "totalBytes": 0, "downloadedBytes": 0,
            "downloadSpeed": 0, "uploadSpeed": 0, "activePeers": 0, "totalPeers": 0,
            "savePath": savePath, "addedAt": "2026-12-05T15:00:00Z", "hasMetadata": true,
            "returned": returned, "files": encodedFiles,
        ])
        return try JSONDecoder().decode(Torrent.self, from: data)
    }
}
