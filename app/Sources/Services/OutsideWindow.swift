import AppKit
import IOKit.pwr_mgt
import Observation
import ServiceManagement
import UserNotifications

/// Texto curto da velocidade para o selo do Dock e para a barra de menus (decisão de 10/12):
/// só o que está se movendo, em MB/s sem a unidade, uma casa até 9,9 e inteiro a partir de 10.
enum SpeedBadge {
    static func text(download: Int64, upload: Int64) -> String? {
        var parts: [String] = []
        if download > 0 { parts.append("↓" + number(download)) }
        if upload > 0 { parts.append("↑" + number(upload)) }
        return parts.isEmpty ? nil : parts.joined(separator: " ")
    }

    /// Bytes por segundo em MB/s (base 1000, como o resto do app).
    static func number(_ bytesPerSecond: Int64) -> String {
        let megabytes = Double(bytesPerSecond) / 1_000_000
        let tenths = max(1, (megabytes * 10).rounded())
        if tenths >= 100 {
            return String(Int((megabytes).rounded()))
        }
        let whole = Int(tenths) / 10
        let decimal = Int(tenths) % 10
        return "\(whole),\(decimal)"
    }
}

/// Selo do Dock: troca o texto só quando ele muda.
@MainActor
final class DockBadge {
    private(set) var current: String?
    private let apply: @MainActor (String?) -> Void

    init(apply: @escaping @MainActor (String?) -> Void = { NSApp.dockTile.badgeLabel = $0 }) {
        self.apply = apply
    }

    func update(download: Int64, upload: Int64) {
        let next = SpeedBadge.text(download: download, upload: upload)
        guard next != current else { return }
        current = next
        apply(next)
    }
}

/// Os três ajustes de "Fora da janela". Começam ligados (leitura do chat mantida pelo coordenador).
@MainActor
@Observable
final class OutsidePreferences {
    private enum Key {
        static let speedInMenuBar = "speedInMenuBar"
        static let keepAwake = "keepAwakeWhileDownloading"
        static let loginInitialized = "openAtLoginInitialized"
        static let showInMenuBar = "showInMenuBar"
    }

    /// Item na barra de menus (pedido de 11/12): ligado por padrão, a pessoa pode ocultar nos Ajustes.
    var showInMenuBar: Bool {
        didSet { defaults.set(showInMenuBar, forKey: Key.showInMenuBar) }
    }

    var speedInMenuBar: Bool {
        didSet { defaults.set(speedInMenuBar, forKey: Key.speedInMenuBar) }
    }

    var keepAwake: Bool {
        didSet { defaults.set(keepAwake, forKey: Key.keepAwake) }
    }

    /// Lido do sistema: a pessoa pode tirar o Maré dos itens de início nos Ajustes do Sistema.
    private(set) var openAtLogin: Bool

    /// O sistema não deixa o Maré pôr o selo no ícone (avisos negados ou selo desligado).
    /// Relido quando o app volta a ficar ativo e ao abrir os Ajustes, sem timer.
    private(set) var dockBadgeBlocked = false

    static func badgeIsBlocked(authorization: UNAuthorizationStatus, badgeSetting: UNNotificationSetting) -> Bool {
        authorization == .denied || badgeSetting == .disabled
    }

    func setDockBadgeBlocked(_ blocked: Bool) {
        if dockBadgeBlocked != blocked { dockBadgeBlocked = blocked }
    }

    func refreshDockBadgePermission() {
        UNUserNotificationCenter.current().getNotificationSettings { settings in
            let blocked = Self.badgeIsBlocked(
                authorization: settings.authorizationStatus, badgeSetting: settings.badgeSetting
            )
            Task { @MainActor in self.setDockBadgeBlocked(blocked) }
        }
    }

    static let notificationSettingsURL = URL(string: "x-apple.systempreferences:com.apple.Notifications-Settings.extension")!

    @ObservationIgnored private let defaults: UserDefaults
    @ObservationIgnored private let login: LoginItem

    init(defaults: UserDefaults = .standard, login: LoginItem = .mainApp) {
        self.defaults = defaults
        self.login = login
        speedInMenuBar = defaults.object(forKey: Key.speedInMenuBar) as? Bool ?? true
        keepAwake = defaults.object(forKey: Key.keepAwake) as? Bool ?? true
        showInMenuBar = defaults.object(forKey: Key.showInMenuBar) as? Bool ?? true
        openAtLogin = login.isEnabled()
    }

    /// Na primeira abertura, o interruptor começa ligado: registra o item de início uma vez.
    /// Depois disso, vale o que a pessoa escolheu (ou o que o sistema diz).
    func applyLoginDefaultOnce() {
        guard defaults.object(forKey: Key.loginInitialized) == nil else {
            refreshLogin()
            return
        }
        defaults.set(true, forKey: Key.loginInitialized)
        setOpenAtLogin(true)
    }

    func setOpenAtLogin(_ enabled: Bool) {
        if enabled {
            try? login.register()
        } else {
            try? login.unregister()
        }
        refreshLogin()
    }

    func refreshLogin() {
        let enabled = login.isEnabled()
        if openAtLogin != enabled { openAtLogin = enabled }
    }
}

/// Item de início do sistema. Em teste, um falso; no app, `SMAppService.mainApp`.
struct LoginItem: Sendable {
    let isEnabled: @Sendable @MainActor () -> Bool
    let register: @Sendable @MainActor () throws -> Void
    let unregister: @Sendable @MainActor () throws -> Void

    static let mainApp = LoginItem(
        isEnabled: { SMAppService.mainApp.status == .enabled },
        register: { try SMAppService.mainApp.register() },
        unregister: { try SMAppService.mainApp.unregister() }
    )

    /// Abertura pelo item de início: o app abre sem janela (decisão de 10/12).
    static func launchedAtLogin() -> Bool {
        guard let event = NSAppleEventManager.shared().currentAppleEvent else { return false }
        return event.eventID == kAEOpenApplication
            && event.paramDescriptor(forKeyword: keyAEPropData)?.enumCodeValue == keyAELaunchedAsLogInItem
    }
}

/// Mantém o Mac acordado só enquanto algo está chegando. A tela pode apagar: a asserção
/// impede o repouso por inatividade do sistema, e não o da tela. Semear sozinho não segura.
@MainActor
@Observable
final class KeepAwake {
    private(set) var isHolding = false
    @ObservationIgnored private var assertion: IOPMAssertionID = 0
    @ObservationIgnored private let create: @MainActor () -> IOPMAssertionID?
    @ObservationIgnored private let release: @MainActor (IOPMAssertionID) -> Void

    init(
        create: @escaping @MainActor () -> IOPMAssertionID? = {
            var id: IOPMAssertionID = 0
            let result = IOPMAssertionCreateWithName(
                kIOPMAssertionTypePreventUserIdleSystemSleep as CFString,
                IOPMAssertionLevel(kIOPMAssertionLevelOn),
                "Maré baixando" as CFString,
                &id
            )
            return result == kIOReturnSuccess ? id : nil
        },
        release: @escaping @MainActor (IOPMAssertionID) -> Void = { _ = IOPMAssertionRelease($0) }
    ) {
        self.create = create
        self.release = release
    }

    /// Chamado quando muda o ajuste ou o estado de "algo chegando"; sem timer.
    func update(enabled: Bool, arriving: Bool) {
        let wanted = enabled && arriving
        guard wanted != isHolding else { return }
        if wanted {
            guard let id = create() else { return }
            assertion = id
            isHolding = true
        } else {
            release(assertion)
            assertion = 0
            isHolding = false
        }
    }
}

/// Repete `onChange` sempre que um valor observado muda, sem timer: a observação
/// é refeita a cada mudança (withObservationTracking).
@MainActor
func observeChanges<Value: Equatable>(
    _ read: @escaping @MainActor () -> Value,
    onChange: @escaping @MainActor (Value) -> Void
) {
    let value = withObservationTracking {
        read()
    } onChange: {
        Task { @MainActor in observeChanges(read, onChange: onChange) }
    }
    onChange(value)
}
