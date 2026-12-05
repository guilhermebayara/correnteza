import Darwin
import Foundation

enum AppIdentityValidationError: Error, Equatable {
    case overlapsProductionDataDirectory
    case overlapsProductionDownloadsDirectory
}

struct AppIdentity: Sendable {
    let appName: String
    let bundleIdentifier: String
    let isDebug: Bool
    let dataDirectory: URL
    let defaultSavePath: URL?

    static var current: AppIdentity {
        #if DEBUG
        let appSupport = FileManager.default.urls(for: .applicationSupportDirectory, in: .userDomainMask).first!
        let downloads = FileManager.default.urls(for: .downloadsDirectory, in: .userDomainMask).first!
        do {
            return try resolveDebug(
                environment: ProcessInfo.processInfo.environment,
                applicationSupport: appSupport,
                downloads: downloads
            )
        } catch {
            preconditionFailure("Correnteza Debug recusou abrir com caminho que conflita com o app de uso: \(error)")
        }
        #else
        let appSupport = FileManager.default.urls(for: .applicationSupportDirectory, in: .userDomainMask).first!
        return AppIdentity(
            appName: "Correnteza",
            bundleIdentifier: "com.correnteza.app",
            isDebug: false,
            dataDirectory: appSupport.appendingPathComponent("Correnteza", isDirectory: true),
            defaultSavePath: nil
        )
        #endif
    }

    static func resolveDebug(
        environment: [String: String],
        applicationSupport: URL,
        downloads: URL
    ) throws -> AppIdentity {
        let prodDataDir = applicationSupport.appendingPathComponent("Correnteza", isDirectory: true)
        let prodDownloadsDir = downloads

        let envDir = environment["CORRENTEZA_TEST_DATA_DIR"]?
            .trimmingCharacters(in: .whitespacesAndNewlines)

        let dataDir: URL
        let saveDir: URL
        if let envDir, !envDir.isEmpty {
            let root = URL(fileURLWithPath: envDir, isDirectory: true)
            dataDir = root.appendingPathComponent("data", isDirectory: true)
            saveDir = root.appendingPathComponent("downloads", isDirectory: true)

            for candidate in [root, dataDir, saveDir] {
                if pathsOverlap(candidate, prodDataDir) {
                    throw AppIdentityValidationError.overlapsProductionDataDirectory
                }
                if pathsOverlap(candidate, prodDownloadsDir) {
                    throw AppIdentityValidationError.overlapsProductionDownloadsDirectory
                }
            }
        } else {
            dataDir = applicationSupport.appendingPathComponent("Correnteza Debug", isDirectory: true)
            saveDir = downloads.appendingPathComponent("Correnteza Debug", isDirectory: true)

            if pathsOverlap(dataDir, prodDataDir) || pathsOverlap(saveDir, prodDataDir) {
                throw AppIdentityValidationError.overlapsProductionDataDirectory
            }
            if pathsOverlap(dataDir, prodDownloadsDir) || isSameOrAncestorPath(saveDir, of: prodDownloadsDir) {
                throw AppIdentityValidationError.overlapsProductionDownloadsDirectory
            }
        }

        return AppIdentity(
            appName: "Correnteza Debug",
            bundleIdentifier: "com.correnteza.app.debug",
            isDebug: true,
            dataDirectory: dataDir,
            defaultSavePath: saveDir
        )
    }

    static func canonicalPath(for url: URL) -> String {
        let rawPath = url.standardizedFileURL.path
        let components = url.path.split(separator: "/", omittingEmptySubsequences: true).map(String.init)
        var current = "/"

        for part in components {
            if part == "." {
                continue
            }
            if part == ".." {
                if current != "/" {
                    current = (current as NSString).deletingLastPathComponent
                    if current.isEmpty { current = "/" }
                }
                continue
            }
            let next = current == "/" ? "/\(part)" : "\(current)/\(part)"
            if let resolved = realPathIfExists(next) {
                current = resolved
            } else {
                current = next
            }
        }

        if current == "/" {
            return "/"
        }
        let normalized = URL(fileURLWithPath: current).standardizedFileURL.path
        if normalized.count > 1 && normalized.hasSuffix("/") {
            return String(normalized.dropLast())
        }
        return normalized.isEmpty ? rawPath : normalized
    }

    static func pathsOverlap(_ lhs: URL, _ rhs: URL) -> Bool {
        let left = canonicalPath(for: lhs).lowercased()
        let right = canonicalPath(for: rhs).lowercased()
        return isSameOrContains(left, right) || isSameOrContains(right, left)
    }

    static func isSameOrAncestorPath(_ candidate: URL, of target: URL) -> Bool {
        let cand = canonicalPath(for: candidate).lowercased()
        let targ = canonicalPath(for: target).lowercased()
        return isSameOrContains(cand, targ)
    }

    private static func isSameOrContains(_ ancestor: String, _ descendant: String) -> Bool {
        if ancestor == descendant {
            return true
        }
        if ancestor == "/" {
            return true
        }
        return descendant.hasPrefix(ancestor + "/")
    }

    private static func realPathIfExists(_ path: String) -> String? {
        guard let cStr = Darwin.realpath(path, nil) else {
            return nil
        }
        defer { free(cStr) }
        return String(cString: cStr)
    }
}
