import AppKit
import Foundation
import MindmaxCore
import Observation

@MainActor @Observable
final class AppModel {
    let store: MeetingStore
    let settings = ProviderSettings()
    /// The Mindmax server hosted in the window.
    var serverURL: URL? = UserDefaults.standard.string(forKey: "mindmax.serverURL").flatMap(ServerURL.parse) {
        didSet { UserDefaults.standard.set(serverURL?.absoluteString, forKey: "mindmax.serverURL") }
    }
    @ObservationIgnored lazy var bridge = NativeBridge(model: self)
    /// Bumped by View ▸ Reload Page (the hidden title bar has no toolbar).
    var reloadToken = 0

    /// Runs a web app command from a native menu or the Dock (UI refresh 13), bringing the window forward.
    func run(_ command: MenuCommand) {
        NSApp.activate()
        NSApp.windows.first { $0.isVisible && $0.canBecomeMain }?.makeKeyAndOrderFront(nil)
        bridge.webView?.evaluateJavaScript(command.script)
    }

    /// The workspace's audio retention as the page last reported it (P4.8 parity): days after the transcript, or
    /// "forever". Absent until a page tells the app, and then nothing expires.
    var audioRetention: String? = UserDefaults.standard.string(forKey: "mindmax.audioRetention") {
        didSet { UserDefaults.standard.set(audioRetention, forKey: "mindmax.audioRetention") }
    }
    var audioRetentionDays: Int? { audioRetention.flatMap(Int.init) }

    init() {
        store = (try? MeetingStore(root: MeetingStore.defaultRoot()))
            ?? (try! MeetingStore(root: FileManager.default.temporaryDirectory.appendingPathComponent("mindmax-meetings")))
        store.recoverInterrupted() // a recording cut off by a crash becomes "interrupted", audio kept
        // Local audio follows the workspace's retention: at launch and then hourly, as the server does.
        let store = store
        Task { @MainActor [weak self] in
            while let self {
                store.expireAudio(retentionDays: self.audioRetentionDays)
                try? await Task.sleep(for: .seconds(3600))
            }
        }
    }
}
