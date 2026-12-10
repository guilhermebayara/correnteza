import AppKit
import XCTest
@testable import Mare

final class Etapa3Tests: XCTestCase {
    // MARK: - Folha de escolha

    func testFileChoicePlanGroupsByFirstFolderAndStartsAllSelected() {
        let plan = FileChoicePlan(files: [
            file(0, "Disco 2/02.flac", 200),
            file(1, "capa.jpg", 10),
            file(2, "Disco 1/01.flac", 100),
            file(3, "Disco 1/02.flac", 100),
        ])
        XCTAssertEqual(plan.loose.map(\.index), [1])
        XCTAssertEqual(plan.groups.map(\.name), ["Disco 1", "Disco 2"])
        XCTAssertEqual(plan.groups[0].entries.map(\.index), [2, 3])
        XCTAssertEqual(plan.selectedCount, 4)
        XCTAssertEqual(plan.totalBytes, 410)
        // Só o primeiro grupo abre; os outros começam recolhidos.
        XCTAssertEqual(plan.collapsed, ["Disco 2"])
    }

    func testFileChoicePlanGroupMarkHasThreeStates() {
        var plan = FileChoicePlan(files: [
            file(0, "Disco 1/01.flac", 100),
            file(1, "Disco 1/02.flac", 300),
        ])
        let group = plan.groups[0]
        XCTAssertEqual(plan.mark(group), .all)
        XCTAssertEqual(plan.summary(group), "2 de 2 · \(Formatters.bytes(400))")

        plan.toggle(file: 1)
        XCTAssertEqual(plan.mark(group), .some)
        XCTAssertEqual(plan.summary(group), "1 de 2 · \(Formatters.bytes(100))")

        // Parcial marca tudo; inteiro desmarca tudo.
        plan.toggle(group)
        XCTAssertEqual(plan.mark(group), .all)
        plan.toggle(group)
        XCTAssertEqual(plan.mark(group), .none)
        XCTAssertEqual(plan.summary(group), "0 de 2 · \(Formatters.bytes(400))")
        XCTAssertEqual(plan.selectedBytes, 0)

        plan.markAll()
        XCTAssertEqual(plan.willDownloadText, "2 arquivos, \(Formatters.bytes(400))")
        plan.markNone()
        plan.toggle(file: 0)
        XCTAssertEqual(plan.willDownloadText, "1 arquivo, \(Formatters.bytes(100))")
    }

    func testChoiceRequestSendsSheetOrderAndOnlyAChangedFolder() throws {
        let files = [
            file(0, "Disco 1/10.flac", 10),
            file(1, "capa.jpg", 1),
            file(2, "Disco 1/2.flac", 10),
        ]
        let plan = FileChoicePlan(files: files)
        // Solto antes da pasta, e "2" antes de "10", como o Finder mostra.
        XCTAssertEqual(plan.displayOrder, [1, 2, 0])

        let torrent = try decodedTorrent(savePath: "/tmp/Downloads", files: files)
        let same = TorrentStore.choiceRequest(torrent, selected: [0, 2], savePath: "/tmp/Downloads", sequential: true, order: plan.displayOrder)
        XCTAssertNil(same.savePath)
        XCTAssertEqual(same.sequential, true)
        XCTAssertEqual(same.order, [1, 2, 0])
        XCTAssertEqual(same.files.map(\.selected), [true, false, true])
        let json = try XCTUnwrap(String(data: JSONEncoder().encode(same), encoding: .utf8))
        XCTAssertFalse(json.contains("savePath"))

        let moved = TorrentStore.choiceRequest(torrent, selected: [1], savePath: "/tmp/Séries", sequential: false, order: plan.displayOrder)
        XCTAssertEqual(moved.savePath, "/tmp/Séries")
        XCTAssertEqual(moved.sequential, false)
    }

    // MARK: - Cmd-V e link

    func testPasteShortcutReadsOnlyTheGivenPasteboard() {
        let pasteboard = NSPasteboard(name: NSPasteboard.Name("mare.test.\(UUID().uuidString)"))
        defer { pasteboard.releaseGlobally() }

        pasteboard.clearContents()
        pasteboard.setString("  magnet:?xt=urn:btih:abc&dn=Amostra \n", forType: .string)
        XCTAssertEqual(PasteShortcut.magnet(in: pasteboard), "magnet:?xt=urn:btih:abc&dn=Amostra")

        pasteboard.clearContents()
        pasteboard.setString("https://example.com/arquivo.torrent", forType: .string)
        XCTAssertNil(PasteShortcut.magnet(in: pasteboard))

        pasteboard.clearContents()
        XCTAssertNil(PasteShortcut.magnet(in: pasteboard))
    }

    func testMagnetRecognitionIgnoresCaseAndRejectsOtherText() {
        XCTAssertTrue(AddLinkSheet.isMagnet("MAGNET:?xt=urn:btih:abc"))
        XCTAssertFalse(AddLinkSheet.isMagnet("texto qualquer"))
        XCTAssertFalse(AddLinkSheet.isMagnet(""))
    }

    func testAddLinkSheetSourceNeverReadsTheGeneralPasteboard() throws {
        let source = try String(contentsOf: sourceURL("Views/AddSheet.swift"), encoding: .utf8)
        let linkSheet = try XCTUnwrap(source.range(of: "struct AddLinkSheet"))
        let rest = source[linkSheet.lowerBound...]
        let end = rest.range(of: "\nenum PasteShortcut")?.lowerBound ?? rest.endIndex
        XCTAssertFalse(rest[..<end].contains("NSPasteboard"), "A folha do link não pode ler a área de transferência sozinha.")
    }

    // MARK: - Arrastar

    func testDroppedItemNamesFileAndMagnet() {
        XCTAssertEqual(DroppedItem.torrentFile(URL(fileURLWithPath: "/tmp/Album.torrent")).displayName, "Album.torrent")
        XCTAssertEqual(DroppedItem.magnet("magnet:?xt=urn:btih:abc&dn=Meu%20Disco").displayName, "Meu Disco")
    }

    // MARK: - Pasta vigiada

    @MainActor
    func testWatchFolderAddsNewTorrentOnceAndSendsItToTrash() async throws {
        let folder = try temporaryFolder()
        let defaults = try XCTUnwrap(UserDefaults(suiteName: "mare.test.\(UUID().uuidString)"))
        let old = folder.appendingPathComponent("antigo.torrent")
        try Data("a".utf8).write(to: old)

        let bin = try temporaryFolder()
        var added: [String] = []
        let watcher = WatchFolder(
            defaults: defaults,
            defaultPath: folder.path,
            trash: { url in
                try FileManager.default.moveItem(at: url, to: bin.appendingPathComponent(url.lastPathComponent))
            },
            add: { url in
                added.append(url.lastPathComponent)
                return true
            }
        )
        watcher.enabled = true
        await settle()
        XCTAssertEqual(added, [], "O que já estava na pasta ao ligar não entra.")

        try Data("b".utf8).write(to: folder.appendingPathComponent("novo.torrent"))
        try Data("c".utf8).write(to: folder.appendingPathComponent("leia.txt"))
        watcher.scan()
        await settle()
        watcher.scan()
        await settle()

        XCTAssertEqual(added, ["novo.torrent"])
        XCTAssertEqual(try FileManager.default.contentsOfDirectory(atPath: bin.path), ["novo.torrent"])
        XCTAssertTrue(FileManager.default.fileExists(atPath: old.path))
        watcher.stop()
    }

    @MainActor
    func testWatchFolderRetriesWhenEngineIsNotReadyAndMovesToSubfolder() async throws {
        let folder = try temporaryFolder()
        let defaults = try XCTUnwrap(UserDefaults(suiteName: "mare.test.\(UUID().uuidString)"))
        var ready = false
        var attempts = 0
        let watcher = WatchFolder(defaults: defaults, defaultPath: folder.path, trash: { _ in XCTFail("Não devia ir para a Lixeira") }) { _ in
            attempts += 1
            return ready
        }
        watcher.afterAdd = .subfolder
        watcher.enabled = true
        let file = folder.appendingPathComponent("disco.torrent")
        try Data("x".utf8).write(to: file)

        watcher.scan()
        await settle()
        // O aviso do FSEvents pode somar uma tentativa; o que importa é que nada saiu da pasta.
        XCTAssertGreaterThanOrEqual(attempts, 1)
        let failedAttempts = attempts
        XCTAssertTrue(FileManager.default.fileExists(atPath: file.path))

        ready = true
        watcher.scan()
        await settle()
        XCTAssertGreaterThan(attempts, failedAttempts)
        let moved = folder.appendingPathComponent("Adicionados/disco.torrent")
        XCTAssertTrue(FileManager.default.fileExists(atPath: moved.path))
        XCTAssertFalse(FileManager.default.fileExists(atPath: file.path))
        watcher.stop()
    }

    func testWatchFolderFreeNameNeverOverwrites() throws {
        let folder = try temporaryFolder()
        try Data().write(to: folder.appendingPathComponent("disco.torrent"))
        XCTAssertEqual(WatchFolder.freeName(for: "disco.torrent", in: folder).lastPathComponent, "disco 2.torrent")
        XCTAssertEqual(WatchFolder.freeName(for: "outro.torrent", in: folder).lastPathComponent, "outro.torrent")
    }

    // MARK: - Ajuda

    private func file(_ index: Int, _ path: String, _ length: Int64) -> TorrentFile {
        TorrentFile(index: index, path: path, length: length, completedBytes: 0, progress: 0, selected: true, priority: nil)
    }

    private func decodedTorrent(savePath: String, files: [TorrentFile]) throws -> Torrent {
        let encodedFiles = try JSONSerialization.jsonObject(with: JSONEncoder().encode(files))
        let data = try JSONSerialization.data(withJSONObject: [
            "infoHash": UUID().uuidString, "name": "Amostra", "status": "awaiting_selection",
            "isCompleted": false, "progress": 0.0, "totalBytes": 0, "downloadedBytes": 0,
            "downloadSpeed": 0, "uploadSpeed": 0, "activePeers": 0, "totalPeers": 0,
            "savePath": savePath, "addedAt": "2026-12-10T15:00:00Z", "hasMetadata": true,
            "awaitingSelection": true, "files": encodedFiles,
        ])
        return try JSONDecoder().decode(Torrent.self, from: data)
    }

    private func temporaryFolder() throws -> URL {
        let url = FileManager.default.temporaryDirectory.appendingPathComponent("mare-etapa3-\(UUID().uuidString)", isDirectory: true)
        try FileManager.default.createDirectory(at: url, withIntermediateDirectories: true)
        addTeardownBlock { try? FileManager.default.removeItem(at: url) }
        return url
    }

    private func sourceURL(_ relative: String) -> URL {
        URL(fileURLWithPath: #filePath)
            .deletingLastPathComponent()
            .deletingLastPathComponent()
            .appendingPathComponent("Sources/\(relative)")
    }

    @MainActor
    private func settle() async {
        for _ in 0..<20 { await Task.yield() }
        try? await Task.sleep(for: .milliseconds(100))
    }
}
