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
        var failed = 0
        var firstError: String?
        for path in files {
            // Arquivo que já sumiu não conta como falha.
            guard (try? manager.attributesOfItem(atPath: path)) != nil else { continue }
            do {
                try trashItem(URL(fileURLWithPath: path))
            } catch {
                failed += 1
                if firstError == nil { firstError = error.localizedDescription }
            }
        }
        for dir in dirs {
            guard
                let attributes = try? manager.attributesOfItem(atPath: dir),
                attributes[.type] as? FileAttributeType == .typeDirectory,
                let names = try? manager.contentsOfDirectory(atPath: dir)
            else { continue }
            if names.isEmpty {
                _ = Darwin.rmdir(dir)
            } else if names == [".DS_Store"] {
                // Só o .DS_Store que o Finder cria ao abrir a pasta: a pasta vai
                // inteira para a Lixeira.
                let ds = (dir as NSString).appendingPathComponent(".DS_Store")
                if (try? manager.attributesOfItem(atPath: ds))?[.type] as? FileAttributeType == .typeRegular {
                    try? trashItem(URL(fileURLWithPath: dir, isDirectory: true))
                }
            }
        }
        guard failed > 0 else { return nil }
        let count = failed == 1 ? "1 arquivo não foi" : "\(failed) arquivos não foram"
        return "Saiu da lista, mas \(count) para a Lixeira: \(firstError ?? "erro desconhecido")"
    }
}
