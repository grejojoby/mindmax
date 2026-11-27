import AVFoundation
import CoreMedia
import Foundation
import MindmaxCore
import ScreenCaptureKit

enum RecorderError: LocalizedError {
    case permissionDenied
    case noInput
    case screenRecordingDenied
    var errorDescription: String? {
        switch self {
        case .permissionDenied: "Microphone access is off. Allow Mindmax in System Settings > Privacy & Security > Microphone."
        case .noInput: "No microphone input is available."
        case .screenRecordingDenied: "Recording this Mac's audio needs Screen & System Audio Recording permission. Allow Mindmax in System Settings > Privacy & Security, then try again."
        }
    }
}

/// Captures the default microphone, and optionally this Mac's audio output (a call's other side, L1), into durable
/// chunks. Every closed chunk is recorded in the manifest immediately, so an interruption keeps prior audio.
final class MicRecorder {
    /// System audio (ScreenCaptureKit) when the meeting records this Mac's sound as well; mixed with the microphone.
    private var system: SystemAudioCapture?
    private var mixer: AudioMixer?
    private static let mixRate = 48_000.0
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

    func start(_ meeting: Meeting, store: MeetingStore, includeSystemAudio: Bool = false) async throws {
        let input = engine.inputNode
        let inFormat = input.outputFormat(forBus: 0)
        guard inFormat.sampleRate > 0, inFormat.channelCount > 0 else { throw RecorderError.noInput }
        mixer = nil
        system = nil
        // With system audio both sources are converted to one rate and mixed; otherwise the microphone's own rate.
        let rate = includeSystemAudio ? Self.mixRate : inFormat.sampleRate
        let mono = AVAudioFormat(commonFormat: .pcmFormatFloat32, sampleRate: rate, channels: 1, interleaved: false)!
        let converter = AVAudioConverter(from: inFormat, to: mono)!
        sampleRate = rate
        if includeSystemAudio {
            let mixer = AudioMixer(sources: 2, maxLagFrames: Int(rate / 2))
            self.mixer = mixer
            let capture = SystemAudioCapture(sampleRate: rate) { [weak self] samples in
                guard let self else { return }
                self.queue.async { self.write(mixer.push(samples, source: 1), format: mono) }
            }
            try await capture.start()
            system = capture
        }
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
            let capacity = AVAudioFrameCount(Double(buffer.frameLength) * mono.sampleRate / inFormat.sampleRate) + 64
            let out = AVAudioPCMBuffer(pcmFormat: mono, frameCapacity: capacity)!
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
                if let mixer = self.mixer {
                    let samples = Array(UnsafeBufferPointer(start: out.floatChannelData![0], count: Int(out.frameLength)))
                    self.write(mixer.push(samples, source: 0), format: mono)
                } else {
                    self.append(out)
                }
            }
        }
        try engine.start()
    }

    /// On the recorder queue: writes mixed samples as one buffer.
    private func write(_ samples: [Float], format: AVAudioFormat) {
        guard !samples.isEmpty, let buf = AVAudioPCMBuffer(pcmFormat: format, frameCapacity: AVAudioFrameCount(samples.count)) else { return }
        buf.frameLength = AVAudioFrameCount(samples.count)
        samples.withUnsafeBufferPointer { buf.floatChannelData![0].update(from: $0.baseAddress!, count: samples.count) }
        append(buf)
    }

    /// On the recorder queue: appends audio unless paused.
    private func append(_ buffer: AVAudioPCMBuffer) {
        guard !paused else { return }
        do {
            try writer?.append(buffer)
            recordedFrames += Int64(buffer.frameLength)
        } catch {
            // A failed write ends capture cleanly; chunks already closed are kept.
            paused = true
        }
    }

    func pause() { queue.sync { paused = true } }
    func resume() { queue.sync { paused = false } }

    /// Stops capture, closes the open chunk and returns the saved meeting.
    func stop() async throws -> Meeting {
        engine.inputNode.removeTap(onBus: 0)
        engine.stop()
        await system?.stop()
        system = nil
        return try queue.sync {
            if let mixer, let format = AVAudioFormat(commonFormat: .pcmFormatFloat32, sampleRate: sampleRate, channels: 1, interleaved: false) {
                write(mixer.flush(), format: format)
            }
            mixer = nil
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

/// This Mac's audio output through ScreenCaptureKit, as mono float samples at `sampleRate`. ScreenCaptureKit needs a
/// display in its filter; video is reduced to the minimum and dropped. Mindmax's own sound is excluded.
final class SystemAudioCapture: NSObject, SCStreamOutput, SCStreamDelegate {
    private let sampleRate: Double
    private let onSamples: ([Float]) -> Void
    private var stream: SCStream?
    private let queue = DispatchQueue(label: "mindmax.system-audio")

    init(sampleRate: Double, onSamples: @escaping ([Float]) -> Void) {
        self.sampleRate = sampleRate
        self.onSamples = onSamples
    }

    func start() async throws {
        let content: SCShareableContent
        do { content = try await SCShareableContent.excludingDesktopWindows(false, onScreenWindowsOnly: true) }
        catch { throw RecorderError.screenRecordingDenied }
        guard let display = content.displays.first else { throw RecorderError.screenRecordingDenied }
        let filter = SCContentFilter(display: display, excludingWindows: [])
        let config = SCStreamConfiguration()
        config.capturesAudio = true
        config.excludesCurrentProcessAudio = true
        config.sampleRate = Int(sampleRate)
        config.channelCount = 1
        config.width = 2
        config.height = 2
        config.minimumFrameInterval = CMTime(value: 1, timescale: 1)
        let stream = SCStream(filter: filter, configuration: config, delegate: self)
        try stream.addStreamOutput(self, type: .audio, sampleHandlerQueue: queue)
        try await stream.startCapture()
        self.stream = stream
    }

    func stop() async {
        try? await stream?.stopCapture()
        stream = nil
    }

    func stream(_ stream: SCStream, didOutputSampleBuffer sampleBuffer: CMSampleBuffer, of type: SCStreamOutputType) {
        guard type == .audio, sampleBuffer.isValid else { return }
        var samples: [Float] = []
        try? sampleBuffer.withAudioBufferList { list, _ in
            // Mono float32: one buffer. With several channels, average them.
            let buffers = Array(list)
            guard let first = buffers.first, let data = first.mData else { return }
            let count = Int(first.mDataByteSize) / MemoryLayout<Float>.size
            samples = Array(UnsafeBufferPointer(start: data.assumingMemoryBound(to: Float.self), count: count))
            if buffers.count > 1 {
                for b in buffers.dropFirst() {
                    guard let d = b.mData else { continue }
                    let p = d.assumingMemoryBound(to: Float.self)
                    for i in 0..<min(count, Int(b.mDataByteSize) / MemoryLayout<Float>.size) { samples[i] += p[i] }
                }
                let n = Float(buffers.count)
                for i in samples.indices { samples[i] /= n }
            }
        }
        if !samples.isEmpty { onSamples(samples) }
    }
}
