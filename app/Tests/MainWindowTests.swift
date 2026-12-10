import AppKit
import os
import XCTest
@testable import Mare

final class MainWindowTests: XCTestCase {
    func testCycleStagesAreDisjointAndCoverEveryCase() throws {
        let examples: [(TorrentStatus, Bool, Bool, SidebarFilter)] = [
            (.metadata, false, false, .arriving),
            (.metadata, false, true, .arriving),
            (.downloading, false, false, .arriving),
            (.downloading, false, true, .arriving), // devolvido que voltou a baixar
            (.paused, false, false, .arriving), // pausado incompleto
            (.paused, false, true, .arriving),
            (.verifying, false, false, .arriving),
            (.verifying, true, false, .arriving),
            (.error, false, false, .arriving),
            (.seeding, true, false, .ready),
            (.paused, true, false, .ready), // pausado completo ainda não devolvido
            (.error, true, false, .ready),
            (.seeding, true, true, .returned),
            (.paused, true, true, .returned), // pausado completo já devolvido
            (.error, true, true, .returned),
        ]
        let stageFilters = SidebarFilter.allCases.filter { $0 != .all }
        let torrents = try examples.map { status, completed, returned, expected in
            let item = try torrent(status, isCompleted: completed, returned: returned)
            XCTAssertTrue(SidebarFilter.all.matches(item))
            XCTAssertEqual(
                stageFilters.filter { $0.matches(item) },
                [expected],
                "\(status.rawValue), completo: \(completed), devolvido: \(returned)"
            )
            return item
        }
        let counts = SidebarFilter.counts(in: torrents)
        XCTAssertEqual(counts, [.all: 15, .arriving: 9, .ready: 3, .returned: 3])
        for filter in SidebarFilter.allCases {
            XCTAssertEqual(torrents.filter(filter.matches).count, counts[filter])
        }
    }

    func testMoonPhaseGeometryAcrossRatios() {
        let rect = CGRect(x: 0, y: 0, width: 14, height: 14)
        let center = CGPoint(x: 7, y: 7)

        // r = 0: nada aceso
        let phase0 = MoonPhaseShape(ratio: 0).path(in: rect)
        XCTAssertTrue(phase0.isEmpty)

        // r = 0,18: crescente fina à direita, terminador em x = 7 + 7 * 0,64 = 11,48
        let phase018 = MoonPhaseShape(ratio: 0.18).path(in: rect)
        XCTAssertFalse(phase018.isEmpty)
        XCTAssertFalse(phase018.contains(CGPoint(x: 10.5, y: center.y)))
        XCTAssertTrue(phase018.contains(CGPoint(x: 12.5, y: center.y)))

        // r = 0,42: crescente quase cheia à direita, terminador em x = 7 + 7 * 0,16 = 8,12
        let phase042 = MoonPhaseShape(ratio: 0.42).path(in: rect)
        XCTAssertFalse(phase042.contains(CGPoint(x: 7.5, y: center.y)))
        XCTAssertTrue(phase042.contains(CGPoint(x: 9.5, y: center.y)))

        // r = 0,5: meia lua exata à direita
        let phase05 = MoonPhaseShape(ratio: 0.5).path(in: rect)
        XCTAssertFalse(phase05.contains(CGPoint(x: 6.2, y: center.y)))
        XCTAssertTrue(phase05.contains(CGPoint(x: 7.8, y: center.y)))

        // r = 0,75: gibosa curvada para a esquerda, terminador em x = 7 - 3,5 = 3,5
        let phase075 = MoonPhaseShape(ratio: 0.75).path(in: rect)
        XCTAssertFalse(phase075.contains(CGPoint(x: 2.0, y: center.y)))
        XCTAssertTrue(phase075.contains(CGPoint(x: 5.0, y: center.y)))
        XCTAssertTrue(phase075.contains(CGPoint(x: 11.0, y: center.y)))

        // r = 1: lua cheia
        let phase1 = MoonPhaseShape(ratio: 1).path(in: rect)
        XCTAssertTrue(phase1.contains(CGPoint(x: 2.0, y: center.y)))
        XCTAssertTrue(phase1.contains(CGPoint(x: 7.0, y: center.y)))
        XCTAssertTrue(phase1.contains(CGPoint(x: 12.0, y: center.y)))
    }

    func testWaterlineCurveMapsBandsAndHolesToZero() {
        var bands: [SpeedHistory.Band?] = Array(repeating: nil, count: 60)
        bands[10] = SpeedHistory.Band(downloadSpeed: 128_000, uploadSpeed: 32_000)
        bands[59] = SpeedHistory.Band(downloadSpeed: 64_000, uploadSpeed: 64_000)

        let curve = WaterlineCurve(bands: bands)
        XCTAssertEqual(curve.downloadNormalized.count, 60)
        XCTAssertEqual(curve.uploadNormalized.count, 60)
        XCTAssertEqual(curve.downloadNormalized[0], 0, accuracy: 0.0001)
        XCTAssertEqual(curve.downloadNormalized[10], 1.0, accuracy: 0.0001)
        XCTAssertEqual(curve.downloadNormalized[11], 0, accuracy: 0.0001)
        XCTAssertEqual(curve.downloadNormalized[59], 0.5, accuracy: 0.0001)
        XCTAssertEqual(curve.uploadNormalized[10], 0.5, accuracy: 0.0001)
        XCTAssertEqual(curve.uploadNormalized[59], 1.0, accuracy: 0.0001)

        let downPoints = curve.points(
            values: curve.downloadNormalized,
            width: 600,
            baseline: 23,
            amplitude: 37,
            upward: false
        )
        XCTAssertEqual(downPoints.count, 60)
        XCTAssertEqual(downPoints[0].x, 5, accuracy: 0.001)
        XCTAssertEqual(downPoints[0].y, 23, accuracy: 0.001)
        XCTAssertEqual(downPoints[10].x, 105, accuracy: 0.001)
        XCTAssertEqual(downPoints[10].y, 60, accuracy: 0.001)
        XCTAssertEqual(downPoints[11].y, 23, accuracy: 0.001)

        let upPoints = curve.points(
            values: curve.uploadNormalized,
            width: 600,
            baseline: 22,
            amplitude: 22,
            upward: true
        )
        XCTAssertEqual(upPoints[59].x, 595, accuracy: 0.001)
        XCTAssertEqual(upPoints[59].y, 0, accuracy: 0.001)
        XCTAssertEqual(upPoints[58].y, 22, accuracy: 0.001)
    }

    @MainActor
    func testChartAutoAdvanceStopsOnceHistoryEmpties() async throws {
        let start = Date(timeIntervalSince1970: 1_765_000_005)
        let current = OSAllocatedUnfairLock<Date>(initialState: start)
        let wakeups = OSAllocatedUnfairLock<Int>(initialState: 0)

        let store = TorrentStore(
            windowVisible: true,
            clock: { current.withLock { $0 } },
            sleepDuration: { _ in
                wakeups.withLock { $0 += 1 }
                current.withLock { $0 = $0.addingTimeInterval(300) }
                try await Task.sleep(for: .milliseconds(5))
            }
        )

        let sample = SpeedSample(
            timestamp: start.formatted(.iso8601),
            downloadSpeed: 200_000,
            uploadSpeed: 50_000
        )
        store.seedSpeedHistoryForTesting([sample], now: start)
        XCTAssertTrue(store.isChartAdvanceActive)
        XCTAssertNotNil(store.chartBands[59])

        let deadline = ContinuousClock.now + .seconds(2)
        while store.isChartAdvanceActive, ContinuousClock.now < deadline {
            try await Task.sleep(for: .milliseconds(10))
        }

        XCTAssertFalse(store.isChartAdvanceActive)
        XCTAssertTrue(store.chartBands.allSatisfy { $0 == nil })
        let countAfterEmpty = wakeups.withLock { $0 }
        XCTAssertGreaterThanOrEqual(countAfterEmpty, 2)
        try await Task.sleep(for: .milliseconds(50))
        XCTAssertEqual(wakeups.withLock { $0 }, countAfterEmpty)
    }

    @MainActor
    func testChartAdvanceSurvivesFastCloseAndReopen() async throws {
        let start = Date(timeIntervalSince1970: 1_765_000_005)
        let sleepers = OSAllocatedUnfairLock<(now: Int, peak: Int)>(initialState: (0, 0))

        let store = TorrentStore(
            windowVisible: true,
            clock: { start },
            sleepDuration: { _ in
                sleepers.withLock { $0.now += 1; $0.peak = max($0.peak, $0.now) }
                defer { sleepers.withLock { $0.now -= 1 } }
                try await Task.sleep(for: .milliseconds(20))
            }
        )
        let sample = SpeedSample(timestamp: start.formatted(.iso8601), downloadSpeed: 200_000, uploadSpeed: 50_000)
        store.seedSpeedHistoryForTesting([sample], now: start)
        try await Task.sleep(for: .milliseconds(5))

        // Fecha e reabre no mesmo instante; o laço antigo termina depois do novo nascer.
        store.setWindowVisible(false)
        store.setWindowVisible(true)
        try await Task.sleep(for: .milliseconds(40))
        sleepers.withLock { $0.peak = $0.now }
        store.seedSpeedHistoryForTesting([sample], now: start)
        try await Task.sleep(for: .milliseconds(80))

        XCTAssertTrue(store.isChartAdvanceActive)
        XCTAssertEqual(sleepers.withLock { $0.peak }, 1)
        store.setWindowVisible(false)
    }

    func testDiskBytesCountsDownloadedFilesOutsideSelection() throws {
        let kept = TorrentFile(index: 0, path: "a.mkv", length: 4_000, completedBytes: 4_000,
                               progress: 1, selected: true, priority: nil)
        let unselected = TorrentFile(index: 1, path: "b.mkv", length: 3_000, completedBytes: 3_000,
                                     progress: 1, selected: false, priority: nil)
        let item = try torrent(.seeding, isCompleted: true, returned: true, files: [kept, unselected])
        XCTAssertEqual(item.diskBytes, 7_000)
        let section = CycleSection(stage: .returned, torrents: [item])
        XCTAssertTrue(section.summaryText.hasSuffix("no disco"))
        XCTAssertEqual(CleanupPlan(torrents: [item]).entries.count, 1)
        var plan = CleanupPlan(torrents: [item])
        plan.entries[0].deleteFiles = true
        XCTAssertEqual(plan.freedBytes, 7_000)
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
        XCTAssertTrue(selected.isEmpty)
        XCTAssertEqual(opened.map(\.standardizedFileURL.path), [folder.standardizedFileURL.path])

        // Destino que ainda não existe: abre a pasta existente mais próxima (decisão de 10/12).
        let missing = try torrent(.downloading, savePath: folder.appendingPathComponent("Séries/Nova").path, files: [file])
        opened.removeAll()
        TorrentLocation.reveal(missing, select: { selected = $0 }, open: { opened.append($0) })
        XCTAssertTrue(selected.isEmpty)
        XCTAssertEqual(opened.map(\.standardizedFileURL.path), [folder.standardizedFileURL.path])
        XCTAssertTrue(TorrentLocation.revealHelp(missing).hasSuffix(", onde ele vai ficar"))
        opened.removeAll()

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
        XCTAssertEqual(offline.explanation, "O disco “Acervo” foi desconectado. Conecte o disco de novo, ou mostre onde a pasta está agora.")

        let folder = TorrentErrorText(error: TorrentError(code: .missingFolder, message: ""), savePath: "/tmp/Pasta")
        XCTAssertEqual(folder.short, "Pasta não encontrada")
        XCTAssertEqual(folder.explanation, "A pasta “Pasta” não está mais onde estava. Mostre onde ela está agora, ou crie a pasta de novo e tente de novo.")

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
        _ status: TorrentStatus,
        isCompleted: Bool = false,
        returned: Bool = false,
        savePath: String = "/tmp",
        files: [TorrentFile] = []
    ) throws -> Torrent {
        let encodedFiles = try JSONSerialization.jsonObject(with: JSONEncoder().encode(files))
        let data = try JSONSerialization.data(withJSONObject: [
            "infoHash": UUID().uuidString, "name": "Amostra", "status": status.rawValue,
            "isCompleted": isCompleted, "progress": isCompleted ? 1.0 : 0.0, "totalBytes": 0, "downloadedBytes": 0,
            "downloadSpeed": 0, "uploadSpeed": 0, "activePeers": 0, "totalPeers": 0,
            "savePath": savePath, "addedAt": "2026-12-05T15:00:00Z", "hasMetadata": true,
            "returned": returned, "files": encodedFiles,
        ])
        return try JSONDecoder().decode(Torrent.self, from: data)
    }
}
