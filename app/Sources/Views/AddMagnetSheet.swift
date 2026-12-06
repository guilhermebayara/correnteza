import AppKit
import SwiftUI

struct AddMagnetSheet: View {
    @Environment(\.dismiss) private var dismiss
    let defaultSavePath: String
    let onAdd: (String, String?) -> Void

    @State private var magnetURI: String = ""
    @State private var savePath: String = ""

    private var isValidMagnet: Bool {
        let trimmed = magnetURI.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        return trimmed.hasPrefix("magnet:?")
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            Text("Adicionar Magnet Link")
                .font(.system(size: 18, weight: .bold, design: .rounded))

            VStack(alignment: .leading, spacing: 6) {
                Text("Link Magnet")
                    .font(.subheadline)
                    .foregroundStyle(.secondary)
                TextEditor(text: $magnetURI)
                    .font(.system(.body, design: .monospaced))
                    .frame(height: 84)
                    .padding(6)
                    .background(Color(nsColor: .textBackgroundColor))
                    .overlay(
                        RoundedRectangle(cornerRadius: 6)
                            .stroke(Color.secondary.opacity(0.25), lineWidth: 1)
                    )
            }

            VStack(alignment: .leading, spacing: 6) {
                Text("Pasta de destino")
                    .font(.subheadline)
                    .foregroundStyle(.secondary)
                HStack {
                    TextField("Pasta padrão", text: $savePath)
                        .textFieldStyle(.roundedBorder)
                    Button("Escolher...") {
                        pickDirectory()
                    }
                }
            }

            HStack {
                Button("Colar da área de transferência") {
                    if let str = NSPasteboard.general.string(forType: .string) {
                        magnetURI = str.trimmingCharacters(in: .whitespacesAndNewlines)
                    }
                }
                Spacer()
                Button("Cancelar", role: .cancel) {
                    dismiss()
                }
                Button("Adicionar") {
                    let trimmedURI = magnetURI.trimmingCharacters(in: .whitespacesAndNewlines)
                    let trimmedPath = savePath.trimmingCharacters(in: .whitespacesAndNewlines)
                    onAdd(trimmedURI, trimmedPath.isEmpty ? nil : trimmedPath)
                    dismiss()
                }
                .buttonStyle(.borderedProminent)
                .disabled(!isValidMagnet)
                .keyboardShortcut(.defaultAction)
            }
        }
        .padding(20)
        .frame(width: 500)
        .onAppear {
            savePath = defaultSavePath
            if let clip = NSPasteboard.general.string(forType: .string)?
                .trimmingCharacters(in: .whitespacesAndNewlines),
               clip.lowercased().hasPrefix("magnet:?") {
                magnetURI = clip
            }
        }
    }

    private func pickDirectory() {
        let panel = NSOpenPanel()
        panel.canChooseDirectories = true
        panel.canChooseFiles = false
        panel.canCreateDirectories = true
        panel.prompt = "Selecionar"
        if !savePath.isEmpty {
            panel.directoryURL = URL(fileURLWithPath: savePath)
        }
        if panel.runModal() == .OK, let url = panel.url {
            savePath = url.path
        }
    }
}
