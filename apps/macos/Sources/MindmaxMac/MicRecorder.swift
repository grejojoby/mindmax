import AVFoundation
import Foundation
import MindmaxCore

enum RecorderError: LocalizedError {
    case permissionDenied
    case noInput
    var errorDescription: String? {
        switch self {
        case .permissionDenied: "Microphone access is off. Allow Mindmax in System Settings > Privacy & Security > Microphone."
        case .noInput: "No microphone input is available."
        }
    }
}

/// Captures the default microphone into durable chunks. Every closed chunk is
/// recorded in the manifest immediately, so an interruption keeps prior audio.
final class MicRecorder {
    private let engine = AVAudioEngine()
    private let queue = DispatchQueue(label: "mindmax.recorder")
    private var writer: ChunkWriter?
    private var meeting: Meeting?
    private var store: MeetingStore?
    private var paused = false
    private(set) var recordedFrames: Int64 = 0
    private var sampleRate: Double = 16_000

    static func requestPermission() async -> Bool {
        switch AVCaptureDevice.authorizationStatus(for: .audio) {
        case .authorized: return true
        case .notDetermined: return await AVCaptureDevice.requestAccess(for: .audio)
        default: return false
        }
    }

    var elapsed: TimeInterval { queue.sync { Double(recordedFrames) / sampleRate } }

    func start(_ meeting: Meeting, store: MeetingStore) throws {
        let input = engine.inputNode
        let inFormat = input.outputFormat(forBus: 0)
        guard inFormat.sampleRate > 0, inFormat.channelCount > 0 else { throw RecorderError.noInput }
        let mono = AVAudioFormat(commonFormat: .pcmFormatFloat32, sampleRate: inFormat.sampleRate, channels: 1, interleaved: false)!
        let converter = AVAudioConverter(from: inFormat, to: mono)!
        sampleRate = inFormat.sampleRate
        self.meeting = meeting
        self.store = store
        recordedFrames = 0
        paused = false
        writer = ChunkWriter(directory: store.directory(for: meeting.id), chunkSeconds: 60) { [weak self] chunk in
            guard let self, var m = self.meeting else { return }
            m.chunks.append(chunk)
            self.meeting = m
            try? store.save(m)
        }
        input.installTap(onBus: 0, bufferSize: 4096, format: inFormat) { [weak self] buffer, _ in
            guard let self else { return }
            let out = AVAudioPCMBuffer(pcmFormat: mono, frameCapacity: buffer.frameLength)!
            var supplied = false
            var error: NSError?
            converter.convert(to: out, error: &error) { _, status in
                if supplied { status.pointee = .noDataNow; return nil }
                supplied = true
                status.pointee = .haveData
                return buffer
            }
            guard error == nil else { return }
            self.queue.async {
                guard !self.paused else { return }
                do {
                    try self.writer?.append(out)
                    self.recordedFrames += Int64(out.frameLength)
                } catch {
                    // A failed write ends capture cleanly; chunks already closed are kept.
                    self.paused = true
                }
            }
        }
        try engine.start()
    }

    func pause() { queue.sync { paused = true } }
    func resume() { queue.sync { paused = false } }

    /// Stops capture, closes the open chunk and returns the saved meeting.
    func stop() throws -> Meeting {
        engine.inputNode.removeTap(onBus: 0)
        engine.stop()
        return try queue.sync {
            writer?.finish()
            writer = nil
            guard var m = meeting, let store else { throw RecorderError.noInput }
            m.state = .saved
            try store.save(m)
            meeting = nil
            return m
        }
    }
}
