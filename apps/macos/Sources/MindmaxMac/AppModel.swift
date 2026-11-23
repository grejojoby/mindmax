import Foundation
import MindmaxCore
import Observation

@MainActor @Observable
final class AppModel {
    enum Busy: Equatable { case transcribing, installingModel, minutes }

    let store: MeetingStore
    var meetings: [Meeting] = []
    var selectedID: String?
    var recording: Meeting?
    var paused = false
    var elapsed: TimeInterval = 0
    var busy: Busy?
    var message: String?
    var speechLocale = "en-IN"
    var outputLanguage = "English"
    var needsModelInstall = false

    private let recorder = MicRecorder()
    private var timer: Timer?

    init() {
        store = (try? MeetingStore(root: MeetingStore.defaultRoot()))
            ?? (try! MeetingStore(root: FileManager.default.temporaryDirectory.appendingPathComponent("mindmax-meetings")))
        let recovered = store.recoverInterrupted()
        if !recovered.isEmpty {
            message = "Recording interrupted. Audio up to the last saved chunk is kept."
        }
        reload()
        selectedID = meetings.first?.id
    }

    var selected: Meeting? { meetings.first { $0.id == selectedID } }

    func reload() { meetings = store.list() }

    func startRecording(title: String) async {
        guard recording == nil else { return }
        guard await MicRecorder.requestPermission() else {
            message = RecorderError.permissionDenied.localizedDescription
            return
        }
        do {
            let trimmed = title.trimmingCharacters(in: .whitespacesAndNewlines)
            let name = trimmed.isEmpty ? "Meeting \(Date.now.formatted(date: .abbreviated, time: .shortened))" : trimmed
            let meeting = try store.create(title: name)
            try recorder.start(meeting, store: store)
            recording = meeting
            paused = false
            elapsed = 0
            message = nil
            reload()
            selectedID = meeting.id
            timer = Timer.scheduledTimer(withTimeInterval: 0.5, repeats: true) { [weak self] _ in
                Task { @MainActor in
                    guard let self else { return }
                    self.elapsed = self.recorder.elapsed
                }
            }
        } catch {
            message = error.localizedDescription
        }
    }

    func togglePause() {
        paused.toggle()
        paused ? recorder.pause() : recorder.resume()
    }

    func stopRecording() {
        timer?.invalidate()
        timer = nil
        do {
            let saved = try recorder.stop()
            recording = nil
            reload()
            selectedID = saved.id
            message = saved.chunks.isEmpty ? "No audio was captured." : "Recording saved."
        } catch {
            recording = nil
            message = error.localizedDescription
        }
    }

    func transcribe(_ meeting: Meeting, installModelFirst: Bool = false) async {
        guard busy == nil else { return }
        let locale = Locale(identifier: speechLocale)
        do {
            if !(await AppleSpeechTranscriber.isInstalled(locale)) {
                guard installModelFirst else { needsModelInstall = true; return }
                busy = .installingModel
                try await AppleSpeechTranscriber.install(locale)
            }
            needsModelInstall = false
            busy = .transcribing
            _ = try await Pipeline.transcribe(meeting, store: store, with: AppleSpeechTranscriber(), locale: locale)
            message = "Transcript ready."
        } catch {
            message = "Transcription failed: \(error.localizedDescription) Audio is kept."
        }
        busy = nil
        reload()
    }

    func makeMinutes(_ meeting: Meeting) async {
        guard busy == nil, let current = store.list().first(where: { $0.id == meeting.id }) else { return }
        busy = .minutes
        do {
            _ = try await Pipeline.generateMinutes(current, store: store, with: OnDeviceMinutes(), outputLanguage: outputLanguage)
            message = "Minutes ready."
        } catch let error as PipelineError {
            message = "The model's minutes were rejected (\(error)). Transcript unchanged."
        } catch {
            message = error.localizedDescription
        }
        busy = nil
        reload()
    }
}

func clock(_ seconds: TimeInterval) -> String {
    let s = Int(max(0, seconds))
    return s >= 3600
        ? String(format: "%d:%02d:%02d", s / 3600, s % 3600 / 60, s % 60)
        : String(format: "%02d:%02d", s / 60, s % 60)
}
