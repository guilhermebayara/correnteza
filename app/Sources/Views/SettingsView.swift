import SwiftUI

/// Janela de Ajustes (Cmd-vírgula, B-Ajustes, decisão de 10/12). Downloads é gravado no
/// motor; a pasta vigiada fica nas preferências do app.
struct SettingsView: View {
    @Environment(TorrentStore.self) private var store
    @Bindable var watchFolder: WatchFolder
    @Bindable var outside: OutsidePreferences
    @AppStorage(AppearanceChoice.defaultsKey) private var appearance: AppearanceChoice = .system
    @State private var magnet = MagnetHandler()

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 0) {
                sectionTitle(tr("Aparência", "Appearance"))
                card {
                    HStack(spacing: 14) {
                        ForEach(AppearanceChoice.allCases) { choice in
                            AppearanceOption(choice: choice, selected: appearance == choice) {
                                appearance = choice
                                choice.apply()
                            }
                        }
                        Spacer(minLength: 0)
                    }
                    .padding(16)
                }

                sectionTitle(tr("Downloads", "Downloads"))
                    .padding(.top, 22)
                card {
                    settingRow(title: tr("Salvar em", "Save to"), detail: tr("A janela de escolha começa por esta pasta.", "The choose window starts in this folder.")) {
                        FolderButton(path: store.settings?.defaultSavePath ?? "", enabled: engineReady) {
                            chooseFolder(startingAt: store.settings?.defaultSavePath ?? "") {
                                SettingsUpdate(defaultSavePath: $0)
                            }
                        }
                        .frame(width: 260)
                    }
                    WindowDivider()
                    settingRow(
                        title: tr("Baixar antes numa pasta de incompletos", "Download to an incomplete folder first"),
                        detail: tr("Ao terminar, os arquivos passam para a pasta escolhida. A TV e o player só veem o que está completo.",
                                   "When done, files move to the chosen folder. The TV and player only see what’s complete.")
                    ) {
                        Toggle("", isOn: Binding(
                            get: { store.settings?.useIncompletePath ?? true },
                            set: { value in Task { await store.patchSettings(SettingsUpdate(useIncompletePath: value)) } }
                        ))
                        .labelsHidden()
                        .toggleStyle(.switch)
                            .tint(WindowColor.receive)
                        .disabled(!engineReady)
                    }
                    WindowDivider()
                    settingRow(title: tr("Incompletos", "Incomplete"), detail: nil) {
                        FolderButton(path: store.settings?.incompletePath ?? "", enabled: engineReady) {
                            chooseFolder(startingAt: store.settings?.incompletePath ?? "") {
                                SettingsUpdate(incompletePath: $0)
                            }
                        }
                        .frame(width: 260)
                    }
                }

                sectionTitle(tr("Pasta vigiada", "Watched folder"))
                    .padding(.top, 22)
                card {
                    settingRow(
                        title: tr("Adicionar os .torrent que aparecerem numa pasta", "Add .torrent files that appear in a folder"),
                        detail: tr("Cada um entra em Chegando esperando a escolha dos arquivos. Nada baixa antes disso.",
                                   "Each one waits in Arriving for you to choose files. Nothing downloads before that.")
                    ) {
                        Toggle("", isOn: $watchFolder.enabled)
                            .labelsHidden()
                            .toggleStyle(.switch)
                            .tint(WindowColor.receive)
                    }
                    WindowDivider()
                    settingRow(title: tr("Pasta", "Folder"), detail: nil) {
                        FolderButton(path: watchFolder.path) {
                            if let url = FolderDisplay.choose(startingAt: watchFolder.path) {
                                watchFolder.path = url.path
                            }
                        }
                        .frame(width: 260)
                    }
                    WindowDivider()
                    settingRow(
                        title: tr("Depois de adicionado, o .torrent", "Once added, the .torrent file"),
                        detail: tr("Outras opções: fica na pasta, ou vai para a subpasta “Adicionados”.",
                                   "Other options: stays in the folder, or goes to the “Added” subfolder.")
                    ) {
                        Picker("", selection: $watchFolder.afterAdd) {
                            ForEach(WatchFolder.AfterAdd.allCases) { option in
                                Text(option.label).tag(option)
                            }
                        }
                        .labelsHidden()
                        .frame(width: 260)
                    }
                }

                sectionTitle(tr("Fora da janela", "Outside the window"))
                    .padding(.top, 22)
                card {
                    settingRow(
                        title: tr("Abrir o Maré ao entrar no Mac", "Open Maré when you log in"),
                        detail: tr("Abre sem janela, no Dock e na barra de menus, e volta a semear o que estava semeando.",
                                   "Opens without a window, in the Dock and menu bar, and resumes seeding.")
                    ) {
                        Toggle("", isOn: Binding(
                            get: { outside.openAtLogin },
                            set: { outside.setOpenAtLogin($0) }
                        ))
                        .labelsHidden()
                        .toggleStyle(.switch)
                            .tint(WindowColor.receive)
                    }
                    WindowDivider()
                    settingRow(
                        title: tr("Mostrar o Maré na barra de menus", "Show Maré in the menu bar"),
                        detail: tr("Desligado, o Maré fica só no Dock.", "When off, Maré stays in the Dock only.")
                    ) {
                        Toggle("", isOn: $outside.showInMenuBar)
                            .labelsHidden()
                            .toggleStyle(.switch)
                            .tint(WindowColor.receive)
                    }
                    WindowDivider()
                    settingRow(
                        title: tr("Velocidade ao lado do ícone na barra de menus", "Speed next to the menu bar icon"),
                        detail: tr("Aparece só quando algo se move.", "Shows only while something is moving.")
                    ) {
                        Toggle("", isOn: $outside.speedInMenuBar)
                            .labelsHidden()
                            .toggleStyle(.switch)
                            .tint(WindowColor.receive)
                            .disabled(!outside.showInMenuBar)
                    }
                    WindowDivider()
                    settingRow(
                        title: tr("Manter o Mac acordado enquanto baixa", "Keep the Mac awake while downloading"),
                        detail: tr("Só enquanto algo está chegando. A tela pode apagar. Semear sozinho não segura o Mac acordado.",
                                   "Only while something is arriving. The display can sleep. Seeding alone doesn’t keep the Mac awake.")
                    ) {
                        Toggle("", isOn: $outside.keepAwake)
                            .labelsHidden()
                            .toggleStyle(.switch)
                            .tint(WindowColor.receive)
                    }
                    WindowDivider()
                    settingRow(
                        title: tr("Abrir links magnet no Maré", "Open magnet links in Maré"),
                        detail: magnet.isDefault
                            ? tr("Os links magnet do navegador já abrem no Maré.", "Magnet links from the browser already open in Maré.")
                            : magnet.failed
                                ? tr("O macOS não trocou o app. Tente de novo e confirme no aviso do sistema.",
                                     "macOS didn’t change the app. Try again and confirm in the system prompt.")
                                : tr("Hoje outro app abre os links magnet. O macOS pede para confirmar a troca.",
                                     "Another app opens magnet links now. macOS asks you to confirm the change.")
                    ) {
                        if !magnet.isDefault {
                            Button(tr("Usar o Maré", "Use Maré")) { magnet.makeDefault() }
                                .buttonStyle(WindowButtonStyle.secondary(height: 26, fontSize: 12))
                                .fixedSize()
                        }
                    }
                    if outside.dockBadgeBlocked {
                        WindowDivider()
                        HStack(alignment: .center, spacing: 16) {
                            Text(tr("Os avisos do Maré estão desligados nos Ajustes do Sistema, e o selo de velocidade no Dock depende deles.",
                                     "Maré’s notifications are off in System Settings, and the speed badge on the Dock needs them."))
                                .font(.system(size: 12))
                                .foregroundStyle(WindowColor.secondary)
                                .fixedSize(horizontal: false, vertical: true)
                                .frame(maxWidth: .infinity, alignment: .leading)
                            Button(tr("Abrir Ajustes do Sistema", "Open System Settings")) {
                                NSWorkspace.shared.open(OutsidePreferences.notificationSettingsURL)
                            }
                            .buttonStyle(WindowButtonStyle.secondary(height: 26, fontSize: 12))
                            .fixedSize()
                        }
                        .padding(.horizontal, 16)
                        .padding(.vertical, 12)
                    }
                }
            }
            .padding(.horizontal, 28)
            .padding(.top, 22)
            .padding(.bottom, 28)
        }
        .frame(width: 640, height: 820)
        .onReceive(NotificationCenter.default.publisher(for: NSApplication.didBecomeActiveNotification)) { _ in
            magnet.refresh()
        }
        .background(WindowColor.content)
        .foregroundStyle(WindowColor.text)
        .navigationTitle(tr("Ajustes", "Settings"))
        .onAppear {
            magnet.refresh()
            outside.refreshLogin()
            outside.refreshDockBadgePermission()
        }
    }

    private var engineReady: Bool {
        store.settings != nil && !store.isUpdatingSettings && store.isEngineAvailable
    }

    private func chooseFolder(startingAt path: String, update: @escaping (String) -> SettingsUpdate) {
        guard let url = FolderDisplay.choose(startingAt: path) else { return }
        Task { await store.patchSettings(update(url.path)) }
    }

    private func sectionTitle(_ text: String) -> some View {
        Text(text)
            .font(.system(size: 13, weight: .semibold))
            .foregroundStyle(WindowColor.secondary)
            .padding(.leading, 4)
            .padding(.bottom, 10)
    }

    private func card<Content: View>(@ViewBuilder _ content: () -> Content) -> some View {
        VStack(alignment: .leading, spacing: 0) { content() }
            .background(WindowColor.group, in: RoundedRectangle(cornerRadius: 10))
            .overlay { RoundedRectangle(cornerRadius: 10).strokeBorder(WindowColor.divider) }
    }

    private func settingRow<Control: View>(title: String, detail: String?, @ViewBuilder control: () -> Control) -> some View {
        HStack(alignment: .top, spacing: 16) {
            VStack(alignment: .leading, spacing: 4) {
                Text(title).font(.system(size: 13))
                if let detail {
                    Text(detail)
                        .font(.system(size: 12))
                        .foregroundStyle(WindowColor.secondary)
                        .fixedSize(horizontal: false, vertical: true)
                }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            control()
        }
        .padding(.horizontal, 16)
        .padding(.vertical, 12)
    }
}

/// Opção de aparência com uma miniatura da janela: escuro, claro ou metade de cada.
private struct AppearanceOption: View {
    let choice: AppearanceChoice
    let selected: Bool
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            VStack(spacing: 6) {
                thumbnail
                    .frame(width: 76, height: 48)
                    .clipShape(RoundedRectangle(cornerRadius: 7))
                    .overlay {
                        RoundedRectangle(cornerRadius: 7)
                            .strokeBorder(selected ? WindowColor.receive : WindowColor.divider, lineWidth: selected ? 2 : 1)
                    }
                Text(choice.label)
                    .font(.system(size: 12, weight: selected ? .semibold : .regular))
                    .foregroundStyle(selected ? WindowColor.text : WindowColor.secondary)
            }
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityLabel(choice.label)
        .accessibilityAddTraits(selected ? .isSelected : [])
    }

    @ViewBuilder
    private var thumbnail: some View {
        switch choice {
        case .dark: Self.mini(dark: true)
        case .light: Self.mini(dark: false)
        case .system:
            HStack(spacing: 0) {
                Self.mini(dark: false).frame(width: 38).clipped()
                Self.mini(dark: true).frame(width: 38).clipped()
            }
        }
    }

    private static func mini(dark: Bool) -> some View {
        let bg = WindowColor.rgb(dark ? 0x0F1218 : 0xF6F5F2)
        let side = WindowColor.rgb(dark ? 0x141822 : 0xECEAE5)
        let group = WindowColor.rgb(dark ? 0x1A1F2B : 0xFFFFFF)
        let blue = WindowColor.rgb(dark ? 0x7398F2 : 0x2F5BD3)
        let nacar = WindowColor.rgb(dark ? 0xE4DDCF : 0xC4B289)
        return HStack(spacing: 0) {
            side.frame(width: 18)
            VStack(alignment: .leading, spacing: 4) {
                HStack(spacing: 2) {
                    nacar.frame(width: 20, height: 4)
                    blue.frame(width: 14, height: 4)
                }
                group.frame(height: 9).clipShape(RoundedRectangle(cornerRadius: 2))
                group.frame(height: 9).clipShape(RoundedRectangle(cornerRadius: 2))
            }
            .padding(6)
            .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
            .background(bg)
        }
    }
}
