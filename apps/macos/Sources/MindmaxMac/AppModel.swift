import AppKit
import Foundation
import MindmaxCore
import Observation
import WebKit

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

    func pasteAsPlainText(in document: WKWebView? = nil) {
        let action = Selector(("pasteAsPlainText:"))
        guard let view = document ?? bridge.webView, view.window?.isKeyWindow == true else {
            NSApp.sendAction(action, to: nil, from: nil)
            return
        }
        // The native menu handles Shift–Command–V before the editor sees it.
        view.evaluateJavaScript("document.activeElement?.dispatchEvent(new Event('mindmax-plain-paste',{bubbles:true}))") { _, _ in
            if !NSApp.sendAction(action, to: nil, from: nil), view.window?.isKeyWindow == true {
                NSApp.sendAction(action, to: view, from: nil)
            }
        }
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
