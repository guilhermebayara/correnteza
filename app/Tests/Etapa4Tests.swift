import AppKit
import IOKit.pwr_mgt
import UserNotifications
import XCTest
@testable import Mare

@MainActor
final class Etapa4Tests: XCTestCase {
    // MARK: - Selo do Dock

    func testSpeedBadgeFormat() {
        XCTAssertEqual(SpeedBadge.number(9_800_000), "9,8")
        XCTAssertEqual(SpeedBadge.number(9_940_000), "9,9")
        XCTAssertEqual(SpeedBadge.number(9_960_000), "10")
        XCTAssertEqual(SpeedBadge.number(10_000_000), "10")
        XCTAssertEqual(SpeedBadge.number(12_600_000), "13")
        // Abaixo de 0,1 aparece 0,1.
        XCTAssertEqual(SpeedBadge.number(1), "0,1")
        XCTAssertEqual(SpeedBadge.number(40_000), "0,1")
        XCTAssertEqual(SpeedBadge.number(150_000), "0,2")
    }

    func testSpeedBadgeShowsOnlyWhatMoves() {
        XCTAssertEqual(SpeedBadge.text(download: 9_800_000, upload: 1_100_000), "↓9,8 ↑1,1")
        XCTAssertEqual(SpeedBadge.text(download: 0, upload: 1_100_000), "↑1,1")
        XCTAssertEqual(SpeedBadge.text(download: 9_800_000, upload: 0), "↓9,8")
        XCTAssertNil(SpeedBadge.text(download: 0, upload: 0))
    }

    func testDockBadgeUpdatesOnlyWhenTheTextChanges() {
        var applied: [String?] = []
        let badge = DockBadge { applied.append($0) }
        badge.update(download: 9_800_000, upload: 0)
        badge.update(download: 9_810_000, upload: 0)
        badge.update(download: 9_800_000, upload: 1_100_000)
        badge.update(download: 0, upload: 0)
        badge.update(download: 0, upload: 0)
        XCTAssertEqual(applied, ["↓9,8", "↓9,8 ↑1,1", nil])
    }

    // MARK: - Aviso de concluído

    func testCompletionNoticeText() throws {
        let torrent = try sampleTorrent(name: "The Expanse S03 1080p", savePath: "/tmp/Séries", totalBytes: 28_400_000_000)
        let notice = CompletionNotice(name: torrent.name, torrent: torrent)
        XCTAssertEqual(notice.title, "The Expanse S03 1080p chegou")
        XCTAssertEqual(notice.body, "28,4 GB em Séries. Começa a devolver.")
        XCTAssertEqual(CompletionNotice(name: "Sumiu", torrent: nil).body, "Começa a devolver.")
    }

    func testNotificationBodyClickShowsTheItemAndActionsNeedTheTorrent() {
        let manager = NotificationManager.shared
        var shown: [String] = []
        let previousShow = manager.onShowItem
        let previousLookup = manager.torrentLookup
        defer {
            manager.onShowItem = previousShow
            manager.torrentLookup = previousLookup
        }
        manager.onShowItem = { shown.append($0) }
        manager.torrentLookup = { _ in nil }
        manager.handle(action: "com.apple.UNNotificationDefaultActionIdentifier", infoHash: "abc")
        manager.handle(action: NotificationManager.openActionID, infoHash: "abc")
        manager.handle(action: NotificationManager.revealActionID, infoHash: "abc")
        XCTAssertEqual(shown, ["abc"])
    }

    func testRevealSelectsTheItemInItsStageAndForgetsAMissingOne() throws {
        let store = TorrentStore(session: StubURLProtocol.makeSession(), windowVisible: false, completionNotifier: { _, _ in })
        let ready = try sampleTorrent(name: "Pronto", savePath: "/tmp", totalBytes: 10, status: "seeding", completed: true)
        store.torrents = [ready]
        store.selectedFilter = .arriving
        store.reveal(torrentID: ready.id)
        XCTAssertEqual(store.selectedFilter, .ready)
        XCTAssertEqual(store.selectedTorrentIDs, [ready.id])
        XCTAssertEqual(store.revealRequest?.torrentID, ready.id)

        store.reveal(torrentID: "apagado")
        XCTAssertNil(store.revealRequest)
    }

    // MARK: - Sono

    func testKeepAwakeHoldsOnlyWhileArrivingAndEnabled() {
        var created = 0
        var released: [IOPMAssertionID] = []
        let keepAwake = KeepAwake(create: { created += 1; return IOPMAssertionID(created) }, release: { released.append($0) })
        keepAwake.update(enabled: true, arriving: false)
        XCTAssertFalse(keepAwake.isHolding, "Semear sozinho não segura o Mac acordado")
        keepAwake.update(enabled: true, arriving: true)
        keepAwake.update(enabled: true, arriving: true)
        XCTAssertTrue(keepAwake.isHolding)
        XCTAssertEqual(created, 1)
        keepAwake.update(enabled: true, arriving: false)
        XCTAssertFalse(keepAwake.isHolding)
        XCTAssertEqual(released, [1])
        keepAwake.update(enabled: false, arriving: true)
        XCTAssertFalse(keepAwake.isHolding)
        XCTAssertEqual(created, 1)
    }

    // MARK: - Ajustes

    func testOutsidePreferencesStartOnAndRegisterLoginOnlyOnce() throws {
        let defaults = try XCTUnwrap(UserDefaults(suiteName: "mare.test.\(UUID().uuidString)"))
        let state = LoginState()
        let login = LoginItem(
            isEnabled: { state.enabled },
            register: { state.registers += 1; state.enabled = true },
            unregister: { state.enabled = false }
        )
        let prefs = OutsidePreferences(defaults: defaults, login: login)
        XCTAssertTrue(prefs.speedInMenuBar)
        XCTAssertTrue(prefs.keepAwake)
        XCTAssertFalse(prefs.openAtLogin)

        prefs.applyLoginDefaultOnce()
        XCTAssertTrue(prefs.openAtLogin)
        prefs.setOpenAtLogin(false)
        XCTAssertFalse(prefs.openAtLogin)

        let again = OutsidePreferences(defaults: defaults, login: login)
        again.applyLoginDefaultOnce()
        XCTAssertFalse(again.openAtLogin, "Desligado pela pessoa, não volta a ligar sozinho")
        XCTAssertEqual(state.registers, 1)

        again.speedInMenuBar = false
        XCTAssertFalse(OutsidePreferences(defaults: defaults, login: login).speedInMenuBar)
    }

    func testDockBadgeLineShowsOnlyWhenTheSystemBlocksTheBadge() {
        XCTAssertTrue(OutsidePreferences.badgeIsBlocked(authorization: .denied, badgeSetting: .enabled))
        XCTAssertTrue(OutsidePreferences.badgeIsBlocked(authorization: .authorized, badgeSetting: .disabled))
        XCTAssertFalse(OutsidePreferences.badgeIsBlocked(authorization: .authorized, badgeSetting: .enabled))
        XCTAssertFalse(OutsidePreferences.badgeIsBlocked(authorization: .notDetermined, badgeSetting: .notSupported))
        XCTAssertFalse(OutsidePreferences.badgeIsBlocked(authorization: .provisional, badgeSetting: .enabled))
    }

    // MARK: - Ajuda

    private func sampleTorrent(
        name: String, savePath: String, totalBytes: Int64, status: String = "downloading", completed: Bool = false
    ) throws -> Torrent {
        let data = try JSONSerialization.data(withJSONObject: [
            "infoHash": UUID().uuidString, "name": name, "status": status,
            "isCompleted": completed, "progress": completed ? 1.0 : 0.5, "totalBytes": totalBytes,
            "downloadedBytes": completed ? totalBytes : 0,
            "downloadSpeed": 0, "uploadSpeed": 0, "activePeers": 0, "totalPeers": 0,
            "savePath": savePath, "addedAt": "2026-12-10T15:00:00Z", "hasMetadata": true, "files": [],
        ])
        return try JSONDecoder().decode(Torrent.self, from: data)
    }
}

@MainActor
private final class LoginState {
    var enabled = false
    var registers = 0
}
