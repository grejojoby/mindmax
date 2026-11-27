import AVFAudio
import Foundation

public struct AudioSlice: Equatable, Sendable {
    public var url: URL
    public var start: TimeInterval
    public var end: TimeInterval
}

/// Cuts the recording into upload slices of about `target` seconds, at the quietest
/// ~50 ms window in the last `search` seconds so words are less likely to be cut,
/// and writes each as mono AAC .m4a. Memory stays near one slice.
public enum AudioSlicer {
    public static func slices(chunks: [URL], into directory: URL, target: TimeInterval = 180,
                              search: TimeInterval = 8) throws -> [AudioSlice] {
        try FileManager.default.createDirectory(at: directory, withIntermediateDirectories: true)
        var out: [AudioSlice] = []
        var pending: [Float] = []
        var pendingStart = 0.0
        var rate = 0.0

        func emit(_ count: Int) throws {
            let url = directory.appendingPathComponent(String(format: "slice-%04d.m4a", out.count + 1))
            try writeAAC(Array(pending[0..<count]), rate: rate, to: url)
            out.append(AudioSlice(url: url, start: pendingStart, end: pendingStart + Double(count) / rate))
            pending.removeFirst(count)
            pendingStart += Double(count) / rate
        }

        for url in chunks {
            let file = try AVAudioFile(forReading: url)
            if rate == 0 { rate = file.processingFormat.sampleRate }
            guard file.processingFormat.sampleRate == rate else { throw PipelineError.noAudio }
            while file.framePosition < file.length {
                guard let buf = AVAudioPCMBuffer(pcmFormat: file.processingFormat, frameCapacity: 16_384) else { break }
                try file.read(into: buf, frameCount: 16_384)
                if buf.frameLength == 0 { break }
                pending.append(contentsOf: UnsafeBufferPointer(start: buf.floatChannelData![0], count: Int(buf.frameLength)))
                while Double(pending.count) >= target * rate {
                    try emit(quietCut(pending, rate: rate, target: target, search: search))
                }
            }
        }
        if Double(pending.count) / max(rate, 1) >= 0.25 { try emit(pending.count) }
        return out
    }

    /// Index to cut at: the quietest 50 ms window within `search` seconds before `target`.
    public static func quietCut(_ samples: [Float], rate: Double, target: TimeInterval, search: TimeInterval) -> Int {
        let end = min(Int(target * rate), samples.count)
        let window = max(Int(0.05 * rate), 1)
        let stride = max(window / 5, 1)
        let low = max(end - Int(search * rate), window)
        guard end - window > low else { return end }
        var best = end, bestEnergy = Float.greatestFiniteMagnitude
        var p = low
        while p <= end - window {
            var e: Float = 0
            for i in p..<(p + window) { e += samples[i] * samples[i] }
            if e < bestEnergy { bestEnergy = e; best = p + window / 2 }
            p += stride
        }
        return best
    }

    /// Encodes the whole recording as one mono AAC .m4a, streaming chunk by chunk (memory stays small). Returns its
    /// duration in seconds. Used for providers that take one file per meeting (Sarvam batch jobs).
    @discardableResult
    public static func encodeWhole(chunks: [URL], to url: URL) throws -> TimeInterval {
        var writer: AVAudioFile?
        var rate = 0.0
        var frames: AVAudioFramePosition = 0
        for chunk in chunks {
            let file = try AVAudioFile(forReading: chunk)
            if rate == 0 {
                rate = file.processingFormat.sampleRate
                writer = try AVAudioFile(forWriting: url, settings: [AVFormatIDKey: kAudioFormatMPEG4AAC, AVSampleRateKey: rate,
                                                                    AVNumberOfChannelsKey: 1, AVEncoderBitRateKey: 32_000])
            }
            guard file.processingFormat.sampleRate == rate, file.processingFormat.channelCount == 1 else { throw PipelineError.noAudio }
            while file.framePosition < file.length {
                guard let buf = AVAudioPCMBuffer(pcmFormat: file.processingFormat, frameCapacity: 16_384) else { break }
                try file.read(into: buf, frameCount: 16_384)
                if buf.frameLength == 0 { break }
                try writer?.write(from: buf)
                frames += AVAudioFramePosition(buf.frameLength)
            }
        }
        guard rate > 0, frames > 0 else { throw PipelineError.noAudio }
        return Double(frames) / rate
    }

    private static func writeAAC(_ samples: [Float], rate: Double, to url: URL) throws {
        let settings: [String: Any] = [
            AVFormatIDKey: kAudioFormatMPEG4AAC, AVSampleRateKey: rate,
            AVNumberOfChannelsKey: 1, AVEncoderBitRateKey: 32_000,
        ]
        let file = try AVAudioFile(forWriting: url, settings: settings)
        let format = AVAudioFormat(commonFormat: .pcmFormatFloat32, sampleRate: rate, channels: 1, interleaved: false)!
        var offset = 0
        while offset < samples.count {
            let n = min(16_384, samples.count - offset)
            let buf = AVAudioPCMBuffer(pcmFormat: format, frameCapacity: AVAudioFrameCount(n))!
            buf.frameLength = AVAudioFrameCount(n)
            samples.withUnsafeBufferPointer { src in
                buf.floatChannelData![0].update(from: src.baseAddress! + offset, count: n)
            }
            try file.write(from: buf)
            offset += n
        }
    }
}
