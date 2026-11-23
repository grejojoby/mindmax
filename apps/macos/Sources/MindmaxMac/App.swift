import SwiftUI

@main
struct MindmaxMacApp: App {
    @State private var model = AppModel()

    var body: some Scene {
        WindowGroup {
            WebWorkspaceView(model: model)
                .frame(minWidth: 820, minHeight: 520)
        }
        Settings { SettingsView(settings: model.settings, model: model) }
    }
}
