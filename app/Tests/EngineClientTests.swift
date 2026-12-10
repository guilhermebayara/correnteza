import Foundation
import os
import XCTest
@testable import Mare

final class StubURLProtocol: URLProtocol, @unchecked Sendable {
    typealias Handler = @Sendable (URLRequest) throws -> (HTTPURLResponse, Data)

    private static let lock = OSAllocatedUnfairLock<Handler?>(initialState: nil)

    static func setHandler(_ handler: Handler?) {
        lock.withLock { $0 = handler }
    }

    static func makeSession() -> URLSession {
        let config = URLSessionConfiguration.ephemeral
        config.protocolClasses = [StubURLProtocol.self]
        return URLSession(configuration: config)
    }

    override class func canInit(with request: URLRequest) -> Bool {
        true
    }

    override class func canonicalRequest(for request: URLRequest) -> URLRequest {
        request
    }

    override func startLoading() {
        let handler = Self.lock.withLock { $0 }
        guard let handler else {
            client?.urlProtocol(self, didFailWithError: URLError(.unknown))
            return
        }
        do {
            let (response, data) = try handler(request)
            client?.urlProtocol(self, didReceive: response, cacheStoragePolicy: .notAllowed)
            if !data.isEmpty {
                client?.urlProtocol(self, didLoad: data)
            }
            client?.urlProtocolDidFinishLoading(self)
        } catch {
            client?.urlProtocol(self, didFailWithError: error)
        }
    }

    override func stopLoading() {}
}

final class EngineClientTests: XCTestCase {
    private let baseURL = URL(string: "http://127.0.0.1:49999")!
    private let token = "test-secret-token"

    override func tearDown() {
        StubURLProtocol.setHandler(nil)
        super.tearDown()
    }

    private func makeClient() -> EngineClient {
        EngineClient(baseURL: baseURL, token: token, session: StubURLProtocol.makeSession())
    }

    private static func readBody(_ request: URLRequest) -> Data {
        if let body = request.httpBody {
            return body
        }
        guard let stream = request.httpBodyStream else {
            return Data()
        }
        stream.open()
        defer { stream.close() }
        var data = Data()
        var buffer = [UInt8](repeating: 0, count: 4096)
        while stream.hasBytesAvailable {
            let count = stream.read(&buffer, maxLength: buffer.count)
            if count <= 0 { break }
            data.append(buffer, count: count)
        }
        return data
    }

    private func sampleTorrentJSON(infoHash: String = "0123456789abcdef0123456789abcdef01234567", status: String = "downloading") -> [String: Any] {
        [
            "infoHash": infoHash,
            "name": "sample.iso",
            "status": status,
            "isCompleted": status == "seeding",
            "progress": status == "seeding" ? 1.0 : 0.5,
            "totalBytes": 2048,
            "downloadedBytes": status == "seeding" ? 2048 : 1024,
            "downloadSpeed": 512,
            "uploadSpeed": 128,
            "etaSeconds": 2,
            "activePeers": 1,
            "totalPeers": 3,
            "savePath": "/tmp/downloads",
            "addedAt": "2026-12-05T10:00:00Z",
            "hasMetadata": true,
            "files": [
                [
                    "index": 0,
                    "path": "sample.iso",
                    "length": 2048,
                    "completedBytes": status == "seeding" ? 2048 : 1024,
                    "progress": status == "seeding" ? 1.0 : 0.5,
                    "selected": true,
                ]
            ],
        ]
    }

    func testRestEndpointsRequestAssemblyAndResponseDecoding() async throws {
        let recorded = OSAllocatedUnfairLock<[(String, String, String)]>(initialState: [])
        let torrentDict = sampleTorrentJSON()
        let torrentsListData = try JSONSerialization.data(withJSONObject: ["torrents": [torrentDict]])
        let settingsData = try JSONSerialization.data(withJSONObject: ["defaultSavePath": "/tmp/dl", "listenPort": 54321])
        let updatedSettingsData = try JSONSerialization.data(withJSONObject: ["defaultSavePath": "/tmp/dl2", "listenPort": 54321])
        let torrentData = try JSONSerialization.data(withJSONObject: torrentDict)
        let pausedTorrentData = try JSONSerialization.data(withJSONObject: sampleTorrentJSON(status: "paused"))
        let deletedData = try JSONSerialization.data(withJSONObject: [
            "deleted": true,
            "infoHash": "0123456789abcdef0123456789abcdef01234567",
            "trashFiles": ["/tmp/dl/sample.iso"],
        ])
        let notFoundData = try JSONSerialization.data(withJSONObject: ["error": "not_found", "message": "unknown"])

        StubURLProtocol.setHandler { req in
            let auth = req.value(forHTTPHeaderField: "Authorization") ?? ""
            let path = req.url?.path ?? ""
            let query = req.url?.query.map { "?\($0)" } ?? ""
            let method = req.httpMethod ?? ""
            recorded.withLock { $0.append((method, path + query, auth)) }

            let url = req.url!
            let data: Data
            let statusCode: Int
            switch (method, path) {
            case ("GET", "/api/v1/torrents"):
                statusCode = 200
                data = torrentsListData
            case ("GET", "/api/v1/settings"):
                statusCode = 200
                data = settingsData
            case ("PATCH", "/api/v1/settings"):
                statusCode = 200
                data = updatedSettingsData
            case ("POST", "/api/v1/torrents/magnet"):
                statusCode = 201
                data = torrentData
            case ("POST", "/api/v1/torrents/file"):
                let body = Self.readBody(req)
                let bodyStr = String(decoding: body, as: UTF8.self)
                XCTAssertTrue(bodyStr.contains("name=\"file\""), "Multipart body missing file field")
                statusCode = 201
                data = torrentData
            case ("POST", "/api/v1/torrents/0123456789abcdef0123456789abcdef01234567/pause"):
                statusCode = 200
                data = pausedTorrentData
            case ("POST", "/api/v1/torrents/0123456789abcdef0123456789abcdef01234567/resume"):
                statusCode = 200
                data = torrentData
            case ("PUT", "/api/v1/torrents/0123456789abcdef0123456789abcdef01234567/files"):
                statusCode = 200
                data = torrentData
            case ("DELETE", "/api/v1/torrents/0123456789abcdef0123456789abcdef01234567"):
                statusCode = 200
                data = deletedData
            default:
                statusCode = 404
                data = notFoundData
            }

            let resp = HTTPURLResponse(url: url, statusCode: statusCode, httpVersion: "HTTP/1.1", headerFields: ["Content-Type": "application/json"])!
            return (resp, data)
        }

        let client = makeClient()
        let torrents = try await client.fetchTorrents()
        XCTAssertEqual(torrents.count, 1)
        XCTAssertEqual(torrents[0].name, "sample.iso")

        let settings = try await client.getSettings()
        XCTAssertEqual(settings.defaultSavePath, "/tmp/dl")
        XCTAssertEqual(settings.listenPort, 54321)

        let updatedSettings = try await client.updateDefaultSavePath("/tmp/dl2")
        XCTAssertEqual(updatedSettings.defaultSavePath, "/tmp/dl2")

        let addedMag = try await client.addMagnet(uri: "magnet:?xt=urn:btih:0123456789abcdef0123456789abcdef01234567")
        XCTAssertEqual(addedMag.infoHash, "0123456789abcdef0123456789abcdef01234567")

        let tempTorrent = FileManager.default.temporaryDirectory.appendingPathComponent("test-\(UUID().uuidString).torrent")
        try Data("d4:infod4:name4:teste4:teste".utf8).write(to: tempTorrent)
        defer { try? FileManager.default.removeItem(at: tempTorrent) }
        let addedFile = try await client.addTorrentFile(fileURL: tempTorrent, savePath: "/tmp/dl")
        XCTAssertEqual(addedFile.name, "sample.iso")

        let paused = try await client.pause(infoHash: addedMag.infoHash)
        XCTAssertEqual(paused.status, .paused)

        let resumed = try await client.resume(infoHash: addedMag.infoHash)
        XCTAssertEqual(resumed.status, .downloading)

        let filesUpdated = try await client.updateFiles(infoHash: addedMag.infoHash, updates: [FileSelectionUpdate(index: 0, selected: true)])
        XCTAssertEqual(filesUpdated.files.count, 1)

        let deleted = try await client.remove(infoHash: addedMag.infoHash, deleteFiles: true)
        XCTAssertTrue(deleted.deleted)
        XCTAssertEqual(deleted.trashFiles, ["/tmp/dl/sample.iso"])

        let calls = recorded.withLock { $0 }
        XCTAssertEqual(calls.count, 9)
        for (_, _, auth) in calls {
            XCTAssertEqual(auth, "Bearer \(token)")
        }
        XCTAssertTrue(calls.contains { $0.0 == "DELETE" && $0.1 == "/api/v1/torrents/\(addedMag.infoHash)?deleteFiles=true" })
    }

    @MainActor
    func testCompletingInArrivingExcludesTorrentFromDeletion() async throws {
        try await assertOnlyVisibleTorrentsAreDeleted(
            filter: .arriving,
            status: .downloading,
            isCompleted: false,
            updatedStatus: .seeding,
            updatedCompleted: true
        ) { store, hidden in
            await store.resume(hidden)
        }
    }

    @MainActor
    func testReturningInReadyExcludesTorrentFromDeletion() async throws {
        try await assertOnlyVisibleTorrentsAreDeleted(
            filter: .ready,
            status: .seeding,
            isCompleted: true,
            updatedStatus: .seeding,
            updatedCompleted: true,
            updatedReturned: true
        ) { store, hidden in
            await store.resume(hidden)
        }
    }

    @MainActor
    func testSearchingExcludesHiddenTorrentFromDeletion() async throws {
        try await assertOnlyVisibleTorrentsAreDeleted(
            filter: .all,
            status: .downloading,
            isCompleted: false,
            updatedStatus: .downloading,
            updatedCompleted: false
        ) { store, _ in
            store.searchText = "visivel"
        }
    }

    @MainActor
    func testCleanupSendsExpectedDeleteRequests() async throws {
        let keepID = String(repeating: "1", count: 40)
        let listOnlyID = String(repeating: "2", count: 40)
        let withFilesID = String(repeating: "3", count: 40)

        func returnedTorrent(id: String, name: String, bytes: Int64) -> [String: Any] {
            var dict = sampleTorrentJSON(infoHash: id, status: "seeding")
            dict["name"] = name
            dict["isCompleted"] = true
            dict["progress"] = 1.0
            dict["totalBytes"] = bytes
            dict["downloadedBytes"] = bytes
            dict["returned"] = true
            dict["ratio"] = 2.4
            dict["files"] = [[
                "index": 0, "path": name, "length": bytes, "completedBytes": bytes,
                "progress": 1.0, "selected": true,
            ]]
            return dict
        }

        let initialData = try JSONSerialization.data(withJSONObject: [
            "torrents": [
                returnedTorrent(id: keepID, name: "Fica.flac", bytes: 1_000_000),
                returnedTorrent(id: listOnlyID, name: "Lista.flac", bytes: 2_000_000),
                returnedTorrent(id: withFilesID, name: "Disco.flac", bytes: 5_900_000_000),
            ],
        ])
        let deletions = OSAllocatedUnfairLock<[(String, String)]>(initialState: [])

        StubURLProtocol.setHandler { request in
            let url = try XCTUnwrap(request.url)
            let data: Data
            if request.httpMethod == "DELETE" {
                deletions.withLock { $0.append((url.lastPathComponent, url.query ?? "")) }
                data = try JSONEncoder().encode(DeleteTorrentResponse(
                    deleted: true, infoHash: url.lastPathComponent
                ))
            } else {
                switch url.lastPathComponent {
                case "torrents": data = initialData
                case "settings": data = Data(#"{"defaultSavePath":"/tmp"}"#.utf8)
                case "speed-history": data = Data(#"{"samples":[]}"#.utf8)
                default: data = Data()
                }
            }
            return (try XCTUnwrap(HTTPURLResponse(url: url, statusCode: 200, httpVersion: nil,
                                                  headerFields: ["Content-Type": "application/json"])), data)
        }

        let store = TorrentStore(session: StubURLProtocol.makeSession())
        store.connect(baseURL: baseURL, token: token)
        defer { store.disconnect() }

        let deadline = ContinuousClock.now + .seconds(2)
        while store.torrents.count < 3, ContinuousClock.now < deadline {
            try await Task.sleep(for: .milliseconds(10))
        }
        XCTAssertEqual(store.torrents.count, 3)

        store.searchText = "flac"
        XCTAssertEqual(store.returnedTorrents(sortedBy: .name).count, 3)
        store.searchText = "disco"
        XCTAssertEqual(store.returnedTorrents(sortedBy: .name).map(\.id), [withFilesID])
        store.searchText = ""

        var plan = CleanupPlan(torrents: store.torrents)
        plan.entries[0].included = false
        plan.entries[1].included = true
        plan.entries[1].deleteFiles = false
        plan.entries[2].included = true
        plan.entries[2].deleteFiles = true

        XCTAssertEqual(plan.selectedCount, 2)
        XCTAssertEqual(plan.freedBytes, 5_900_000_000)
        XCTAssertEqual(plan.footerSummary, "Sai da lista: 2 · Libera 5,9 GB no disco")

        await store.performCleanup(plan.actions)

        let requests = deletions.withLock { $0 }
        XCTAssertEqual(requests.count, 2)
        XCTAssertEqual(requests[0].0, listOnlyID)
        XCTAssertEqual(requests[0].1, "deleteFiles=false")
        XCTAssertEqual(requests[1].0, withFilesID)
        XCTAssertEqual(requests[1].1, "deleteFiles=true")
        XCTAssertEqual(store.torrents.map(\.id), [keepID])
    }

    /// O aviso do motor e o da Lixeira chegam juntos ao texto do store, sem
    /// tocar na Lixeira de verdade.
    @MainActor
    func testRemoveJoinsEngineAndTrashWarnings() async throws {
        let id = String(repeating: "8", count: 40)
        let present = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString).path
        try Data("x".utf8).write(to: URL(fileURLWithPath: present))
        defer { try? FileManager.default.removeItem(atPath: present) }
        let initialData = try JSONSerialization.data(withJSONObject: [
            "torrents": [sampleTorrentJSON(infoHash: id, status: "seeding")],
        ])
        StubURLProtocol.setHandler { request in
            let url = try XCTUnwrap(request.url)
            let data: Data
            if request.httpMethod == "DELETE" {
                data = try JSONEncoder().encode(DeleteTorrentResponse(
                    deleted: true, infoHash: id, trashFiles: ["/nao/existe/de/verdade/\(UUID().uuidString)", present],
                    filesError: "Saiu da lista, mas não deu para conferir alguns arquivos"
                ))
            } else {
                switch url.lastPathComponent {
                case "torrents": data = initialData
                case "settings": data = Data(#"{"defaultSavePath":"/tmp"}"#.utf8)
                case "speed-history": data = Data(#"{"samples":[]}"#.utf8)
                default: data = Data()
                }
            }
            return (try XCTUnwrap(HTTPURLResponse(url: url, statusCode: 200, httpVersion: nil,
                                                  headerFields: ["Content-Type": "application/json"])), data)
        }
        let attempts = OSAllocatedUnfairLock<[String]>(initialState: [])
        let store = TorrentStore(
            session: StubURLProtocol.makeSession(),
            trasher: FileTrasher { url in
                attempts.withLock { $0.append(url.path) }
                throw CocoaError(.fileWriteNoPermission)
            }
        )
        store.connect(baseURL: baseURL, token: token)
        defer { store.disconnect() }
        let deadline = ContinuousClock.now + .seconds(2)
        while store.torrents.isEmpty, ContinuousClock.now < deadline {
            try await Task.sleep(for: .milliseconds(10))
        }
        let torrent = try XCTUnwrap(store.torrents.first)

        let removed = await store.remove(torrent, deleteFiles: true)
        let message = try XCTUnwrap(removed)
        XCTAssertTrue(message.contains("não deu para conferir alguns arquivos"), message)
        XCTAssertTrue(message.contains("1 arquivo não foi para a Lixeira"), message)
        XCTAssertEqual(attempts.withLock { $0 }, [present])
    }

    @MainActor
    func testCleanupReportsEveryFailureByNameAndRechecksStage() async throws {
        let offlineID = String(repeating: "4", count: 40)
        let brokenID = String(repeating: "5", count: 40)
        let movedID = String(repeating: "6", count: 40)
        let okID = String(repeating: "7", count: 40)

        func returnedTorrent(id: String, name: String) -> [String: Any] {
            var dict = sampleTorrentJSON(infoHash: id, status: "seeding")
            dict["name"] = name
            dict["returned"] = true
            dict["ratio"] = 1.2
            return dict
        }

        let initialData = try JSONSerialization.data(withJSONObject: [
            "torrents": [
                returnedTorrent(id: movedID, name: "Voltou.mkv"),
                returnedTorrent(id: offlineID, name: "Externo.mkv"),
                returnedTorrent(id: brokenID, name: "Travado.mkv"),
                returnedTorrent(id: okID, name: "Certo.mkv"),
            ],
        ])
        let deletions = OSAllocatedUnfairLock<[String]>(initialState: [])

        StubURLProtocol.setHandler { request in
            let url = try XCTUnwrap(request.url)
            var status = 200
            let data: Data
            if request.httpMethod == "DELETE" {
                let id = url.lastPathComponent
                deletions.withLock { $0.append(id) }
                switch id {
                case offlineID:
                    status = 409
                    data = try JSONEncoder().encode(APIErrorPayload(
                        error: "files_unreachable", message: "Os arquivos estão num disco desconectado."
                    ))
                case brokenID:
                    data = try JSONEncoder().encode(DeleteTorrentResponse(
                        deleted: true, infoHash: id,
                        filesError: "Saiu da lista sem mexer em arquivos: permissão negada"
                    ))
                default:
                    data = try JSONEncoder().encode(DeleteTorrentResponse(deleted: true, infoHash: id))
                }
            } else {
                switch url.lastPathComponent {
                case "torrents": data = initialData
                case "settings": data = Data(#"{"defaultSavePath":"/tmp"}"#.utf8)
                case "speed-history": data = Data(#"{"samples":[]}"#.utf8)
                default: data = Data()
                }
            }
            return (try XCTUnwrap(HTTPURLResponse(url: url, statusCode: status, httpVersion: nil,
                                                  headerFields: ["Content-Type": "application/json"])), data)
        }

        let store = TorrentStore(session: StubURLProtocol.makeSession())
        store.connect(baseURL: baseURL, token: token)
        defer { store.disconnect() }

        let deadline = ContinuousClock.now + .seconds(2)
        while store.torrents.count < 4, ContinuousClock.now < deadline {
            try await Task.sleep(for: .milliseconds(10))
        }
        XCTAssertEqual(store.torrents.count, 4)

        var plan = CleanupPlan(torrents: store.torrents)
        for index in plan.entries.indices { plan.entries[index].deleteFiles = true }

        // Com a folha aberta, um deles volta a baixar e sai de Devolvidos.
        let movedIndex = try XCTUnwrap(store.torrents.firstIndex { $0.id == movedID })
        let movedData = try JSONSerialization.data(withJSONObject: {
            var dict = returnedTorrent(id: movedID, name: "Voltou.mkv")
            dict["status"] = "downloading"
            dict["isCompleted"] = false
            return dict
        }())
        store.torrents[movedIndex] = try JSONDecoder().decode(Torrent.self, from: movedData)

        await store.performCleanup(plan.actions)

        XCTAssertEqual(Set(deletions.withLock { $0 }), [offlineID, brokenID, okID])
        XCTAssertEqual(Set(store.torrents.map(\.id)), [offlineID, movedID])
        let message = try XCTUnwrap(store.lastError)
        XCTAssertTrue(message.contains("Externo.mkv: Os arquivos estão num disco desconectado."))
        XCTAssertTrue(message.contains("Travado.mkv: Saiu da lista"))
        XCTAssertTrue(message.contains("Voltou.mkv"))
        XCTAssertFalse(message.contains("Certo.mkv"))
    }

    @MainActor
    private func assertOnlyVisibleTorrentsAreDeleted(
        filter: SidebarFilter,
        status: TorrentStatus,
        isCompleted: Bool,
        updatedStatus: TorrentStatus,
        updatedCompleted: Bool,
        updatedReturned: Bool = false,
        changeVisibility: (TorrentStore, Torrent) async -> Void
    ) async throws {
        let hiddenID = String(repeating: "a", count: 40)
        let visibleID = String(repeating: "b", count: 40)
        var hidden = sampleTorrentJSON(infoHash: hiddenID, status: status.rawValue)
        hidden["isCompleted"] = isCompleted
        var visible = sampleTorrentJSON(infoHash: visibleID, status: status.rawValue)
        visible["name"] = "Visível.iso"
        visible["isCompleted"] = isCompleted
        var updated = hidden
        updated["status"] = updatedStatus.rawValue
        updated["isCompleted"] = updatedCompleted
        updated["returned"] = updatedReturned
        let initialData = try JSONSerialization.data(withJSONObject: ["torrents": [hidden, visible]])
        let updatedData = try JSONSerialization.data(withJSONObject: updated)
        let deletions = OSAllocatedUnfairLock<[URL]>(initialState: [])
        StubURLProtocol.setHandler { request in
            let url = try XCTUnwrap(request.url)
            let data: Data
            switch request.httpMethod {
            case "DELETE":
                deletions.withLock { $0.append(url) }
                data = try JSONEncoder().encode(DeleteTorrentResponse(
                    deleted: true, infoHash: url.lastPathComponent
                ))
            case "POST":
                data = updatedData
            default:
                switch url.lastPathComponent {
                case "torrents": data = initialData
                case "settings": data = Data(#"{"defaultSavePath":"/tmp"}"#.utf8)
                default: data = Data()
                }
            }
            return (try XCTUnwrap(HTTPURLResponse(url: url, statusCode: 200, httpVersion: nil,
                                                  headerFields: ["Content-Type": "application/json"])), data)
        }

        let store = TorrentStore(session: StubURLProtocol.makeSession())
        store.connect(baseURL: baseURL, token: token)
        defer { store.disconnect() }
        let deadline = ContinuousClock.now + .seconds(2)
        while store.activeStreamMode != .full, ContinuousClock.now < deadline {
            try await Task.sleep(for: .milliseconds(10))
        }
        XCTAssertEqual(store.activeStreamMode, .full)
        let torrent = try XCTUnwrap(store.torrents.first { $0.id == hiddenID })
        store.selectedFilter = filter
        store.selectedTorrentIDs = [hiddenID, visibleID]

        await changeVisibility(store, torrent)

        XCTAssertEqual(store.filteredTorrents.map(\.id), [visibleID])
        XCTAssertEqual(store.selectedTorrentIDs, [visibleID])
        await store.removeSelected(torrent, deleteFiles: true)
        for selected in store.selectedTorrents {
            await store.removeSelected(selected, deleteFiles: true)
        }
        let requests = deletions.withLock { $0 }
        XCTAssertEqual(requests.map(\.lastPathComponent), [visibleID])
        XCTAssertEqual(requests.map(\.query), ["deleteFiles=true"])
    }

    func testServerErrorDecoding() async {
        StubURLProtocol.setHandler { req in
            let data = try JSONSerialization.data(withJSONObject: [
                "error": "bad_request",
                "message": "invalid magnet URI",
            ])
            let resp = HTTPURLResponse(url: req.url!, statusCode: 400, httpVersion: "HTTP/1.1", headerFields: ["Content-Type": "application/json"])!
            return (resp, data)
        }

        let client = makeClient()
        do {
            _ = try await client.addMagnet(uri: "invalid")
            XCTFail("Expected serverError")
        } catch let EngineClientError.serverError(code, msg) {
            XCTAssertEqual(code, 400)
            XCTAssertEqual(msg, "invalid magnet URI")
        } catch {
            XCTFail("Unexpected error: \(error)")
        }
    }

    func testSSEFullAndLifecycleStreams() async throws {
        let torrentDict = sampleTorrentJSON()
        let snapPayload = try JSONSerialization.data(withJSONObject: [
            "timestamp": "2026-12-05T10:00:01Z",
            "totalDownloadSpeed": 512,
            "totalUploadSpeed": 128,
            "torrents": [torrentDict],
        ])
        let snapLine = String(decoding: snapPayload, as: UTF8.self)
        let compPayload = try JSONSerialization.data(withJSONObject: [
            "infoHash": "0123456789abcdef0123456789abcdef01234567",
            "name": "sample.iso",
        ])
        let compLine = String(decoding: compPayload, as: UTF8.self)

        StubURLProtocol.setHandler { req in
            let mode = URLComponents(url: req.url!, resolvingAgainstBaseURL: false)?
                .queryItems?.first(where: { $0.name == "mode" })?.value
            let sseText: String
            if mode == "lifecycle" {
                sseText = "event: returned\ndata: \(compLine)\n\nevent: completed\ndata: \(compLine)\n\n"
            } else {
                sseText = "event: returned\ndata: \(compLine)\n\nevent: snapshot\ndata: \(snapLine)\n\n"
            }
            let resp = HTTPURLResponse(
                url: req.url!,
                statusCode: 200,
                httpVersion: "HTTP/1.1",
                headerFields: ["Content-Type": "text/event-stream"]
            )!
            return (resp, Data(sseText.utf8))
        }

        let client = makeClient()
        var full: [EngineClient.Event] = []
        for try await event in client.events(mode: .full) { full.append(event) }
        guard full.count == 2, case .returned(let returned) = full[0],
              case .snapshot(let snapshot) = full[1] else {
            return XCTFail("Esperava returned seguido de snapshot.")
        }
        XCTAssertEqual(returned.name, "sample.iso")
        XCTAssertEqual(snapshot.totalDownloadSpeed, 512)
        XCTAssertEqual(snapshot.torrents.first?.infoHash, returned.infoHash)

        var lifecycle: [EngineClient.Event] = []
        for try await event in client.events(mode: .lifecycle) { lifecycle.append(event) }
        guard lifecycle.count == 2, case .returned(let lifecycleReturned) = lifecycle[0],
              case .completed(let completed) = lifecycle[1] else {
            return XCTFail("Esperava returned seguido de completed.")
        }
        XCTAssertEqual(lifecycleReturned, returned)
        XCTAssertEqual(completed, CompletedEvent(infoHash: returned.infoHash, name: "sample.iso"))
    }

    @MainActor
    func testRepeatedSampleExpiresUsingSnapshotTimestamp() async throws {
        let now = Date()
        let first = now.formatted(.iso8601)
        let later = now.addingTimeInterval(660).formatted(.iso8601)
        let sample = SpeedSample(timestamp: first, downloadSpeed: 512, uploadSpeed: 128)
        let torrentData = try JSONSerialization.data(withJSONObject: sampleTorrentJSON(status: "paused"))
        let torrent = try JSONDecoder().decode(Torrent.self, from: torrentData)
        let snapshots = [
            SnapshotEvent(timestamp: first, totalDownloadSpeed: 0, totalUploadSpeed: 0,
                          lifetimeReceivedBytes: 1, lifetimeSentBytes: nil,
                          latestSpeedSample: sample, torrents: [torrent]),
            SnapshotEvent(timestamp: later, totalDownloadSpeed: 0, totalUploadSpeed: 0,
                          lifetimeReceivedBytes: 2, lifetimeSentBytes: nil,
                          latestSpeedSample: sample, torrents: [torrent]),
        ]
        let events = try snapshots.map { snapshot in
            "event: snapshot\ndata: \(String(decoding: try JSONEncoder().encode(snapshot), as: UTF8.self))\n\n"
        }
        StubURLProtocol.setHandler { request in
            let url = try XCTUnwrap(request.url)
            let data: Data
            let contentType: String
            switch url.lastPathComponent {
            case "events":
                data = Data(events.joined().utf8)
                contentType = "text/event-stream"
            case "settings":
                data = Data(#"{"defaultSavePath":"/tmp"}"#.utf8)
                contentType = "application/json"
            case "torrents":
                data = Data(#"{"torrents":[]}"#.utf8)
                contentType = "application/json"
            default:
                data = Data(#"{"samples":[]}"#.utf8)
                contentType = "application/json"
            }
            return (try XCTUnwrap(HTTPURLResponse(url: url, statusCode: 200, httpVersion: nil,
                                                  headerFields: ["Content-Type": contentType])), data)
        }

        let store = TorrentStore(session: StubURLProtocol.makeSession())
        store.connect(baseURL: baseURL, token: token)
        defer { store.disconnect() }
        let deadline = ContinuousClock.now + .seconds(2)
        while store.lifetimeReceivedBytes != 2, ContinuousClock.now < deadline {
            try await Task.sleep(for: .milliseconds(10))
        }
        XCTAssertEqual(store.lifetimeReceivedBytes, 2)
        XCTAssertEqual(store.chartBands, Array(repeating: nil, count: 60))
    }

    func testDecodeExtendedMotorModelsAndValues() throws {
        let json: [String: Any] = [
            "timestamp": "2026-12-05T12:00:00Z",
            "totalDownloadSpeed": 1000,
            "totalUploadSpeed": 2000,
            "lifetimeReceivedBytes": 100_000,
            "lifetimeSentBytes": 250_000,
            "latestSpeedSample": [
                "timestamp": "2026-12-05T12:00:00Z",
                "downloadSpeed": 1000,
                "uploadSpeed": 2000,
            ],
            "torrents": [
                [
                    "infoHash": "0123456789abcdef0123456789abcdef01234567",
                    "name": "verifying.iso",
                    "status": "verifying",
                    "error": [
                        "code": "volume_offline",
                        "message": "O disco externo configurado para este torrent está desconectado.",
                    ],
                    "isCompleted": false,
                    "progress": 0.65,
                    "totalBytes": 4096,
                    "downloadedBytes": 2048,
                    "receivedBytes": 2048,
                    "sentBytes": 4096,
                    "ratio": 2.0,
                    "returned": true,
                    "returnedAt": "2026-12-05T11:59:00Z",
                    "downloadSpeed": 0,
                    "uploadSpeed": 0,
                    "etaSeconds": NSNull(),
                    "activePeers": 0,
                    "totalPeers": 0,
                    "savePath": "/Volumes/Disk/Downloads",
                    "addedAt": "2026-12-05T10:00:00Z",
                    "hasMetadata": true,
                    "files": [
                        [
                            "index": 0,
                            "path": "verifying.iso",
                            "length": 4096,
                            "completedBytes": 2048,
                            "progress": 0.5,
                            "selected": true,
                            "priority": "high",
                        ]
                    ],
                ]
            ],
        ]
        let snapData = try JSONSerialization.data(withJSONObject: json)
        let snap = try JSONDecoder().decode(SnapshotEvent.self, from: snapData)
        XCTAssertEqual(snap.lifetimeReceivedBytes, 100_000)
        XCTAssertEqual(snap.lifetimeSentBytes, 250_000)
        XCTAssertEqual(snap.latestSpeedSample?.uploadSpeed, 2000)
        let t = try XCTUnwrap(snap.torrents.first)
        XCTAssertEqual(t.status, .verifying)
        XCTAssertEqual(t.error?.code, .volumeOffline)
        XCTAssertEqual(t.receivedBytes, 2048)
        XCTAssertEqual(t.sentBytes, 4096)
        XCTAssertEqual(t.ratio, 2.0)
        XCTAssertEqual(t.returned, true)
        XCTAssertEqual(t.returnedAt, "2026-12-05T11:59:00Z")
        XCTAssertEqual(t.files.first?.priority, .high)

        let settingsJSON = """
        {"defaultSavePath":"/tmp/dl","listenPort":55000,"downloadLimit":5000000,"uploadLimit":0,"lightMode":true,"lightDownloadLimit":1000000,"lightUploadLimit":200000}
        """
        let settings = try JSONDecoder().decode(EngineSettings.self, from: Data(settingsJSON.utf8))
        XCTAssertEqual(settings.downloadLimit, 5_000_000)
        XCTAssertEqual(settings.uploadLimit, 0)
        XCTAssertEqual(settings.lightMode, true)
        XCTAssertEqual(settings.lightDownloadLimit, 1_000_000)
        XCTAssertEqual(settings.lightUploadLimit, 200_000)

        let statsJSON = #"{"lifetimeReceivedBytes":123,"lifetimeSentBytes":456}"#
        let stats = try JSONDecoder().decode(EngineStats.self, from: Data(statsJSON.utf8))
        XCTAssertEqual(stats, EngineStats(lifetimeReceivedBytes: 123, lifetimeSentBytes: 456))

        let histJSON = #"{"samples":[{"timestamp":"2026-12-05T12:00:00Z","downloadSpeed":10,"uploadSpeed":20}]}"#
        let hist = try JSONDecoder().decode(SpeedHistoryResponse.self, from: Data(histJSON.utf8))
        XCTAssertEqual(hist.samples.count, 1)
        XCTAssertEqual(hist.samples[0].downloadSpeed, 10)

        let retJSON = #"{"infoHash":"abc","name":"test"}"#
        let ret = try JSONDecoder().decode(ReturnedEvent.self, from: Data(retJSON.utf8))
        XCTAssertEqual(ret, ReturnedEvent(infoHash: "abc", name: "test"))
    }
}
