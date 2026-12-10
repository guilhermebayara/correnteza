import Darwin
import Foundation

/// Manda para a Lixeira os arquivos que o motor conferiu como do torrent e tira
/// as pastas da árvore que ficaram vazias. Tudo que sai vai para a Lixeira, onde
/// dá para recuperar; a pasta vazia sai por rmdir, que recusa pasta com conteúdo.
struct FileTrasher: Sendable {
    var trashItem: @Sendable (URL) throws -> Void

    static let system = FileTrasher { url in
        try FileManager.default.trashItem(at: url, resultingItemURL: nil)
    }

    /// Devolve o texto do que não foi para a Lixeira, ou nil quando foi tudo.
    func trash(files: [String], dirs: [String]) -> String? {
        let manager = FileManager.default
        var failedFiles = 0
        var failedDirs = 0
        var firstError: String?
        func note(_ message: String) {
            if firstError == nil { firstError = message }
        }
        for path in files {
            // Só o arquivo que já sumiu fica de fora sem aviso; não conseguir
            // consultar (sem permissão, por exemplo) conta como falha.
            switch Self.lstatType(path) {
            case .failure(let e) where e.code == ENOENT:
                continue
            case .failure(let e):
                failedFiles += 1
                note(String(cString: strerror(e.code)))
                continue
            case .success:
                break
            }
            do {
                try trashItem(URL(fileURLWithPath: path))
            } catch {
                failedFiles += 1
                note(error.localizedDescription)
            }
        }
        for dir in dirs {
            switch Self.lstatType(dir) {
            case .failure(let e) where e.code == ENOENT:
                continue
            case .failure(let e):
                failedDirs += 1
                note(String(cString: strerror(e.code)))
                continue
            case .success(let type):
                guard type == S_IFDIR else { continue }
            }
            let names: [String]
            do {
                names = try manager.contentsOfDirectory(atPath: dir)
            } catch {
                failedDirs += 1
                note(error.localizedDescription)
                continue
            }
            if names.isEmpty {
                if Darwin.rmdir(dir) != 0 {
                    // Pasta que ganhou conteúdo nesse meio tempo fica, sem aviso.
                    let code = errno
                    if code != ENOENT, code != ENOTEMPTY, code != EEXIST {
                        failedDirs += 1
                        note(String(cString: strerror(code)))
                    }
                }
            } else if names == [".DS_Store"] {
                // Só o .DS_Store que o Finder cria ao abrir a pasta: a pasta vai
                // inteira para a Lixeira.
                let ds = (dir as NSString).appendingPathComponent(".DS_Store")
                switch Self.lstatType(ds) {
                case .success(let type) where type == S_IFREG:
                    break
                case .failure(let e) where e.code != ENOENT:
                    // Sem resposta sobre o .DS_Store, a pasta fica e entra no aviso.
                    failedDirs += 1
                    note(String(cString: strerror(e.code)))
                    continue
                default:
                    continue
                }
                do {
                    try trashItem(URL(fileURLWithPath: dir, isDirectory: true))
                } catch {
                    failedDirs += 1
                    note(error.localizedDescription)
                }
            }
        }
        guard failedFiles > 0 || failedDirs > 0 else { return nil }
        var parts: [String] = []
        if failedFiles > 0 {
            parts.append(failedFiles == 1 ? "1 arquivo" : "\(failedFiles) arquivos")
        }
        if failedDirs > 0 {
            parts.append(failedDirs == 1 ? "1 pasta" : "\(failedDirs) pastas")
        }
        let verb = failedFiles + failedDirs == 1 ? "não foi" : "não foram"
        return "Saiu da lista, mas \(parts.joined(separator: " e ")) \(verb) para a Lixeira: \(firstError ?? "erro desconhecido")"
    }

    /// O tipo do item sem seguir link, ou o errno de lstat.
    static func lstatType(_ path: String) -> Result<mode_t, Int32Error> {
        var st = stat()
        guard Darwin.lstat(path, &st) == 0 else { return .failure(Int32Error(errno)) }
        return .success(st.st_mode & S_IFMT)
    }
}

/// errno embrulhado para caber em Result.
struct Int32Error: Error, Equatable {
    let code: Int32
    init(_ code: Int32) { self.code = code }
}
