import AppKit
import MindmaxCore
import SwiftUI

@main
struct MindmaxMacApp: App {
    @State private var model = AppModel()
    @NSApplicationDelegateAdaptor(AppDelegate.self) private var delegate

    var body: some Scene {
        WindowGroup {
            WebWorkspaceView(model: model)
                .frame(minWidth: 820, minHeight: 520)
                .onAppear { delegate.model = model }
        }
        // UI refresh 13: the web sidebar runs under the traffic lights; native menus own the shortcuts.
        .windowStyle(.hiddenTitleBar)
        .commands { MindmaxCommands(model: model) }
        Settings { SettingsView(settings: model.settings, model: model) }
    }
}

/// File, View and Go menus bound to the web app's own commands (keys match web/src/keys/keymap.ts).
struct MindmaxCommands: Commands {
    let model: AppModel

    var body: some Commands {
        CommandGroup(replacing: .newItem) {
            Button("New Note") { model.run(.newNote) }.keyboardShortcut("n")
            Button("New Meeting") { model.run(.newMeeting) }
            Button("Today's Note") { model.run(.today) }.keyboardShortcut("j", modifiers: [.command, .shift])
            Divider()
            Button("Find…") { model.run(.palette) }.keyboardShortcut("k")
        }
        // ⇧⌘V pastes text without formatting (the system's own item is ⌥⇧⌘V). WKWebView implements pasteAsPlainText:.
        CommandGroup(after: .pasteboard) {
            Button("Paste as Plain Text") { NSApp.sendAction(Selector(("pasteAsPlainText:")), to: nil, from: nil) }
                .keyboardShortcut("v", modifiers: [.command, .shift])
        }
        CommandGroup(before: .sidebar) {
            Button("Toggle Sidebar") { model.run(.sidebar) }.keyboardShortcut("\\")
            Menu("Appearance") {
                Button("Light") { model.run(.themeLight) }
                Button("Dark") { model.run(.themeDark) }
                Button("System") { model.run(.themeSystem) }
            }
            Button("Reload Page") { model.reloadToken += 1 }.keyboardShortcut("r")
            Divider()
        }
        CommandMenu("Go") {
            Button("Home") { model.run(.home) }.keyboardShortcut("h", modifiers: [.command, .shift])
            Button("Tasks") { model.run(.tasks) }
            Button("Back") { model.run(.back) }.keyboardShortcut("[")
            Button("Forward") { model.run(.forward) }.keyboardShortcut("]")
        }
        CommandGroup(replacing: .help) {
            Button("Keyboard Shortcuts") { model.run(.shortcuts) }.keyboardShortcut("/")
        }
    }
}

/// The Dock menu: New Note and Today's Note.
final class AppDelegate: NSObject, NSApplicationDelegate {
    weak var model: AppModel?

    func applicationDockMenu(_ sender: NSApplication) -> NSMenu? {
        let menu = NSMenu()
        menu.addItem(withTitle: "New Note", action: #selector(newNote), keyEquivalent: "").target = self
        menu.addItem(withTitle: "Today's Note", action: #selector(today), keyEquivalent: "").target = self
        return menu
    }
    @objc private func newNote() { MainActor.assumeIsolated { model?.run(.newNote) } }
    @objc private func today() { MainActor.assumeIsolated { model?.run(.today) } }
}
