import Foundation
import XCTest
@testable import Mare

final class FileTrasherTests: XCTestCase {
    private func makeTree() throws -> URL {
        let root = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        try FileManager.default.createDirectory(at: root.appendingPathComponent("Album/cd1"), withIntermediateDirectories: true)
        try FileManager.default.createDirectory(at: root.appendingPathComponent("Album/capa"), withIntermediateDirectories: true)
        try FileManager.default.createDirectory(at: root.appendingPathComponent("Album/notas"), withIntermediateDirectories: true)
        try Data("a".utf8).write(to: root.appendingPathComponent("Album/cd1/a.flac"))
        try Data("b".utf8).write(to: root.appendingPathComponent("Album/capa/b.jpg"))
        try Data("x".utf8).write(to: root.appendingPathComponent("Album/capa/.DS_Store"))
        try Data("meu".utf8).write(to: root.appendingPathComponent("Album/notas/minhas.txt"))
        return root
    }

    /// Os arquivos listados vão para a Lixeira; a pasta vazia sai, a pasta com só o
    /// .DS_Store vai para a Lixeira e a pasta com arquivo pessoal fica.
    func testTrashesListedFilesAndCleansFolders() throws {
        let root = try makeTree()
        defer { try? FileManager.default.removeItem(at: root) }
        let trashed = OSAllocatedUnfairLockBox()
        let trasher = FileTrasher { url in
            trashed.append(url.path)
            try FileManager.default.removeItem(at: url)
        }
        let album = root.appendingPathComponent("Album").path
        let problem = trasher.trash(
            files: [album + "/cd1/a.flac", album + "/capa/b.jpg", album + "/sumiu.bin"],
            dirs: [album + "/capa", album + "/cd1", album + "/notas", album]
        )
        XCTAssertNil(problem)
        XCTAssertEqual(trashed.values, [album + "/cd1/a.flac", album + "/capa/b.jpg", album + "/capa"])
        XCTAssertFalse(FileManager.default.fileExists(atPath: album + "/cd1"))
        XCTAssertTrue(FileManager.default.fileExists(atPath: album + "/notas/minhas.txt"))
        XCTAssertTrue(FileManager.default.fileExists(atPath: album))
    }

    /// Falha ao mandar para a Lixeira vira texto com a contagem, e o arquivo fica.
    func testReportsFilesThatStayed() throws {
        let root = try makeTree()
        defer { try? FileManager.default.removeItem(at: root) }
        let trasher = FileTrasher { _ in throw CocoaError(.fileWriteNoPermission) }
        let album = root.appendingPathComponent("Album").path
        let problem = trasher.trash(files: [album + "/cd1/a.flac"], dirs: [album + "/cd1"])
        XCTAssertNotNil(problem)
        XCTAssertTrue(problem?.contains("1 arquivo não foi para a Lixeira") == true)
        XCTAssertTrue(FileManager.default.fileExists(atPath: album + "/cd1/a.flac"))
    }

    /// Sem permissão para consultar o arquivo, ele fica e o texto conta a falha;
    /// só o arquivo que já sumiu passa sem aviso.
    func testPermissionErrorIsNotTreatedAsMissing() throws {
        let root = try makeTree()
        let locked = root.appendingPathComponent("Album/cd1")
        defer {
            try? FileManager.default.setAttributes([.posixPermissions: 0o755], ofItemAtPath: locked.path)
            try? FileManager.default.removeItem(at: root)
        }
        try FileManager.default.setAttributes([.posixPermissions: 0o000], ofItemAtPath: locked.path)
        let trashed = OSAllocatedUnfairLockBox()
        let trasher = FileTrasher { url in trashed.append(url.path) }
        let album = root.appendingPathComponent("Album").path
        let problem = trasher.trash(files: [album + "/cd1/a.flac", album + "/sumiu.bin"], dirs: [])
        XCTAssertTrue(problem?.contains("1 arquivo não foi para a Lixeira") == true, problem ?? "nil")
        XCTAssertEqual(trashed.values, [])
    }

    /// Falha ao mandar para a Lixeira a pasta com só o .DS_Store entra no texto.
    func testReportsFolderThatStayed() throws {
        let root = try makeTree()
        defer { try? FileManager.default.removeItem(at: root) }
        try FileManager.default.removeItem(at: root.appendingPathComponent("Album/capa/b.jpg"))
        let trasher = FileTrasher { _ in throw CocoaError(.fileWriteNoPermission) }
        let album = root.appendingPathComponent("Album").path
        let problem = trasher.trash(files: [], dirs: [album + "/capa"])
        XCTAssertTrue(problem?.contains("1 pasta não foi para a Lixeira") == true, problem ?? "nil")
        XCTAssertTrue(FileManager.default.fileExists(atPath: album + "/capa/.DS_Store"))
    }

    /// Sem resposta sobre o .DS_Store (pasta listável, mas sem travessia), a pasta
    /// fica e entra no aviso.
    func testReportsFolderWhenDSStoreCannotBeInspected() throws {
        let root = try makeTree()
        let capa = root.appendingPathComponent("Album/capa")
        defer {
            try? FileManager.default.setAttributes([.posixPermissions: 0o755], ofItemAtPath: capa.path)
            try? FileManager.default.removeItem(at: root)
        }
        try FileManager.default.removeItem(at: capa.appendingPathComponent("b.jpg"))
        // Leitura sem execução: lista os nomes, mas lstat da entrada falha.
        try FileManager.default.setAttributes([.posixPermissions: 0o444], ofItemAtPath: capa.path)
        let trashed = OSAllocatedUnfairLockBox()
        let trasher = FileTrasher { url in trashed.append(url.path) }
        let problem = trasher.trash(files: [], dirs: [capa.path])
        XCTAssertTrue(problem?.contains("1 pasta não foi para a Lixeira") == true, problem ?? "nil")
        XCTAssertEqual(trashed.values, [])
    }
}

/// Lista protegida para o teste juntar o que foi para a Lixeira.
private final class OSAllocatedUnfairLockBox: @unchecked Sendable {
    private let lock = NSLock()
    private var items: [String] = []
    func append(_ value: String) { lock.lock(); items.append(value); lock.unlock() }
    var values: [String] { lock.lock(); defer { lock.unlock() }; return items }
}
