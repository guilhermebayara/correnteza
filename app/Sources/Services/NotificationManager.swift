import Foundation
import UserNotifications

/// Texto do aviso de download concluído (B-Aviso, decisão de 10/12).
struct CompletionNotice: Equatable, Sendable {
    let title: String
    let body: String

    init(name: String, torrent: Torrent?) {
        title = tr("\(name) chegou", "\(name) has arrived")
        if let torrent {
            let folder = FolderDisplay.name(torrent.savePath)
            body = tr("\(Formatters.bytes(torrent.totalBytes)) em \(folder). Começa a devolver.",
                      "\(Formatters.bytes(torrent.totalBytes)) in \(folder). Now giving back.")
        } else {
            body = tr("Começa a devolver.", "Now giving back.")
        }
    }
}

@MainActor
final class NotificationManager: NSObject, UNUserNotificationCenterDelegate {
    static let shared = NotificationManager()

    static let categoryID = "completed"
    static let openActionID = "open"
    static let revealActionID = "reveal"
    nonisolated private static let infoHashKey = "infoHash"

    private var hasRequestedAuthorization = false
    /// Torrent do aviso, procurado no store na hora (o item pode ter mudado ou sumido).
    var torrentLookup: @MainActor (String) -> Torrent? = { _ in nil }
    /// Clique no corpo: abre a janela no item, ou sem marca se ele sumiu.
    var onShowItem: @MainActor (String) -> Void = { _ in }

    private override init() {
        super.init()
    }

    func configure() {
        let center = UNUserNotificationCenter.current()
        center.delegate = self
        let open = UNNotificationAction(identifier: Self.openActionID, title: tr("Abrir", "Open"), options: [])
        let reveal = UNNotificationAction(identifier: Self.revealActionID, title: tr("Mostrar no Finder", "Show in Finder"), options: [])
        center.setNotificationCategories([
            UNNotificationCategory(identifier: Self.categoryID, actions: [open, reveal], intentIdentifiers: [], options: []),
        ])
        guard !hasRequestedAuthorization else { return }
        hasRequestedAuthorization = true
        center.requestAuthorization(options: [.alert, .sound, .badge]) { _, _ in }
    }

    func notifyDownloadCompleted(torrentName: String, infoHash: String) {
        let notice = CompletionNotice(name: torrentName, torrent: torrentLookup(infoHash))
        let content = UNMutableNotificationContent()
        content.title = notice.title
        content.body = notice.body
        content.sound = .default
        content.categoryIdentifier = Self.categoryID
        content.userInfo = [Self.infoHashKey: infoHash]

        // Cada download tem o seu aviso.
        let request = UNNotificationRequest(identifier: "completed-\(infoHash)", content: content, trigger: nil)
        UNUserNotificationCenter.current().add(request)
    }

    nonisolated func userNotificationCenter(
        _ center: UNUserNotificationCenter,
        willPresent notification: UNNotification,
        withCompletionHandler completionHandler: @escaping (UNNotificationPresentationOptions) -> Void
    ) {
        completionHandler([.banner, .sound])
    }

    nonisolated func userNotificationCenter(
        _ center: UNUserNotificationCenter,
        didReceive response: UNNotificationResponse
    ) async {
        let infoHash = response.notification.request.content.userInfo[Self.infoHashKey] as? String
        let action = response.actionIdentifier
        await MainActor.run {
            self.handle(action: action, infoHash: infoHash)
        }
    }

    func handle(action: String, infoHash: String?) {
        guard let infoHash else { return }
        switch action {
        case Self.openActionID:
            if let torrent = torrentLookup(infoHash) { TorrentLocation.open(torrent) }
        case Self.revealActionID:
            if let torrent = torrentLookup(infoHash) { TorrentLocation.reveal(torrent) }
        case UNNotificationDefaultActionIdentifier:
            onShowItem(infoHash)
        default:
            break
        }
    }
}
