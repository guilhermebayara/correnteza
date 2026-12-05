import Foundation

enum EngineClientError: LocalizedError {
    case invalidURL
    case serverError(statusCode: Int, message: String)
    case decodingError(String)

    var errorDescription: String? {
        switch self {
        case .invalidURL:
            return "URL do motor inválida."
        case .serverError(_, let message):
            return message
        case .decodingError(let msg):
            return "Erro ao decodificar resposta: \(msg)"
        }
    }
}

struct EngineClient: Sendable {
    let baseURL: URL
    let token: String
    let session: URLSession

    init(baseURL: URL, token: String, session: URLSession = .shared) {
        self.baseURL = baseURL
        self.token = token
        self.session = session
    }

    private func authorizedRequest(path: String, method: String = "GET") throws -> URLRequest {
        guard let url = URL(string: path, relativeTo: baseURL) else {
            throw EngineClientError.invalidURL
        }
        var req = URLRequest(url: url)
        req.httpMethod = method
        req.setValue("Bearer \(token)", forHTTPHeaderField: "Authorization")
        return req
    }

    func fetchTorrents() async throws -> [Torrent] {
        let req = try authorizedRequest(path: "/api/v1/torrents")
        let res: TorrentsListResponse = try await perform(req)
        return res.torrents
    }

    func getSettings() async throws -> EngineSettings {
        let req = try authorizedRequest(path: "/api/v1/settings")
        return try await perform(req)
    }

    func updateDefaultSavePath(_ path: String) async throws -> EngineSettings {
        var req = try authorizedRequest(path: "/api/v1/settings", method: "PATCH")
        req.setValue("application/json", forHTTPHeaderField: "Content-Type")
        req.httpBody = try JSONEncoder().encode(["defaultSavePath": path])
        return try await perform(req)
    }

    func addMagnet(uri: String, savePath: String? = nil, paused: Bool = false) async throws -> Torrent {
        var req = try authorizedRequest(path: "/api/v1/torrents/magnet", method: "POST")
        req.setValue("application/json", forHTTPHeaderField: "Content-Type")
        let payload = AddMagnetRequest(uri: uri, savePath: savePath, paused: paused)
        req.httpBody = try JSONEncoder().encode(payload)
        return try await perform(req)
    }

    func addTorrentFile(fileURL: URL, savePath: String? = nil, paused: Bool = false) async throws -> Torrent {
        let fileData = try Data(contentsOf: fileURL)
        let boundary = "Boundary-\(UUID().uuidString)"
        var req = try authorizedRequest(path: "/api/v1/torrents/file", method: "POST")
        req.setValue("multipart/form-data; boundary=\(boundary)", forHTTPHeaderField: "Content-Type")

        var body = Data()
        func append(_ str: String) {
            if let d = str.data(using: .utf8) {
                body.append(d)
            }
        }

        if let savePath, !savePath.isEmpty {
            append("--\(boundary)\r\n")
            append("Content-Disposition: form-data; name=\"savePath\"\r\n\r\n")
            append("\(savePath)\r\n")
        }

        if paused {
            append("--\(boundary)\r\n")
            append("Content-Disposition: form-data; name=\"paused\"\r\n\r\n")
            append("true\r\n")
        }

        let filename = fileURL.lastPathComponent
        append("--\(boundary)\r\n")
        append("Content-Disposition: form-data; name=\"file\"; filename=\"\(filename)\"\r\n")
        append("Content-Type: application/x-bittorrent\r\n\r\n")
        body.append(fileData)
        append("\r\n--\(boundary)--\r\n")

        req.httpBody = body
        return try await perform(req)
    }

    func pause(infoHash: String) async throws -> Torrent {
        let req = try authorizedRequest(path: "/api/v1/torrents/\(infoHash)/pause", method: "POST")
        return try await perform(req)
    }

    func resume(infoHash: String) async throws -> Torrent {
        let req = try authorizedRequest(path: "/api/v1/torrents/\(infoHash)/resume", method: "POST")
        return try await perform(req)
    }

    func updateFiles(infoHash: String, updates: [FileSelectionUpdate]) async throws -> Torrent {
        var req = try authorizedRequest(path: "/api/v1/torrents/\(infoHash)/files", method: "PUT")
        req.setValue("application/json", forHTTPHeaderField: "Content-Type")
        req.httpBody = try JSONEncoder().encode(UpdateFilesRequest(files: updates))
        return try await perform(req)
    }

    func remove(infoHash: String, deleteFiles: Bool) async throws -> DeleteTorrentResponse {
        let flag = deleteFiles ? "true" : "false"
        let req = try authorizedRequest(
            path: "/api/v1/torrents/\(infoHash)?deleteFiles=\(flag)",
            method: "DELETE"
        )
        return try await perform(req)
    }

    func eventStream() -> AsyncThrowingStream<SnapshotEvent, Error> {
        AsyncThrowingStream { continuation in
            let task = Task {
                do {
                    var req = try authorizedRequest(path: "/api/v1/events?mode=full")
                    req.timeoutInterval = TimeInterval.infinity
                    let (bytes, response) = try await session.bytes(for: req)
                    guard let http = response as? HTTPURLResponse,
                          (200..<300).contains(http.statusCode) else {
                        let code = (response as? HTTPURLResponse)?.statusCode ?? -1
                        throw EngineClientError.serverError(
                            statusCode: code,
                            message: "Falha no stream de eventos (HTTP \(code))."
                        )
                    }

                    let decoder = JSONDecoder()
                    for try await line in bytes.lines {
                        try Task.checkCancellation()
                        if line.hasPrefix("data: ") {
                            let jsonStr = String(line.dropFirst(6))
                            if let data = jsonStr.data(using: .utf8),
                               let snapshot = try? decoder.decode(SnapshotEvent.self, from: data) {
                                continuation.yield(snapshot)
                            }
                        }
                    }
                    continuation.finish()
                } catch is CancellationError {
                    continuation.finish()
                } catch {
                    continuation.finish(throwing: error)
                }
            }
            continuation.onTermination = { _ in
                task.cancel()
            }
        }
    }

    func lifecycleStream() -> AsyncThrowingStream<CompletedEvent, Error> {
        AsyncThrowingStream { continuation in
            let task = Task {
                do {
                    var req = try authorizedRequest(path: "/api/v1/events?mode=lifecycle")
                    req.timeoutInterval = TimeInterval.infinity
                    let (bytes, response) = try await session.bytes(for: req)
                    guard let http = response as? HTTPURLResponse,
                          (200..<300).contains(http.statusCode) else {
                        let code = (response as? HTTPURLResponse)?.statusCode ?? -1
                        throw EngineClientError.serverError(
                            statusCode: code,
                            message: "Falha no stream de ciclo de vida (HTTP \(code))."
                        )
                    }

                    let decoder = JSONDecoder()
                    var currentEvent = ""
                    for try await line in bytes.lines {
                        try Task.checkCancellation()
                        if line.hasPrefix("event: ") {
                            currentEvent = String(line.dropFirst(7)).trimmingCharacters(in: .whitespaces)
                        } else if line.hasPrefix("data: ") {
                            let jsonStr = String(line.dropFirst(6))
                            if currentEvent == "completed" || currentEvent.isEmpty,
                               let data = jsonStr.data(using: .utf8),
                               let completed = try? decoder.decode(CompletedEvent.self, from: data) {
                                continuation.yield(completed)
                            }
                            currentEvent = ""
                        }
                    }
                    continuation.finish()
                } catch is CancellationError {
                    continuation.finish()
                } catch {
                    continuation.finish(throwing: error)
                }
            }
            continuation.onTermination = { _ in
                task.cancel()
            }
        }
    }

    private func perform<T: Decodable>(_ request: URLRequest) async throws -> T {
        let (data, response) = try await session.data(for: request)
        guard let http = response as? HTTPURLResponse else {
            throw EngineClientError.serverError(statusCode: -1, message: "Resposta HTTP inválida.")
        }
        guard (200..<300).contains(http.statusCode) else {
            if let apiErr = try? JSONDecoder().decode(APIErrorPayload.self, from: data) {
                throw EngineClientError.serverError(statusCode: http.statusCode, message: apiErr.message)
            }
            let bodyText = String(data: data, encoding: .utf8) ?? "HTTP \(http.statusCode)"
            throw EngineClientError.serverError(statusCode: http.statusCode, message: bodyText)
        }
        do {
            return try JSONDecoder().decode(T.self, from: data)
        } catch {
            throw EngineClientError.decodingError(error.localizedDescription)
        }
    }
}
