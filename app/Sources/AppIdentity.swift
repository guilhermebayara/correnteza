import Foundation

struct AppIdentity: Sendable {
    let appName: String
    let bundleIdentifier: String
    let isDebug: Bool
    let dataDirectory: URL
    let defaultSavePath: URL?

    static var current: AppIdentity {
        #if DEBUG
        let envDir = ProcessInfo.processInfo.environment["CORRENTEZA_TEST_DATA_DIR"]?
            .trimmingCharacters(in: .whitespacesAndNewlines)
        let dataDir: URL
        let saveDir: URL
        if let envDir, !envDir.isEmpty {
            let root = URL(fileURLWithPath: envDir, isDirectory: true)
            dataDir = root.appendingPathComponent("data", isDirectory: true)
            saveDir = root.appendingPathComponent("downloads", isDirectory: true)
        } else {
            let appSupport = FileManager.default.urls(for: .applicationSupportDirectory, in: .userDomainMask).first!
            let downloads = FileManager.default.urls(for: .downloadsDirectory, in: .userDomainMask).first!
            dataDir = appSupport.appendingPathComponent("Correnteza Debug", isDirectory: true)
            saveDir = downloads.appendingPathComponent("Correnteza Debug", isDirectory: true)
        }

        let prodDataDir = FileManager.default.urls(for: .applicationSupportDirectory, in: .userDomainMask).first!
            .appendingPathComponent("Correnteza", isDirectory: true)
            .standardizedFileURL.path
        let prodDownloadsDir = FileManager.default.urls(for: .downloadsDirectory, in: .userDomainMask).first!
            .standardizedFileURL.path

        precondition(
            dataDir.standardizedFileURL.path != prodDataDir,
            "Correnteza Debug não pode usar a pasta de dados do app de uso."
        )
        precondition(
            saveDir.standardizedFileURL.path != prodDownloadsDir,
            "Correnteza Debug não pode usar a pasta Downloads do app de uso."
        )

        return AppIdentity(
            appName: "Correnteza Debug",
            bundleIdentifier: "com.correnteza.app.debug",
            isDebug: true,
            dataDirectory: dataDir,
            defaultSavePath: saveDir
        )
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
}
