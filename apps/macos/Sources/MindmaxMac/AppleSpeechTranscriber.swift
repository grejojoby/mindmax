import AVFoundation
import CoreMedia
import Foundation
import MindmaxCore
import Speech

enum SpeechError: LocalizedError {
    case unsupportedLocale(String)
    case modelNotInstalled(String)
    var errorDescription: String? {
        switch self {
        case .unsupportedLocale(let l): "On-device speech recognition does not support \(l) on this Mac."
        case .modelNotInstalled(let l): "The on-device speech model for \(l) is not installed."
        }
    }
}

/// On-device transcription with Apple's SpeechTranscriber. Hindi and
/// Hinglish quality are unmeasured; the result is stored as the provider's
/// original text. Chunks are streamed as one continuous input.
struct AppleSpeechTranscriber: Transcriber {
    let providerName = "apple-speechtranscriber-ondevice"

    static func isInstalled(_ locale: Locale) async -> Bool {
        guard let supported = await SpeechTranscriber.supportedLocale(equivalentTo: locale) else { return false }
        return await SpeechTranscriber.installedLocales.contains { $0.identifier(.bcp47) == supported.identifier(.bcp47) }
    }

    /// Downloads the language model from Apple. Call only after the user agrees.
    static func install(_ locale: Locale) async throws {
        guard let supported = await SpeechTranscriber.supportedLocale(equivalentTo: locale) else {
            throw SpeechError.unsupportedLocale(locale.identifier)
        }
        let module = SpeechTranscriber(locale: supported, transcriptionOptions: [], reportingOptions: [], attributeOptions: [.audioTimeRange])
        if let request = try await AssetInventory.assetInstallationRequest(supporting: [module]) {
            try await request.downloadAndInstall()
        }
    }

    func transcribe(chunks: [URL], locale: Locale) async throws -> [TranscriptSegment] {
        guard let supported = await SpeechTranscriber.supportedLocale(equivalentTo: locale) else {
            throw SpeechError.unsupportedLocale(locale.identifier)
        }
        guard await Self.isInstalled(locale) else { throw SpeechError.modelNotInstalled(supported.identifier) }

        let module = SpeechTranscriber(locale: supported, transcriptionOptions: [], reportingOptions: [], attributeOptions: [.audioTimeRange])
        let analyzer = SpeechAnalyzer(modules: [module])
        guard let target = await SpeechAnalyzer.bestAvailableAudioFormat(compatibleWith: [module]) else {
            throw SpeechError.unsupportedLocale(locale.identifier)
        }

        let collector = Task { () -> [TranscriptSegment] in
            var out: [TranscriptSegment] = []
            for try await result in module.results {
                let text = String(result.text.characters).trimmingCharacters(in: .whitespacesAndNewlines)
                guard !text.isEmpty else { continue }
                let start = result.range.start.seconds
                let end = result.range.end.seconds
                out.append(TranscriptSegment(id: "", start: start.isFinite ? start : 0,
                                             end: end.isFinite ? end : 0, text: text,
                                             language: supported.identifier(.bcp47)))
            }
            return out
        }

        let (stream, continuation) = AsyncStream.makeStream(of: AnalyzerInput.self)
        try await analyzer.start(inputSequence: stream)
        do {
            for url in chunks { try Self.feed(url, to: continuation, target: target) }
        } catch {
            continuation.finish()
            collector.cancel()
            await analyzer.cancelAndFinishNow()
            throw error
        }
        continuation.finish()
        try await analyzer.finalizeAndFinishThroughEndOfInput()
        return try await collector.value
    }

    private static func feed(_ url: URL, to continuation: AsyncStream<AnalyzerInput>.Continuation,
                             target: AVAudioFormat) throws {
        let file = try AVAudioFile(forReading: url)
        let source = file.processingFormat
        let converter = AVAudioConverter(from: source, to: target)
        let frames: AVAudioFrameCount = 8192
        while file.framePosition < file.length {
            guard let buffer = AVAudioPCMBuffer(pcmFormat: source, frameCapacity: frames) else { break }
            try file.read(into: buffer, frameCount: frames)
            if buffer.frameLength == 0 { break }
            if source == target {
                continuation.yield(AnalyzerInput(buffer: buffer))
                continue
            }
            guard let converter else { break }
            let capacity = AVAudioFrameCount(Double(buffer.frameLength) * target.sampleRate / source.sampleRate) + 16
            guard let out = AVAudioPCMBuffer(pcmFormat: target, frameCapacity: capacity) else { break }
            var supplied = false
            var error: NSError?
            converter.convert(to: out, error: &error) { _, status in
                if supplied { status.pointee = .noDataNow; return nil }
                supplied = true
                status.pointee = .haveData
                return buffer
            }
            if let error { throw error }
            if out.frameLength > 0 { continuation.yield(AnalyzerInput(buffer: out)) }
        }
    }
}
