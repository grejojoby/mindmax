import Foundation

/// Transcription through FastRouter (`POST /audio/transcriptions`). Sends audio off
/// this Mac, so callers must have the user's audio-egress consent. Language is
/// the provider's automatic detection when `config.language` is nil; the model
/// returns no timestamps, so segment times are estimated (see SentenceTiming).
public struct FastRouterTranscriber: Transcriber {
    public let client: FastRouterClient
    public let workDirectory: URL
    public var sliceSeconds: TimeInterval = 180
    public var providerName: String { "fastrouter:\(client.config.transcriptionModel)" }
    public var timing: TranscriptTiming { .estimated }

    public init(client: FastRouterClient, workDirectory: URL, sliceSeconds: TimeInterval = 180) {
        self.client = client
        self.workDirectory = workDirectory
        self.sliceSeconds = sliceSeconds
    }

    public func transcribe(chunks: [URL], locale: Locale) async throws -> [TranscriptSegment] {
        _ = try client.validate(model: client.config.transcriptionModel)
        let dir = workDirectory.appendingPathComponent("slices-\(UUID().uuidString)", isDirectory: true)
        defer { try? FileManager.default.removeItem(at: dir) }
        let target = FastRouterConfig.isSarvam(client.config.transcriptionModel) ? min(sliceSeconds, FastRouterConfig.sarvamSliceSeconds) : sliceSeconds
        let slices = try AudioSlicer.slices(chunks: chunks, into: dir, target: target)
        var segments: [TranscriptSegment] = []
        for slice in slices {
            try Task.checkCancellation()
            let text = try await client.transcribe(audio: slice.url)
            segments += SentenceTiming.segments(text: text, start: slice.start, end: slice.end,
                                                language: client.config.language)
        }
        return segments // any failed slice throws: no partial transcript is kept
    }
}

/// The FastRouter summary model as a TextModel. Sends transcript text off this Mac. Use it through
/// WindowedMinutes, which summarises long meetings in windows and merges them (P4.5).
public struct FastRouterMinutes: TextModel {
    public let client: FastRouterClient
    public var providerName: String { "fastrouter:\(client.config.summaryModel)" }
    public var maxTranscriptCharacters: Int { MinutesParsing.maxTranscriptCharacters }

    public init(client: FastRouterClient) { self.client = client }

    public func complete(system: String, user: String) async throws -> String {
        try await client.complete(system: system, user: user)
    }
}
