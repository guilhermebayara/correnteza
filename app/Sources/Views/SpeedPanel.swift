import SwiftUI

struct SpeedPanel: View {
    @Environment(TorrentStore.self) private var store

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            HStack {
                VStack(alignment: .leading, spacing: 3) {
                    Text(tr("Modo leve", "Light mode")).font(.system(size: 13, weight: .semibold))
                    Text(tr("Limites baixos de uma vez", "Low limits in one go"))
                        .font(.system(size: 12))
                        .foregroundStyle(WindowColor.secondary)
                }
                Spacer()
                Toggle(tr("Modo leve", "Light mode"), isOn: Binding(
                    get: { store.settings?.lightMode == true },
                    set: { enabled in Task { await store.patchSettings(SettingsUpdate(lightMode: enabled)) } }
                ))
                .toggleStyle(.switch)
                .labelsHidden()
                .controlSize(.small)
                .tint(WindowColor.receive)
                .disabled(store.settings == nil || store.isUpdatingSettings)
            }

            WindowDivider(color: WindowColor.divider)

            if let settings = store.settings {
                let light = settings.lightMode == true
                LimitField(label: tr("Limite de recebimento", "Receive limit"), direction: .download, settings: settings).id(light)
                LimitField(label: tr("Limite de devolução", "Give-back limit"), direction: .upload, settings: settings).id(!light)
            }

            Text(tr("A troca pode levar alguns segundos para valer.", "Changes can take a few seconds to apply."))
                .font(.system(size: 12))
                .foregroundStyle(WindowColor.secondary)
        }
        .padding(16)
        .frame(width: 290)
        .background(WindowColor.group, in: RoundedRectangle(cornerRadius: 12))
        .overlay {
            RoundedRectangle(cornerRadius: 12).strokeBorder(WindowColor.divider)
                .allowsHitTesting(false)
        }
        .foregroundStyle(WindowColor.text)
    }
}

private struct LimitField: View {
    @Environment(TorrentStore.self) private var store
    @State private var text = ""
    @State private var error: String?
    @FocusState private var editing: Bool
    let label: String
    let direction: SpeedLimit.Direction
    let settings: EngineSettings

    private var value: Int64 { direction.value(in: settings) }

    var body: some View {
        VStack(alignment: .trailing, spacing: 4) {
            HStack {
                Text(label).font(.system(size: 13))
                Spacer(minLength: 4)
                TextField(label, text: $text)
                    .labelsHidden()
                    .textFieldStyle(.plain)
                    .font(.system(size: 12))
                    .monospacedDigit()
                    .multilineTextAlignment(.trailing)
                    .padding(.horizontal, 6)
                    .frame(width: 92, height: 26)
                    .background(WindowColor.field, in: RoundedRectangle(cornerRadius: 7))
                    .overlay { RoundedRectangle(cornerRadius: 7).strokeBorder(WindowColor.fieldEdge) }
                    .focused($editing)
                    .disabled(store.isUpdatingSettings)
                    .onSubmit { commit() }
                    .onChange(of: editing) { wasEditing, isEditing in
                        if wasEditing && !isEditing { commit() }
                    }
                    .onChange(of: value, initial: true) { _, newValue in
                        text = SpeedLimit.fieldText(newValue)
                        error = nil
                    }
            }
            if let error {
                Text(error)
                    .font(.system(size: 12))
                    .foregroundStyle(WindowColor.errorText)
            }
        }
    }

    private func commit() {
        guard text != SpeedLimit.fieldText(value), !store.isUpdatingSettings else { return }
        do {
            let limit = try SpeedLimit.parse(text)
            error = nil
            if limit == value {
                text = SpeedLimit.fieldText(value)
                return
            }
            Task {
                await store.patchSettings(direction.update(limit, light: settings.lightMode == true))
                if let settings = store.settings {
                    text = SpeedLimit.fieldText(direction.value(in: settings))
                }
            }
        } catch {
            self.error = error.localizedDescription
        }
    }
}
