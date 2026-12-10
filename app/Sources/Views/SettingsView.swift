import SwiftUI

/// Janela de Ajustes (Cmd-vírgula, B-Ajustes, decisão de 10/12). Downloads é gravado no
/// motor; a pasta vigiada fica nas preferências do app.
struct SettingsView: View {
    @Environment(TorrentStore.self) private var store
    @Bindable var watchFolder: WatchFolder

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 0) {
                sectionTitle("Downloads")
                card {
                    settingRow(title: "Salvar em", detail: "A folha Adicionar começa por esta pasta.") {
                        FolderButton(path: store.settings?.defaultSavePath ?? "", enabled: engineReady) {
                            chooseFolder(startingAt: store.settings?.defaultSavePath ?? "") {
                                SettingsUpdate(defaultSavePath: $0)
                            }
                        }
                        .frame(width: 260)
                    }
                    WindowDivider()
                    settingRow(
                        title: "Baixar antes numa pasta de incompletos",
                        detail: "Ao terminar, os arquivos passam para a pasta escolhida na folha. A TV e o player só veem o que está completo."
                    ) {
                        Toggle("", isOn: Binding(
                            get: { store.settings?.useIncompletePath ?? true },
                            set: { value in Task { await store.patchSettings(SettingsUpdate(useIncompletePath: value)) } }
                        ))
                        .labelsHidden()
                        .toggleStyle(.switch)
                        .disabled(!engineReady)
                    }
                    WindowDivider()
                    settingRow(title: "Incompletos", detail: nil) {
                        FolderButton(path: store.settings?.incompletePath ?? "", enabled: engineReady) {
                            chooseFolder(startingAt: store.settings?.incompletePath ?? "") {
                                SettingsUpdate(incompletePath: $0)
                            }
                        }
                        .frame(width: 260)
                    }
                }

                sectionTitle("Pasta vigiada")
                    .padding(.top, 22)
                card {
                    settingRow(
                        title: "Adicionar os .torrent que aparecerem numa pasta",
                        detail: "Cada um entra em Chegando esperando a escolha dos arquivos. Nada baixa antes disso."
                    ) {
                        Toggle("", isOn: $watchFolder.enabled)
                            .labelsHidden()
                            .toggleStyle(.switch)
                    }
                    WindowDivider()
                    settingRow(title: "Pasta", detail: nil) {
                        FolderButton(path: watchFolder.path) {
                            if let url = FolderDisplay.choose(startingAt: watchFolder.path) {
                                watchFolder.path = url.path
                            }
                        }
                        .frame(width: 260)
                    }
                    WindowDivider()
                    settingRow(
                        title: "Depois de adicionado, o .torrent",
                        detail: "Outras opções: fica na pasta, ou vai para a subpasta “Adicionados”."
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
            }
            .padding(.horizontal, 28)
            .padding(.top, 22)
            .padding(.bottom, 28)
        }
        .frame(width: 640, height: 540)
        .background(WindowColor.content)
        .foregroundStyle(WindowColor.text)
        .preferredColorScheme(.dark)
        .navigationTitle("Ajustes")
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
            .background(WindowColor.sidebar, in: RoundedRectangle(cornerRadius: 10))
            .overlay { RoundedRectangle(cornerRadius: 10).strokeBorder(WindowColor.cardEdge) }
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
