import Foundation
import XCTest
@testable import Mare

@MainActor
final class EngineManagerTests: XCTestCase {
    private var tempRoot: URL!

    override func setUpWithError() throws {
        try super.setUpWithError()
        tempRoot = FileManager.default.temporaryDirectory
            .appendingPathComponent("mare-engmgr-tests-\(UUID().uuidString)", isDirectory: true)
        try FileManager.default.createDirectory(at: tempRoot, withIntermediateDirectories: true)
    }

    override func tearDownWithError() throws {
        if let tempRoot {
            try? FileManager.default.removeItem(at: tempRoot)
        }
        try super.tearDownWithError()
    }

    private func writeExecutableScript(_ name: String, contents: String) throws -> URL {
        let url = tempRoot.appendingPathComponent(name)
        try contents.write(to: url, atomically: true, encoding: .utf8)
        try FileManager.default.setAttributes([.posixPermissions: 0o755], ofItemAtPath: url.path)
        return url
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

    func testStartReadyAndStopSync() async throws {
        let dataDir = tempRoot.appendingPathComponent("data", isDirectory: true)
        let argsFile = tempRoot.appendingPathComponent("args.txt")
        let script = try writeExecutableScript("stub-healthy.sh", contents: """
        #!/bin/sh
        printf '%s\\n' "$@" > "\(argsFile.path)"
        IFS= read -r token && [ -n "$token" ] || exit 2
        printf '{"event":"ready","port":51234}\\n'
        cat >/dev/null
        exit 0
        """)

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

        var readyURL: URL?
        var readyToken: String?
        manager.start { url, token in
            readyURL = url
            readyToken = token
        }

        let becameRunning = await waitUntil { manager.state == .running(port: 51234) }
        XCTAssertTrue(becameRunning, "Expected running(port: 51234), got \(manager.state)")
        XCTAssertEqual(readyURL?.absoluteString, "http://127.0.0.1:51234")
        XCTAssertTrue(readyToken == manager.token, "O callback deve devolver o token da sessão")

        let argsText = try String(contentsOf: argsFile, encoding: .utf8)
        XCTAssertTrue(argsText.contains("--listen-port\n0"))
        XCTAssertFalse(argsText.contains("--persist-listen-port"))
        XCTAssertFalse(argsText.contains("--token"))
        XCTAssertFalse(argsText.contains(manager.token))

        manager.stopSync()
        XCTAssertEqual(manager.state, .stopped)
        XCTAssertNil(manager.baseURL)
    }

    func testBundledEngineAuthenticatesWithStdinToken() async throws {
        let binary = try XCTUnwrap(Bundle.main.url(forResource: "mare-engine", withExtension: nil))
        let dataDir = tempRoot.appendingPathComponent("data", isDirectory: true)
        let saveDir = tempRoot.appendingPathComponent("downloads", isDirectory: true)
        let manager = EngineManager(
            binaryURLProvider: { binary },
            dataDirectoryProvider: {
                try FileManager.default.createDirectory(at: dataDir, withIntermediateDirectories: true)
                return dataDir
            },
            defaultSavePathProvider: { saveDir },
            isDebugProvider: { true }
        )
        defer { manager.stopSync() }

        manager.start { _, _ in }
        let becameRunning = await waitUntil { manager.state.isRunning }
        XCTAssertTrue(becameRunning, "O motor do bundle não ficou pronto")
        let url = try XCTUnwrap(manager.baseURL).appending(path: "api/v1/health")
        var request = URLRequest(url: url, timeoutInterval: 5)

        request.setValue("Bearer \(manager.token)", forHTTPHeaderField: "Authorization")
        let (_, validResponse) = try await URLSession.shared.data(for: request)
        XCTAssertEqual((validResponse as? HTTPURLResponse)?.statusCode, 200)

        request.setValue("Bearer token-incorreto-de-teste", forHTTPHeaderField: "Authorization")
        let (_, invalidResponse) = try await URLSession.shared.data(for: request)
        XCTAssertEqual((invalidResponse as? HTTPURLResponse)?.statusCode, 401)
    }

    func testCrashRecoveryThenRestartSuccess() async throws {
        let dataDir = tempRoot.appendingPathComponent("data-recover", isDirectory: true)
        let marker = tempRoot.appendingPathComponent("crashed-once")
        let script = try writeExecutableScript("stub-recover.sh", contents: """
        #!/bin/sh
        if [ ! -f "\(marker.path)" ]; then
          touch "\(marker.path)"
          exit 2
        fi
        IFS= read -r token && [ -n "$token" ] || exit 2
        printf '{"event":"ready","port":52222}\\n'
        cat >/dev/null
        exit 0
        """)

        let manager = EngineManager(
            binaryURLProvider: { script },
            dataDirectoryProvider: {
                try FileManager.default.createDirectory(at: dataDir, withIntermediateDirectories: true)
                return dataDir
            },
            defaultSavePathProvider: { nil },
            isDebugProvider: { false },
            restartBackoffSeconds: { _ in 0.05 },
            maxRestarts: 3
        )

        var observedStates: [EngineState] = []
        manager.onStateChange = { state in
            observedStates.append(state)
        }

        manager.start { _, _ in }

        let recovered = await waitUntil(timeout: 5.0) { manager.state == .running(port: 52222) }
        XCTAssertTrue(recovered, "Expected recovery to running(port: 52222), got \(manager.state)")
        XCTAssertTrue(observedStates.contains(.restarting(attempt: 1)))

        manager.stopSync()
        XCTAssertEqual(manager.state, .stopped)
    }

    func testRepeatedCrashesEnterFailedState() async throws {
        let dataDir = tempRoot.appendingPathComponent("data-fail", isDirectory: true)
        let script = try writeExecutableScript("stub-crash.sh", contents: """
        #!/bin/sh
        exit 7
        """)

        let manager = EngineManager(
            binaryURLProvider: { script },
            dataDirectoryProvider: {
                try FileManager.default.createDirectory(at: dataDir, withIntermediateDirectories: true)
                return dataDir
            },
            defaultSavePathProvider: { nil },
            isDebugProvider: { true },
            restartBackoffSeconds: { _ in 0.02 },
            maxRestarts: 2
        )

        manager.start { _, _ in }

        let failed = await waitUntil(timeout: 5.0) {
            if case .failed = manager.state { return true }
            return false
        }
        XCTAssertTrue(failed, "Expected .failed state, got \(manager.state)")
    }
}
