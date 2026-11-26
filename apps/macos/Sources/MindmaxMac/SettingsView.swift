import MindmaxCore
import SwiftUI

struct SettingsView: View {
    @Bindable var settings: ProviderSettings
    var model: AppModel? = nil
    @State private var newKey = ""
    @State private var keyMessage: String?

    private var languageTag: Binding<String> {
        Binding(get: { settings.stored.config.language ?? "auto" },
                set: { settings.stored.config.language = $0 == "auto" ? nil : $0 })
    }

    var body: some View {
        Form {
            if let model {
                Section("Mindmax server") {
                    LabeledContent("Address", value: model.serverURL?.absoluteString ?? "Not connected")
                    Button("Change server") { model.serverURL = nil }
                    Text("The Workspace section shows your server's web app. Sign-in is kept in this app's own web storage, separate from your browser.")
                        .font(.caption).foregroundStyle(.secondary)
                }
            }
            Section("FastRouter (used by the Mac recorder when you choose it)") {
                TextField("Base URL", text: $settings.stored.config.baseURL)
                if settings.hasKey {
                    LabeledContent("API key") {
                        HStack { Text("Saved in Keychain").foregroundStyle(.secondary); Button("Remove") { settings.removeKey() } }
                    }
                }
                SecureField(settings.hasKey ? "Replace API key" : "API key", text: $newKey)
                Button("Save key") {
                    keyMessage = settings.saveKey(newKey) ? "Key saved." : "Could not save the key."
                    newKey = ""
                }.disabled(newKey.trimmingCharacters(in: .whitespaces).isEmpty)
                if let keyMessage { Text(keyMessage).font(.caption).foregroundStyle(.secondary) }
                TextField("Transcription model", text: $settings.stored.config.transcriptionModel)
                if let date = FastRouterConfig.retirementDate(settings.stored.config.transcriptionModel) {
                    HStack {
                        Text("\(settings.stored.config.transcriptionModel) stops working on \(date); the provider is retiring it.")
                            .font(.caption).foregroundStyle(.orange)
                        Button("Use openai/gpt-transcribe") { settings.stored.config.transcriptionModel = "openai/gpt-transcribe" }
                    }
                }
                TextField("Summary model", text: $settings.stored.config.summaryModel)
                Picker("Spoken language", selection: languageTag) {
                    Text("Auto-detect").tag("auto")
                    Text("English").tag("en")
                    Text("Hindi").tag("hi")
                }
                Text("Auto-detect leaves the language to the provider, one decision per audio slice. Mixed Hindi and English speech is unmeasured. Use explicit model IDs; check availability with FastRouter's model list.")
                    .font(.caption).foregroundStyle(.secondary)
            }
            Section("Permission to send (both off by default)") {
                Toggle("Allow sending meeting audio to FastRouter", isOn: $settings.stored.audioConsent)
                Toggle("Allow sending transcript text to FastRouter", isOn: $settings.stored.textConsent)
                Text("Each send also asks for confirmation and shows the destination, model and size.")
                    .font(.caption).foregroundStyle(.secondary)
            }
        }
        .formStyle(.grouped)
        .frame(width: 520, height: 600)
    }
}
