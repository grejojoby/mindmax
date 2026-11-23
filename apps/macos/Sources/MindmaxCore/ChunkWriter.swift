import AVFAudio
import Foundation

/// Writes microphone buffers into rolling mono 16-bit CAF chunks. A chunk is
/// reported only after its file is closed, so a crash loses at most the open one.
public final class ChunkWriter {
    private let directory: URL
    private let chunkSeconds: Double
    private let onChunk: (ChunkInfo) -> Void
    private var file: AVAudioFile?
    private var name = ""
    private var frames: Int64 = 0
    private var sampleRate: Double = 0
    private var nextIndex: Int

    public init(directory: URL, chunkSeconds: Double = 60, firstIndex: Int = 1,
                onChunk: @escaping (ChunkInfo) -> Void) {
        self.directory = directory
        self.chunkSeconds = chunkSeconds
        self.nextIndex = firstIndex
        self.onChunk = onChunk
    }

    public func append(_ buffer: AVAudioPCMBuffer) throws {
        guard buffer.frameLength > 0 else { return }
        if file == nil { try openChunk(sampleRate: buffer.format.sampleRate) }
        try file?.write(from: buffer)
        frames += Int64(buffer.frameLength)
        if Double(frames) >= chunkSeconds * sampleRate { closeChunk() }
    }

    /// Closes the open chunk, if any has audio.
    public func finish() { closeChunk() }

    private func openChunk(sampleRate: Double) throws {
        name = String(format: "chunk-%04d.caf", nextIndex)
        self.sampleRate = sampleRate
        frames = 0
        let settings: [String: Any] = [
            AVFormatIDKey: kAudioFormatLinearPCM,
            AVSampleRateKey: sampleRate,
            AVNumberOfChannelsKey: 1,
            AVLinearPCMBitDepthKey: 16,
            AVLinearPCMIsFloatKey: false,
            AVLinearPCMIsBigEndianKey: false,
        ]
        file = try AVAudioFile(forWriting: directory.appendingPathComponent(name), settings: settings)
    }

    private func closeChunk() {
        guard file != nil else { return }
        file = nil // releasing the AVAudioFile finalizes the CAF header
        if frames > 0 {
            onChunk(ChunkInfo(index: nextIndex, file: name, frames: frames, sampleRate: sampleRate))
        }
        nextIndex += 1
    }
}
