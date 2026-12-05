import Foundation
import XCTest
@testable import Correnteza

final class AppIdentityTests: XCTestCase {
    private var tempRoot: URL!
    private var appSupport: URL!
    private var downloads: URL!
    private var prodDataDir: URL!

    override func setUpWithError() throws {
        try super.setUpWithError()
        tempRoot = FileManager.default.temporaryDirectory
            .appendingPathComponent("correnteza-identity-tests-\(UUID().uuidString)", isDirectory: true)
        appSupport = tempRoot.appendingPathComponent("AppSupport", isDirectory: true)
        downloads = tempRoot.appendingPathComponent("Downloads", isDirectory: true)
        prodDataDir = appSupport.appendingPathComponent("Correnteza", isDirectory: true)
        try FileManager.default.createDirectory(at: prodDataDir, withIntermediateDirectories: true)
        try FileManager.default.createDirectory(at: downloads, withIntermediateDirectories: true)
    }

    override func tearDownWithError() throws {
        if let tempRoot {
            try? FileManager.default.removeItem(at: tempRoot)
        }
        try super.tearDownWithError()
    }

    func testDefaultDebugIdentityAllowed() throws {
        let identity = try AppIdentity.resolveDebug(
            environment: [:],
            applicationSupport: appSupport,
            downloads: downloads
        )
        XCTAssertTrue(identity.isDebug)
        XCTAssertEqual(identity.bundleIdentifier, "com.correnteza.app.debug")
        XCTAssertEqual(
            AppIdentity.canonicalPath(for: identity.dataDirectory),
            AppIdentity.canonicalPath(for: appSupport.appendingPathComponent("Correnteza Debug", isDirectory: true))
        )
        XCTAssertEqual(
            AppIdentity.canonicalPath(for: identity.defaultSavePath!),
            AppIdentity.canonicalPath(for: downloads.appendingPathComponent("Correnteza Debug", isDirectory: true))
        )
    }

    func testIsolatedTestDataDirAllowed() throws {
        let isolated = tempRoot.appendingPathComponent("isolated", isDirectory: true)
        let identity = try AppIdentity.resolveDebug(
            environment: ["CORRENTEZA_TEST_DATA_DIR": isolated.path],
            applicationSupport: appSupport,
            downloads: downloads
        )
        XCTAssertEqual(
            AppIdentity.canonicalPath(for: identity.dataDirectory),
            AppIdentity.canonicalPath(for: isolated.appendingPathComponent("data", isDirectory: true))
        )
        XCTAssertEqual(
            AppIdentity.canonicalPath(for: identity.defaultSavePath!),
            AppIdentity.canonicalPath(for: isolated.appendingPathComponent("downloads", isDirectory: true))
        )
    }

    func testRejectsSymlinkPointingToProductionDataOrDownloads() throws {
        let symlinkToData = tempRoot.appendingPathComponent("link-to-prod-data", isDirectory: true)
        try FileManager.default.createSymbolicLink(at: symlinkToData, withDestinationURL: prodDataDir)

        XCTAssertThrowsError(
            try AppIdentity.resolveDebug(
                environment: ["CORRENTEZA_TEST_DATA_DIR": symlinkToData.path],
                applicationSupport: appSupport,
                downloads: downloads
            )
        ) { err in
            XCTAssertEqual(err as? AppIdentityValidationError, .overlapsProductionDataDirectory)
        }

        let symlinkToDownloads = tempRoot.appendingPathComponent("link-to-downloads", isDirectory: true)
        try FileManager.default.createSymbolicLink(at: symlinkToDownloads, withDestinationURL: downloads)

        XCTAssertThrowsError(
            try AppIdentity.resolveDebug(
                environment: ["CORRENTEZA_TEST_DATA_DIR": symlinkToDownloads.path],
                applicationSupport: appSupport,
                downloads: downloads
            )
        ) { err in
            XCTAssertEqual(err as? AppIdentityValidationError, .overlapsProductionDownloadsDirectory)
        }
    }

    func testRejectsCaseInsensitiveMatch() throws {
        let upperAppSupport = URL(
            fileURLWithPath: appSupport.path.uppercased(),
            isDirectory: true
        )
        let upperProdData = upperAppSupport.appendingPathComponent("CORRENTEZA", isDirectory: true)
        XCTAssertThrowsError(
            try AppIdentity.resolveDebug(
                environment: ["CORRENTEZA_TEST_DATA_DIR": upperProdData.path],
                applicationSupport: appSupport,
                downloads: downloads
            )
        ) { err in
            XCTAssertEqual(err as? AppIdentityValidationError, .overlapsProductionDataDirectory)
        }

        let upperDownloads = URL(fileURLWithPath: downloads.path.uppercased(), isDirectory: true)
        XCTAssertThrowsError(
            try AppIdentity.resolveDebug(
                environment: ["CORRENTEZA_TEST_DATA_DIR": upperDownloads.path],
                applicationSupport: appSupport,
                downloads: downloads
            )
        ) { err in
            XCTAssertEqual(err as? AppIdentityValidationError, .overlapsProductionDownloadsDirectory)
        }
    }

    func testRejectsPathInsideProductionFolders() throws {
        let insideData = prodDataDir.appendingPathComponent("sub/test", isDirectory: true)
        XCTAssertThrowsError(
            try AppIdentity.resolveDebug(
                environment: ["CORRENTEZA_TEST_DATA_DIR": insideData.path],
                applicationSupport: appSupport,
                downloads: downloads
            )
        ) { err in
            XCTAssertEqual(err as? AppIdentityValidationError, .overlapsProductionDataDirectory)
        }

        let insideDownloads = downloads.appendingPathComponent("temp-bench", isDirectory: true)
        XCTAssertThrowsError(
            try AppIdentity.resolveDebug(
                environment: ["CORRENTEZA_TEST_DATA_DIR": insideDownloads.path],
                applicationSupport: appSupport,
                downloads: downloads
            )
        ) { err in
            XCTAssertEqual(err as? AppIdentityValidationError, .overlapsProductionDownloadsDirectory)
        }
    }

    func testRejectsPathContainingProductionFolders() throws {
        XCTAssertThrowsError(
            try AppIdentity.resolveDebug(
                environment: ["CORRENTEZA_TEST_DATA_DIR": appSupport.path],
                applicationSupport: appSupport,
                downloads: downloads
            )
        ) { err in
            XCTAssertEqual(err as? AppIdentityValidationError, .overlapsProductionDataDirectory)
        }

        XCTAssertThrowsError(
            try AppIdentity.resolveDebug(
                environment: ["CORRENTEZA_TEST_DATA_DIR": tempRoot.path],
                applicationSupport: appSupport,
                downloads: downloads
            )
        ) { err in
            XCTAssertTrue(err is AppIdentityValidationError)
        }
    }
}
