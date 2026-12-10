import Darwin
import Foundation
import Observation
import Security
import os

enum EngineState: Equatable, Sendable {
    case idle
    case starting
    case running(port: Int)
    case restarting(attempt: Int)
    case failed(String)
    case stopped

    var isRunning: Bool {
        if case .running = self { return true }
        return false
    }

    var statusLabel: String {
        switch self {
        case .idle: return "Inicializando..."
        case .starting: return "Iniciando motor..."
        case .running(let port): return "Motor ativo (:\(port))"
        case .restarting(let attempt): return "Reiniciando (\(attempt)/5)..."
        case .failed(let msg): return "Erro: \(msg)"
        case .stopped: return "Encerrado"
        }
    }
}

private struct EngineReadyEvent: Decodable, Sendable {
    let event: String
    let port: Int
}

@MainActor
@Observable
final class EngineManager {
    private(set) var state: EngineState = .idle {
        didSet {
            if oldValue != state {
                onStateChange?(state)
            }
        }
    }
    private(set) var baseURL: URL?
    private(set) var token: String
    var onStateChange: (@MainActor (EngineState) -> Void)?

    private var process: Process?
    private var stdinPipe: Pipe?
    private var stdoutPipe: Pipe?
    private var stderrPipe: Pipe?
    private var isShuttingDown = false
    private var restartAttempt = 0
    private let maxRestarts: Int
    private let binaryURLProvider: @Sendable () -> URL?
    private let dataDirectoryProvider: @Sendable () throws -> URL
    private let defaultSavePathProvider: @Sendable () -> URL?
    private let isDebugProvider: @Sendable () -> Bool
    private let restartBackoffSeconds: @Sendable (Int) -> Double
    private var onReadyCallback: (@MainActor (URL, String) -> Void)?

    init(
        binaryURLProvider: @escaping @Sendable () -> URL? = {
            if let bundled = Bundle.main.url(forResource: "mare-engine", withExtension: nil) {
                return bundled
            }
            if let resURL = Bundle.main.resourceURL?.appendingPathComponent("mare-engine"),
               FileManager.default.fileExists(atPath: resURL.path) {
                return resURL
            }
            return nil
        },
        dataDirectoryProvider: @escaping @Sendable () throws -> URL = {
            let dir = AppIdentity.current.dataDirectory
            try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
            return dir
        },
        defaultSavePathProvider: @escaping @Sendable () -> URL? = {
            AppIdentity.current.defaultSavePath
        },
        isDebugProvider: @escaping @Sendable () -> Bool = {
            AppIdentity.current.isDebug
        },
        restartBackoffSeconds: @escaping @Sendable (Int) -> Double = { attempt in
            Double(min(attempt, 4))
        },
        maxRestarts: Int = 5
    ) {
        self.binaryURLProvider = binaryURLProvider
        self.dataDirectoryProvider = dataDirectoryProvider
        self.defaultSavePathProvider = defaultSavePathProvider
        self.isDebugProvider = isDebugProvider
        self.restartBackoffSeconds = restartBackoffSeconds
        self.maxRestarts = maxRestarts
        self.token = Self.generateHexToken(byteCount: 32)
    }

    func start(onReady: @escaping @MainActor (URL, String) -> Void) {
        self.onReadyCallback = onReady
        guard process == nil else { return }
        isShuttingDown = false
        launchProcess()
    }

    func restartNow() {
        stopSync()
        isShuttingDown = false
        restartAttempt = 0
        launchProcess()
    }

    func stopSync() {
        isShuttingDown = true
        guard let proc = process else {
            state = .stopped
            return
        }

        stdoutPipe?.fileHandleForReading.readabilityHandler = nil
        stderrPipe?.fileHandleForReading.readabilityHandler = nil
        try? stdinPipe?.fileHandleForWriting.close()

        if proc.isRunning {
            proc.terminate()
            // Roda sozinho: aguarda ate 3 s em passos de 50 ms apenas durante o encerramento
            // do app pelo menu, antes de recorrer ao SIGKILL.
            let deadline = Date().addingTimeInterval(3.0)
            while proc.isRunning && Date() < deadline {
                Thread.sleep(forTimeInterval: 0.05)
            }
            if proc.isRunning {
                Darwin.kill(proc.processIdentifier, SIGKILL)
            }
        }

        process = nil
        stdinPipe = nil
        stdoutPipe = nil
        stderrPipe = nil
        baseURL = nil
        state = .stopped
    }

    private func launchProcess() {
        guard let binaryURL = locateEngineBinary() else {
            state = .failed("Binário mare-engine não encontrado no bundle.")
            return
        }

        ensureExecutablePermissions(at: binaryURL)

        let dataDir: URL
        do {
            dataDir = try resolveDataDirectory()
        } catch {
            state = .failed("Falha ao criar diretório de dados: \(error.localizedDescription)")
            return
        }

        if restartAttempt == 0 {
            state = .starting
        }

        var arguments = [
            "--port", "0",
            "--exit-on-stdin-eof",
            "--data-dir", dataDir.path,
        ]
        if isDebugProvider() {
            arguments.append(contentsOf: ["--listen-port", "0"])
        } else {
            arguments.append("--persist-listen-port")
        }
        if let defaultSave = defaultSavePathProvider() {
            try? FileManager.default.createDirectory(at: defaultSave, withIntermediateDirectories: true)
            arguments.append(contentsOf: ["--default-save-path", defaultSave.path])
        }

        let proc = Process()
        proc.executableURL = binaryURL
        proc.arguments = arguments

        let inPipe = Pipe()
        let outPipe = Pipe()
        let errPipe = Pipe()
        proc.standardInput = inPipe
        proc.standardOutput = outPipe
        proc.standardError = errPipe

        let lineBuffer = OSAllocatedUnfairLock(initialState: Data())

        outPipe.fileHandleForReading.readabilityHandler = { [weak self] handle in
            let chunk = handle.availableData
            if chunk.isEmpty {
                handle.readabilityHandler = nil
                return
            }
            let lines: [String] = lineBuffer.withLock { buffer in
                buffer.append(chunk)
                var extracted: [String] = []
                while let newlineIndex = buffer.firstIndex(of: 0x0A) {
                    let lineData = buffer.subdata(in: buffer.startIndex..<newlineIndex)
                    buffer.removeSubrange(buffer.startIndex...newlineIndex)
                    if let str = String(data: lineData, encoding: .utf8)?
                        .trimmingCharacters(in: .whitespacesAndNewlines),
                       !str.isEmpty {
                        extracted.append(str)
                    }
                }
                return extracted
            }
            for line in lines {
                Task { @MainActor [weak self] in
                    self?.handleStdoutLine(line)
                }
            }
        }

        errPipe.fileHandleForReading.readabilityHandler = { handle in
            let data = handle.availableData
            if data.isEmpty {
                handle.readabilityHandler = nil
                return
            }
            if let text = String(data: data, encoding: .utf8), !text.isEmpty {
                fputs(text, stderr)
            }
        }

        proc.terminationHandler = { [weak self] terminated in
            let code = terminated.terminationStatus
            let reason = terminated.terminationReason
            Task { @MainActor [weak self] in
                self?.handleTermination(status: code, reason: reason)
            }
        }

        do {
            let input = inPipe.fileHandleForWriting
            // Uma queda logo após o launch deve seguir pelo reinício, mesmo se a escrita receber EPIPE.
            guard fcntl(input.fileDescriptor, F_SETNOSIGPIPE, 1) != -1 else {
                throw NSError(domain: NSPOSIXErrorDomain, code: Int(errno))
            }
            try proc.run()
            self.process = proc
            self.stdinPipe = inPipe
            self.stdoutPipe = outPipe
            self.stderrPipe = errPipe
            do {
                try input.write(contentsOf: Data("\(token)\n".utf8))
            } catch {
                // Libera o motor para sair caso ainda esteja esperando pela primeira linha.
                try? input.close()
            }
        } catch {
            self.state = .failed("Falha ao iniciar motor: \(error.localizedDescription)")
        }
    }

    private func handleStdoutLine(_ line: String) {
        guard let data = line.data(using: .utf8),
              let ready = try? JSONDecoder().decode(EngineReadyEvent.self, from: data),
              ready.event == "ready",
              let url = URL(string: "http://127.0.0.1:\(ready.port)") else {
            return
        }

        restartAttempt = 0
        baseURL = url
        state = .running(port: ready.port)
        onReadyCallback?(url, token)
    }

    private func handleTermination(status: Int32, reason: Process.TerminationReason) {
        stdoutPipe?.fileHandleForReading.readabilityHandler = nil
        stderrPipe?.fileHandleForReading.readabilityHandler = nil
        try? stdinPipe?.fileHandleForWriting.close()
        process = nil
        stdinPipe = nil
        stdoutPipe = nil
        stderrPipe = nil
        baseURL = nil

        if isShuttingDown {
            state = .stopped
            return
        }

        guard restartAttempt < maxRestarts else {
            state = .failed("Motor encerrou inesperadamente (código \(status)).")
            return
        }

        restartAttempt += 1
        let attempt = restartAttempt
        state = .restarting(attempt: attempt)
        let delay = restartBackoffSeconds(attempt)

        // Roda sozinho: espera de backoff (1 a 4 s) disparada apenas se o motor cair
        // inesperadamente, limitada a 5 tentativas de recuperacao automatica.
        Task { @MainActor [weak self] in
            try? await Task.sleep(for: .seconds(delay))
            guard let self, !self.isShuttingDown else { return }
            self.launchProcess()
        }
    }

    private func locateEngineBinary() -> URL? {
        binaryURLProvider()
    }

    private func ensureExecutablePermissions(at url: URL) {
        if !FileManager.default.isExecutableFile(atPath: url.path) {
            try? FileManager.default.setAttributes([.posixPermissions: 0o755], ofItemAtPath: url.path)
        }
    }

    private func resolveDataDirectory() throws -> URL {
        try dataDirectoryProvider()
    }

    private static func generateHexToken(byteCount: Int) -> String {
        var bytes = [UInt8](repeating: 0, count: byteCount)
        let status = SecRandomCopyBytes(kSecRandomDefault, byteCount, &bytes)
        if status == errSecSuccess {
            return bytes.map { String(format: "%02x", $0) }.joined()
        }
        return UUID().uuidString.replacingOccurrences(of: "-", with: "")
    }
}
