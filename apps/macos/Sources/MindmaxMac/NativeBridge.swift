import AppKit
import AVFoundation
import FoundationModels
import MindmaxCore
import Speech
import WebKit

/// Native capabilities offered to the web app's meeting block (`mindmaxNative`).
/// Contract: docs/meeting-ai-contract.md. Requests are accepted only from the main
/// frame at the configured server origin. Audio stays on this Mac; the result
/// (transcript + minutes) goes back to the page, which delivers it to the server.
@MainActor
final class NativeBridge: NSObject, WKScriptMessageHandlerWithReply {
    static let name = "mindmaxNative"
    private unowned let model: AppModel
    weak var webView: WKWebView?
    private let recorder = MicRecorder()
    private var activeID: String?
    private var paused = false
    private var timer: Timer?
    private var processing = false
    /// The meeting whose FastRouter send the user confirmed in `process.prepare`. The page reserves the usage on the
    /// server in between; `process` with FastRouter refuses any other meeting, so nothing is sent unreserved.
    private var prepared: String?
    /// The engine the last confirmed `process.prepare` was for (fastrouter or sarvam).
    private var preparedEngine = "fastrouter"

    init(model: AppModel) { self.model = model }

    func userContentController(_ controller: WKUserContentController, didReceive message: WKScriptMessage,
                               replyHandler: @escaping @MainActor @Sendable (Any?, String?) -> Void) {
        guard message.frameInfo.isMainFrame, let origin = model.serverURL, Self.matches(message.frameInfo.securityOrigin, origin) else {
            replyHandler(nil, "Not allowed from this page.")
            return
        }
        guard let body = message.body as? [String: Any], let cmd = body["cmd"] as? String else {
            replyHandler(["error": "bad-request"], nil)
            return
        }
        Task { @MainActor in
            let reply = await self.handle(cmd, body)
            replyHandler(reply, nil)
        }
    }

    static func matches(_ o: WKSecurityOrigin, _ server: URL) -> Bool {
        guard let url = URL(string: "\(o.protocol)://\(o.host)" + (o.port == 0 ? "" : ":\(o.port)")) else { return false }
        return ServerURL.sameOrigin(url, server)
    }

    private func handle(_ cmd: String, _ body: [String: Any]) async -> [String: Any] {
        switch cmd {
        case "folder.choose": return await chooseNotesFolder()
        case "capabilities":
            var onDeviceMinutes = false
            if case .available = SystemLanguageModel.default.availability { onDeviceMinutes = true }
            return ["recorder": true,
                    "onDevice": ["transcription": SpeechTranscriber.isAvailable, "minutes": onDeviceMinutes],
                    "fastRouterOnDevice": model.settings.hasKey,
                    "sarvam": model.settings.hasSarvamKey,
                    "systemAudio": true]
        case "record.status":
            return ["state": activeID == nil ? "idle" : (paused ? "paused" : "recording"),
                    "meetingId": activeID.map { $0.lowercased() } as Any,
                    "seconds": recorder.elapsed]
        case "record.start": return await start(body)
        case "record.pause": return setPaused(true)
        case "record.resume": return setPaused(false)
        case "record.stop": return await stop()
        case "process.prepare": return prepare(body)
        case "process": return await process(body)
        case "local.audio", "local.keep", "local.deleteAudio", "local.delete": return local(cmd, body)
        case "local.retention": return retention(body)
        case "audio.export": return await exportAudio(body)
        case "audio.read": return readAudio(body)
        default: return ["error": "unknown-command"]
        }
    }

    private func chooseNotesFolder() async -> [String: Any] {
        guard let host = model.serverURL?.host, ["localhost", "127.0.0.1", "::1", "[::1]"].contains(host) else {
            return ["error": "server-folder-required"]
        }
        let panel = NSOpenPanel()
        panel.canChooseDirectories = true
        panel.canChooseFiles = false
        panel.canCreateDirectories = true
        panel.allowsMultipleSelection = false
        panel.directoryURL = FileManager.default.urls(for: .documentDirectory, in: .userDomainMask).first
        let response = await withCheckedContinuation { continuation in
            if let window = webView?.window {
                panel.beginSheetModal(for: window) { continuation.resume(returning: $0) }
            } else {
                panel.begin { continuation.resume(returning: $0) }
            }
        }
        guard response == NSApplication.ModalResponse.OK, let path = panel.url?.path else { return [:] }
        return ["path": path]
    }

    // MARK: Audio for the server's provider

    /// Encodes the recording as one mono AAC .m4a (32 kbps) for the page to upload, so the server's provider
    /// (the key in the web app's AI settings) transcribes it like any server recording. The page asks first.
    private func exportAudio(_ body: [String: Any]) async -> [String: Any] {
        guard !processing else { return ["error": "busy"] }
        guard let raw = body["meetingId"] as? String, let id = MeetingID.canonical(raw),
              let meeting = try? model.store.load(id: id), !meeting.chunks.isEmpty, meeting.audioDeletedAt == nil else { return ["error": "no-audio"] }
        if activeID == id { return ["error": "busy"] }
        let url = model.store.directory(for: id).appendingPathComponent("upload.m4a")
        let chunks = meeting.chunks.map { model.store.chunkURL(meeting: meeting, chunk: $0) }
        processing = true
        defer { processing = false }
        do {
            try? FileManager.default.removeItem(at: url)
            let duration = try await Task.detached { try AudioSlicer.encodeWhole(chunks: chunks, to: url) }.value
            let size = (try FileManager.default.attributesOfItem(atPath: url.path)[.size] as? NSNumber)?.intValue ?? 0
            return ["bytes": size, "durationSeconds": duration]
        } catch {
            return ["error": error.localizedDescription]
        }
    }

    /// One piece (at most 4 MiB, base64) of the file `audio.export` wrote.
    private func readAudio(_ body: [String: Any]) -> [String: Any] {
        guard let raw = body["meetingId"] as? String, let id = MeetingID.canonical(raw),
              let offset = body["offset"] as? Int, let length = body["length"] as? Int,
              offset >= 0, length > 0, length <= 4 << 20 else { return ["error": "bad-request"] }
        let url = model.store.directory(for: id).appendingPathComponent("upload.m4a")
        guard let handle = try? FileHandle(forReadingFrom: url) else { return ["error": "no-audio"] }
        defer { try? handle.close() }
        do {
            try handle.seek(toOffset: UInt64(offset))
            let data = try handle.read(upToCount: length) ?? Data()
            return ["data": data.base64EncodedString(), "length": data.count]
        } catch {
            return ["error": error.localizedDescription]
        }
    }

    // MARK: Local audio (P4.8 parity)

    /// The page's audio actions for a meeting recorded on this Mac: what is kept here, keep it, delete its audio,
    /// or delete everything the Mac holds for it (after the page deleted the meeting on the server).
    private func local(_ cmd: String, _ body: [String: Any]) -> [String: Any] {
        guard let raw = body["meetingId"] as? String, let id = MeetingID.canonical(raw) else { return ["error": "bad-meeting-id"] }
        if activeID == id { return ["error": "busy"] }
        let exists = (try? model.store.load(id: id)) != nil
        do {
            switch cmd {
            case "local.keep":
                guard let keep = body["keep"] as? Bool else { return ["error": "bad-request"] }
                guard exists else { return ["error": "no-audio"] }
                try model.store.setKeepAudio(id: id, keep: keep)
            case "local.deleteAudio":
                if exists { try model.store.deleteAudio(id: id) }
            case "local.delete":
                try model.store.delete(id: id)
                return ["deleted": true]
            default:
                break
            }
        } catch {
            return ["error": error.localizedDescription]
        }
        guard let meeting = try? model.store.load(id: id) else { return ["exists": false] }
        return ["exists": true, "bytes": model.store.audioBytes(id: id), "keepAudio": meeting.keepAudio ?? false,
                "audioDeleted": meeting.audioDeletedAt != nil]
    }

    /// The workspace's retention, sent by the page from its AI settings: a number of days, or null to keep audio.
    private func retention(_ body: [String: Any]) -> [String: Any] {
        if body["days"] is NSNull {
            model.audioRetention = "forever"
        } else if let days = body["days"] as? Int, (0...3650).contains(days) {
            model.audioRetention = String(days)
        } else {
            return ["error": "bad-request"]
        }
        return ["expired": model.store.expireAudio(retentionDays: model.audioRetentionDays).count]
    }

    // MARK: Recording

    private func start(_ body: [String: Any]) async -> [String: Any] {
        guard activeID == nil else { return ["error": "already-recording"] }
        guard let raw = body["meetingId"] as? String, let id = MeetingID.canonical(raw) else { return ["error": "bad-meeting-id"] }
        guard await MicRecorder.requestPermission() else { return ["error": "permission-denied"] }
        do {
            let title = (body["title"] as? String).map { String($0.prefix(200)) } ?? "Meeting"
            let existing = try? model.store.load(id: id)
            let meeting = try existing ?? model.store.create(title: title, id: id)
            // L1: "system" also records this Mac's audio output (the other side of a call) with the microphone.
            try await recorder.start(meeting, store: model.store, includeSystemAudio: (body["source"] as? String) == "system")
            activeID = id
            paused = false
            emit(["type": "state", "state": "recording"])
            timer = Timer.scheduledTimer(withTimeInterval: 1, repeats: true) { [weak self] _ in
                Task { @MainActor in
                    guard let self else { return }
                    self.emit(["type": "elapsed", "seconds": self.recorder.elapsed])
                }
            }
            return ["ok": true]
        } catch RecorderError.screenRecordingDenied {
            return ["error": "screen-recording-denied"]
        } catch {
            return ["error": error.localizedDescription]
        }
    }

    private func setPaused(_ value: Bool) -> [String: Any] {
        guard activeID != nil else { return ["error": "not-recording"] }
        paused = value
        value ? recorder.pause() : recorder.resume()
        emit(["type": "state", "state": value ? "paused" : "recording"])
        return ["ok": true]
    }

    private func stop() async -> [String: Any] {
        guard activeID != nil else { return ["error": "not-recording"] }
        timer?.invalidate(); timer = nil
        activeID = nil
        do {
            let saved = try await recorder.stop()
            emit(["type": "state", "state": "stopped"])
            return ["durationSeconds": saved.duration, "chunks": saved.chunks.count]
        } catch {
            return ["error": error.localizedDescription]
        }
    }

    // MARK: Processing

    private func process(_ body: [String: Any]) async -> [String: Any] {
        guard !processing else { return ["error": "busy"] }
        guard let raw = body["meetingId"] as? String, let id = MeetingID.canonical(raw),
              var meeting = try? model.store.load(id: id), !meeting.chunks.isEmpty else { return ["error": "no-audio"] }
        let engine = body["engine"] as? String ?? "apple"
        let spoken = (body["spokenLocale"] as? String).flatMap { $0.isEmpty ? nil : String($0.prefix(35)) } ?? "en-IN"
        let language = ["English", "Hindi", "Hinglish"].contains(body["outputLanguage"] as? String ?? "") ? body["outputLanguage"] as! String : "English"
        processing = true
        defer { processing = false }
        do {
            let transcriber: any Transcriber
            let generator: (any MinutesGenerator)?
            var locale = Locale(identifier: spoken)
            if engine == "sarvam" {
                guard prepared == id, preparedEngine == "sarvam" else { return ["error": "not-prepared"] }
                prepared = nil
                transcriber = SarvamTranscriber(config: model.settings.stored.sarvam, apiKey: try model.settings.sarvamKey(),
                                                workDirectory: model.store.directory(for: id))
                generator = minutesOnDevice ? WindowedMinutes(model: OnDeviceMinutes()) : WindowedMinutes(model: FastRouterMinutes(client: try model.settings.client()))
                locale = Locale(identifier: model.settings.stored.sarvam.language ?? "auto")
            } else if engine == "fastrouter" {
                guard prepared == id, preparedEngine == "fastrouter" else { return ["error": "not-prepared"] }
                prepared = nil
                let client = try model.settings.client()
                transcriber = FastRouterTranscriber(client: client, workDirectory: model.store.directory(for: id))
                generator = WindowedMinutes(model: FastRouterMinutes(client: client))
                locale = Locale(identifier: client.config.language ?? "auto")
            } else {
                if !(await AppleSpeechTranscriber.isInstalled(locale)) {
                    guard confirm("Download the speech model?", "macOS downloads the on-device model for \(spoken) from Apple. No meeting audio is sent.") else { return ["error": "cancelled"] }
                    emit(["type": "progress", "stage": "installing"])
                    try await AppleSpeechTranscriber.install(locale)
                }
                transcriber = AppleSpeechTranscriber()
                // "apple-transcript": on-device speech only, for when Apple Intelligence is not ready; the server's
                // provider can write the minutes from the delivered transcript afterwards.
                generator = engine == "apple-transcript" ? nil : WindowedMinutes(model: OnDeviceMinutes())
            }
            if meeting.transcript?.provider != transcriber.providerName {
                emit(["type": "progress", "stage": "transcribing"])
                meeting = try await Pipeline.transcribe(meeting, store: model.store, with: transcriber, locale: locale)
            }
            if let generator {
                emit(["type": "progress", "stage": "minutes"])
                meeting = try await Pipeline.generateMinutes(meeting, store: model.store, with: generator, outputLanguage: language)
            }
            guard let payload = ResultPayload(meeting) else { return ["error": "no-result"] }
            return try payload.jsonObject() as? [String: Any] ?? ["error": "no-result"]
        } catch {
            return ["error": error.localizedDescription]
        }
    }

    /// FastRouter only: checks consent and models, asks the user, and reports what will be sent so the page can
    /// reserve it against the server's budgets before calling `process`.
    private func prepare(_ body: [String: Any]) -> [String: Any] {
        guard !processing else { return ["error": "busy"] }
        guard let raw = body["meetingId"] as? String, let id = MeetingID.canonical(raw),
              let meeting = try? model.store.load(id: id), !meeting.chunks.isEmpty else { return ["error": "no-audio"] }
        prepared = nil
        if (body["engine"] as? String) == "sarvam" { return prepareSarvam(id, meeting) }
        guard model.settings.stored.audioConsent, model.settings.stored.textConsent else { return ["error": "consent-off"] }
        do {
            let client = try model.settings.client()
            _ = try client.validate(model: client.config.transcriptionModel)
            _ = try client.validate(model: client.config.summaryModel)
            let transcriber = FastRouterTranscriber(client: client, workDirectory: model.store.directory(for: id))
            let needsAudio = meeting.transcript?.provider != transcriber.providerName
            let host = URL(string: client.config.baseURL)?.host ?? "FastRouter"
            let what = needsAudio ? "About \(Int(meeting.duration / 60) + 1) min of audio, then its transcript, go" : "The transcript goes"
            guard confirm("Send this meeting to FastRouter?",
                          "\(what) to \(host) using \(needsAudio ? client.config.transcriptionModel + " and " : "")\(client.config.summaryModel). Language: \(client.config.language ?? "auto-detect").") else {
                return ["error": "cancelled"]
            }
            prepared = id
            preparedEngine = "fastrouter"
            return ["audioSeconds": needsAudio ? Int(meeting.duration.rounded(.up)) : 0, "textRequests": 1]
        } catch {
            return ["error": error.localizedDescription]
        }
    }

    /// Whether minutes after a Sarvam transcript are written on this Mac (no text leaves it) or with FastRouter.
    private var minutesOnDevice: Bool {
        if case .available = SystemLanguageModel.default.availability { return true }
        return false
    }

    /// Sarvam (P4.3 parity): checks consent and the key, asks the user, and reports what will be sent so the page
    /// can reserve it. Minutes stay on this Mac when Apple Intelligence is available, otherwise go to FastRouter.
    private func prepareSarvam(_ id: String, _ meeting: Meeting) -> [String: Any] {
        let settings = model.settings
        guard settings.stored.sarvamAudioConsent, settings.hasSarvamKey else { return ["error": "consent-off"] }
        let local = minutesOnDevice
        if !local { guard settings.stored.textConsent, settings.hasKey else { return ["error": "consent-off"] } }
        let config = settings.stored.sarvam
        let needsAudio = meeting.transcript?.provider != "sarvam:\(config.model):\(config.mode)"
        let host = URL(string: config.baseURL)?.host ?? "Sarvam"
        let minutes = local ? "Minutes are written on this Mac." : "Then the transcript goes to FastRouter (\(settings.stored.config.summaryModel)) for minutes."
        let audio = needsAudio ? "About \(Int(meeting.duration / 60) + 1) min of audio goes to \(host) (\(config.model), \(config.mode)) for a transcript with speaker labels. " : ""
        guard confirm("Send this meeting to Sarvam?", audio + minutes) else { return ["error": "cancelled"] }
        prepared = id
        preparedEngine = "sarvam"
        return ["audioSeconds": needsAudio ? Int(meeting.duration.rounded(.up)) : 0, "textRequests": local ? 0 : 1]
    }

    private func confirm(_ title: String, _ detail: String) -> Bool {
        let alert = NSAlert()
        alert.messageText = title
        alert.informativeText = detail
        alert.addButton(withTitle: "Continue")
        alert.addButton(withTitle: "Cancel")
        return alert.runModal() == .alertFirstButtonReturn
    }

    private func emit(_ detail: [String: Any]) {
        guard let data = try? JSONSerialization.data(withJSONObject: detail), let json = String(data: data, encoding: .utf8) else { return }
        webView?.evaluateJavaScript("window.dispatchEvent(new CustomEvent('mindmax-native',{detail:\(json)}))")
    }
}
