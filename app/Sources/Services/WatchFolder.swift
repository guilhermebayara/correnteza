import CoreServices
import Foundation
import Observation

/// Pasta vigiada (decisão de 10/12): um .torrent que aparece na pasta entra em Chegando
/// esperando a escolha. Vigia por evento do sistema (FSEvents), nunca por varredura, e
/// só com o interruptor ligado nos Ajustes.
@MainActor
@Observable
final class WatchFolder {
    enum AfterAdd: String, CaseIterable, Identifiable, Sendable {
        case trash
        case keep
        case subfolder

        var id: String { rawValue }

        var label: String {
            switch self {
            case .trash: return tr("Vai para a Lixeira", "Goes to the Bin")
            case .keep: return tr("Fica na pasta", "Stays in the folder")
            case .subfolder: return tr("Vai para a subpasta “Adicionados”", "Goes to the “Adicionados” subfolder")
            }
        }
    }

    static let subfolderName = "Adicionados"

    private enum Key {
        static let enabled = "watchFolderEnabled"
        static let path = "watchFolderPath"
        static let afterAdd = "watchFolderAfterAdd"
        static let seen = "watchFolderSeen"
    }

    /// Começa desligada: ligada, ela mexeria em arquivos de Downloads sem a pessoa pedir.
    var enabled: Bool {
        didSet {
            guard enabled != oldValue else { return }
            defaults.set(enabled, forKey: Key.enabled)
            restart(baseline: enabled)
        }
    }

    var path: String {
        didSet {
            guard path != oldValue else { return }
            defaults.set(path, forKey: Key.path)
            restart(baseline: true)
        }
    }

    var afterAdd: AfterAdd {
        didSet { defaults.set(afterAdd.rawValue, forKey: Key.afterAdd) }
    }

    @ObservationIgnored private let defaults: UserDefaults
    @ObservationIgnored private let add: @MainActor (URL) async -> Bool
    @ObservationIgnored private let trash: @Sendable (URL) throws -> Void
    @ObservationIgnored private var stream: FSEventStreamRef?
    @ObservationIgnored private var seen: Set<String>
    @ObservationIgnored private var inFlight: Set<String> = []
    @ObservationIgnored private var scanTask: Task<Void, Never>?
    @ObservationIgnored private var rescanRequested = false
    @ObservationIgnored private(set) var isRunning = false

    init(
        defaults: UserDefaults = .standard,
        defaultPath: String = FileManager.default.urls(for: .downloadsDirectory, in: .userDomainMask).first?.path
            ?? NSHomeDirectory() + "/Downloads",
        trash: @escaping @Sendable (URL) throws -> Void = { try FileManager.default.trashItem(at: $0, resultingItemURL: nil) },
        add: @escaping @MainActor (URL) async -> Bool
    ) {
        self.defaults = defaults
        self.add = add
        self.trash = trash
        self.enabled = defaults.bool(forKey: Key.enabled)
        self.path = defaults.string(forKey: Key.path) ?? defaultPath
        self.afterAdd = AfterAdd(rawValue: defaults.string(forKey: Key.afterAdd) ?? "") ?? .trash
        self.seen = Set(defaults.stringArray(forKey: Key.seen) ?? [])
    }

    /// Liga a vigia ao abrir o app, se o interruptor estiver ligado. Um .torrent que chegou
    /// com o app fechado entra agora: a lista do que já foi visto fica nas preferências.
    func start() {
        restart(baseline: false)
    }

    func stop() {
        stopStream()
        scanTask?.cancel()
        scanTask = nil
    }

    private func restart(baseline: Bool) {
        stop()
        guard enabled, !path.isEmpty else { return }
        if baseline {
            // Ao ligar ou trocar a pasta, o que já estava lá não entra: só o que aparecer depois.
            seen = Set(torrentFiles().map(Self.key(for:)))
            saveSeen()
        }
        startStream()
        scan()
    }

    private func startStream() {
        var context = FSEventStreamContext(
            version: 0,
            info: Unmanaged.passUnretained(self).toOpaque(),
            retain: nil,
            release: nil,
            copyDescription: nil
        )
        // Roda sozinho: o sistema avisa quando algo muda na pasta vigiada (FSEvents, com
        // atraso de 1 s para juntar eventos), e só então a pasta é listada uma vez. Fica
        // ligado com a janela aberta ou fechada enquanto o interruptor dos Ajustes estiver
        // ligado; sem timer e sem varredura periódica.
        let callback: FSEventStreamCallback = { _, info, _, _, _, _ in
            guard let info else { return }
            let watcher = Unmanaged<WatchFolder>.fromOpaque(info).takeUnretainedValue()
            MainActor.assumeIsolated { watcher.scan() }
        }
        guard let created = FSEventStreamCreate(
            kCFAllocatorDefault,
            callback,
            &context,
            [path] as CFArray,
            FSEventStreamEventId(kFSEventStreamEventIdSinceNow),
            1.0,
            FSEventStreamCreateFlags(kFSEventStreamCreateFlagFileEvents | kFSEventStreamCreateFlagNoDefer)
        ) else { return }
        FSEventStreamSetDispatchQueue(created, DispatchQueue.main)
        FSEventStreamStart(created)
        stream = created
        isRunning = true
    }

    private func stopStream() {
        guard let stream else { return }
        FSEventStreamStop(stream)
        FSEventStreamInvalidate(stream)
        FSEventStreamRelease(stream)
        self.stream = nil
        isRunning = false
    }

    /// Lista a pasta uma vez e adiciona cada .torrent novo, um de cada vez.
    func scan() {
        guard enabled else { return }
        if scanTask != nil {
            rescanRequested = true
            return
        }
        scanTask = Task { [weak self] in
            await self?.runScan()
        }
    }

    private func runScan() async {
        repeat {
            rescanRequested = false
            let files = torrentFiles()
            let present = Set(files.map(Self.key(for:)))
            // Esquece o que saiu da pasta, para a lista não crescer sem limite.
            if !seen.isSubset(of: present) {
                seen.formIntersection(present)
                saveSeen()
            }
            for file in files {
                if Task.isCancelled { break }
                let key = Self.key(for: file)
                guard !seen.contains(key), inFlight.insert(key).inserted else { continue }
                let added = await add(file)
                inFlight.remove(key)
                // Se o motor ainda não estava pronto, tenta de novo no próximo evento.
                guard added else { continue }
                seen.insert(key)
                saveSeen()
                handleAdded(file)
            }
        } while rescanRequested && !Task.isCancelled
        scanTask = nil
    }

    private func handleAdded(_ file: URL) {
        switch afterAdd {
        case .keep:
            break
        case .trash:
            try? trash(file)
        case .subfolder:
            let folder = file.deletingLastPathComponent().appendingPathComponent(Self.subfolderName, isDirectory: true)
            try? FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
            let target = Self.freeName(for: file.lastPathComponent, in: folder)
            try? FileManager.default.moveItem(at: file, to: target)
        }
    }

    /// Nome livre na subpasta, sem sobrescrever outro .torrent de mesmo nome.
    nonisolated static func freeName(for name: String, in folder: URL) -> URL {
        let base = (name as NSString).deletingPathExtension
        let ext = (name as NSString).pathExtension
        var candidate = folder.appendingPathComponent(name)
        var counter = 2
        while FileManager.default.fileExists(atPath: candidate.path) {
            candidate = folder.appendingPathComponent("\(base) \(counter).\(ext)")
            counter += 1
        }
        return candidate
    }

    private func torrentFiles() -> [URL] {
        let folder = URL(fileURLWithPath: path, isDirectory: true)
        let items = (try? FileManager.default.contentsOfDirectory(
            at: folder,
            includingPropertiesForKeys: [.isRegularFileKey, .fileSizeKey, .contentModificationDateKey],
            options: [.skipsHiddenFiles]
        )) ?? []
        return items.filter {
            $0.pathExtension.lowercased() == "torrent"
                && (try? $0.resourceValues(forKeys: [.isRegularFileKey]).isRegularFile) == true
        }.sorted { $0.lastPathComponent.localizedStandardCompare($1.lastPathComponent) == .orderedAscending }
    }

    /// O mesmo arquivo (nome, tamanho e data) não entra duas vezes.
    nonisolated static func key(for file: URL) -> String {
        let values = try? file.resourceValues(forKeys: [.fileSizeKey, .contentModificationDateKey])
        let size = values?.fileSize ?? 0
        let date = values?.contentModificationDate?.timeIntervalSince1970 ?? 0
        return "\(file.lastPathComponent)|\(size)|\(Int64(date))"
    }

    private func saveSeen() {
        defaults.set(Array(seen).sorted(), forKey: Key.seen)
    }
}
