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

    init() {
        store = (try? MeetingStore(root: MeetingStore.defaultRoot()))
            ?? (try! MeetingStore(root: FileManager.default.temporaryDirectory.appendingPathComponent("mindmax-meetings")))
        store.recoverInterrupted() // a recording cut off by a crash becomes "interrupted", audio kept
    }
}
