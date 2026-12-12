import AppKit
import Foundation
import os
import XCTest
@testable import Mare

@MainActor
final class AppLifecycleAndStoreTests: XCTestCase {
    private var tempRoot: URL!

    override func setUpWithError() throws {
        try super.setUpWithError()
        tempRoot = FileManager.default.temporaryDirectory
            .appendingPathComponent("mare-store-tests-\(UUID().uuidString)", isDirectory: true)
        try FileManager.default.createDirectory(at: tempRoot, withIntermediateDirectories: true)
    }

    override func tearDownWithError() throws {
        StubURLProtocol.setHandler(nil)
        if let tempRoot {
            try? FileManager.default.removeItem(at: tempRoot)
        }
        try super.tearDownWithError()
    }

    private func waitUntil(timeout: TimeInterval = 5.0, condition: @MainActor () -> Bool) async -> Bool {
        let deadline = Date().addingTimeInterval(timeout)
        while Date() < deadline {
            if condition() {
                return true
            }
            try? await Task.sleep(for: .milliseconds(25))
        }
        return condition()
    }

    func testAppDelegateCloseWindowVsTerminateRules() throws {
        let delegate = AppDelegate()
        XCTAssertFalse(delegate.applicationShouldTerminateAfterLastWindowClosed(NSApplication.shared))

        let dataDir = tempRoot.appendingPathComponent("data", isDirectory: true)
        let script = tempRoot.appendingPathComponent("stub-app.sh")
        try """
        #!/bin/sh
        printf '{"event":"ready","port":53333}\\n'
        cat >/dev/null
        exit 0
        """.write(to: script, atomically: true, encoding: .utf8)
        try FileManager.default.setAttributes([.posixPermissions: 0o755], ofItemAtPath: script.path)

        let manager = EngineManager(
            binaryURLProvider: { script },
            dataDirectoryProvider: {
                try FileManager.default.createDirectory(at: dataDir, withIntermediateDirectories: true)
                return dataDir
            },
            defaultSavePathProvider: { nil },
            isDebugProvider: { true },
            restartBackoffSeconds: { _ in 0.05 },
            maxRestarts: 2
        )
        let store = TorrentStore(session: StubURLProtocol.makeSession())
        manager.onStateChange = { state in
            store.handleEngineState(state)
        }
        manager.start { url, token in
            store.connect(baseURL: url, token: token)
        }

        addTeardownBlock {
            Task { @MainActor in
                store.disconnect()
                manager.stopSync()
            }
        }

        // Direct check on AppDelegate termination stops its owned store and engineManager
        delegate.applicationWillTerminate(Notification(name: NSApplication.willTerminateNotification))
        XCTAssertEqual(delegate.engineManager.state, .stopped)
        XCTAssertEqual(delegate.store.activeStreamMode, .none)
    }

    func testWindowVisibilitySwitchesStreamModeAndStopsReconnectWhenEngineStops() async throws {
        let downloadingTorrent: [String: Any] = [
            "infoHash": "1111111111111111111111111111111111111111",
            "name": "active.bin",
            "status": "downloading",
            "isCompleted": false,
            "progress": 0.2,
            "totalBytes": 1000,
            "downloadedBytes": 200,
            "downloadSpeed": 100,
            "uploadSpeed": 0,
            "etaSeconds": 8,
            "activePeers": 1,
            "totalPeers": 1,
            "savePath": "/tmp",
            "addedAt": "2026-12-05T10:00:00Z",
            "hasMetadata": true,
            "files": [],
        ]

        let settingsData = try JSONSerialization.data(withJSONObject: ["defaultSavePath": "/tmp", "listenPort": 50000])
        let torrentsData = try JSONSerialization.data(withJSONObject: ["torrents": [downloadingTorrent]])
        let streamAttempts = OSAllocatedUnfairLock(initialState: 0)
        let lifecycleAttempts = OSAllocatedUnfairLock(initialState: 0)
        let totalsAttempts = OSAllocatedUnfairLock(initialState: 0)

        StubURLProtocol.setHandler { req in
            let path = req.url?.path ?? ""
            let mode = URLComponents(url: req.url!, resolvingAgainstBaseURL: false)?
                .queryItems?.first(where: { $0.name == "mode" })?.value

            switch path {
            case "/api/v1/settings":
                let resp = HTTPURLResponse(url: req.url!, statusCode: 200, httpVersion: "HTTP/1.1", headerFields: nil)!
                return (resp, settingsData)
            case "/api/v1/torrents":
                let resp = HTTPURLResponse(url: req.url!, statusCode: 200, httpVersion: "HTTP/1.1", headerFields: nil)!
                return (resp, torrentsData)
            case "/api/v1/events":
                if mode == "lifecycle" {
                    lifecycleAttempts.withLock { $0 += 1 }
                } else if mode == "totals" {
                    totalsAttempts.withLock { $0 += 1 }
                } else {
                    streamAttempts.withLock { $0 += 1 }
                }
                throw URLError(.cannotConnectToHost)
            default:
                let resp = HTTPURLResponse(url: req.url!, statusCode: 404, httpVersion: "HTTP/1.1", headerFields: nil)!
                return (resp, Data())
            }
        }

        let store = TorrentStore(session: StubURLProtocol.makeSession(), windowVisible: false,
                                 completionNotifier: { _, _ in })
        let url = URL(string: "http://127.0.0.1:59999")!

        store.connect(baseURL: url, token: "tok")
        let launchesWithoutWindow = await waitUntil {
            store.activeStreamMode == .lifecycle && lifecycleAttempts.withLock { $0 >= 1 }
        }
        XCTAssertTrue(launchesWithoutWindow)
        XCTAssertEqual(streamAttempts.withLock { $0 }, 0)
        // Sem janela, o selo e a barra de menus leem só os totais (etapa 4).
        let totalsWithoutWindow = await waitUntil {
            store.isTotalsStreamActive && totalsAttempts.withLock { $0 >= 1 }
        }
        XCTAssertTrue(totalsWithoutWindow)
        let initialLifecycleCount = lifecycleAttempts.withLock { $0 }

        // 1. Window open -> full stream attempts reconnect
        store.setWindowVisible(true)
        let fullStarted = await waitUntil {
            store.activeStreamMode == .full && streamAttempts.withLock { $0 >= 1 }
        }
        XCTAssertTrue(fullStarted)
        XCTAssertFalse(store.isTotalsStreamActive, "Com a janela aberta, o stream completo já traz as velocidades")

        // 2. Engine stops -> reconnect loop must stop completely
        store.handleEngineState(.stopped)
        XCTAssertFalse(store.isEngineAvailable)
        XCTAssertEqual(store.activeStreamMode, .none)
        let countAtStop = streamAttempts.withLock { $0 }
        try await Task.sleep(for: .milliseconds(1250))
        XCTAssertEqual(streamAttempts.withLock { $0 }, countAtStop, "runFullStream kept reconnecting after .stopped")

        // 3. Engine comes back -> reconnect works again, and closing window switches to .lifecycle
        store.connect(baseURL: url, token: "tok")
        XCTAssertTrue(store.isEngineAvailable)
        let reconnected = await waitUntil {
            store.activeStreamMode == .full && streamAttempts.withLock { $0 > countAtStop }
        }
        XCTAssertTrue(reconnected)

        store.setWindowVisible(false)
        let lifecycleStarted = await waitUntil {
            store.activeStreamMode == .lifecycle && lifecycleAttempts.withLock { $0 > initialLifecycleCount }
        }
        XCTAssertTrue(lifecycleStarted)

        // 4. Engine fails -> lifecycle loop must stop completely
        store.handleEngineState(.failed("crashed"))
        XCTAssertFalse(store.isEngineAvailable)
        XCTAssertEqual(store.activeStreamMode, .none)
        let lifecycleCountAtFail = lifecycleAttempts.withLock { $0 }
        try await Task.sleep(for: .milliseconds(2250))
        XCTAssertEqual(lifecycleAttempts.withLock { $0 }, lifecycleCountAtFail, "runLifecycleStream kept reconnecting after .failed")
    }
}
