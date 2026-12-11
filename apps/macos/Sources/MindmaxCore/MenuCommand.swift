import Foundation

/// Native menu commands that run the web app's own actions (UI refresh 13). The page exposes
/// `window.mindmaxCommand(id)`; each case's raw value is one of its command IDs (see
/// web/src/keys/keymap.ts, `NATIVE_COMMANDS`). The keys match the web app's shortcuts.
public enum MenuCommand: String, CaseIterable, Sendable {
    case save, palette, newNote = "new-note", today, sidebar, back, forward, home, shortcuts
    case themeLight = "theme-light", themeDark = "theme-dark", themeSystem = "theme-system"
    case tasks = "go-tasks", settings = "go-settings", newMeeting = "new-meeting"

    /// The script that asks the page to run the command; harmless when the page has not loaded it yet.
    public var script: String { "window.mindmaxCommand && window.mindmaxCommand(\"\(rawValue)\")" }
}

/// Marks the page as hosted under a hidden title bar, before any page script runs, so the web
/// layout leaves room for the traffic lights and the window-drag strip.
public enum NativeChrome {
    public static let barHeight = 28.0
    public static let script = "document.documentElement.dataset.nativeChrome = \"mac\";"
}
