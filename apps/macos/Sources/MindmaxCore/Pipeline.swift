import Foundation

/// Produces transcript segments for the concatenation of `chunks`, with times
/// measured from the start of the first chunk. Implementations must treat the
/// chunks as one continuous stream so words are not cut at chunk boundaries.
public protocol Transcriber: Sendable {
    var providerName: String { get }
    var timing: TranscriptTiming { get }
    func transcribe(chunks: [URL], locale: Locale) async throws -> [TranscriptSegment]
}

extension Transcriber {
    public var timing: TranscriptTiming { .exact }
}

/// Produces minutes from a transcript. Output is untrusted until validated.
public protocol MinutesGenerator: Sendable {
    var providerName: String { get }
    func generate(from transcript: Transcript, outputLanguage: String, meetingDate: String?) async throws -> Minutes
}

public enum PipelineError: Error, Equatable, LocalizedError {
    case noAudio
    case emptyTranscript
    case missingEvidence(String)
    case unknownEvidence(String)
    case badOutput
    case transcriptTooLong(Int)

    public var errorDescription: String? {
        switch self {
        case .noAudio: "This meeting has no saved audio."
        case .emptyTranscript: "No speech was found, so there is no transcript."
        case .missingEvidence(let w): "A claim cited no transcript segment (\(w))."
        case .unknownEvidence(let w): "A claim cited a segment that does not exist (\(w))."
        case .badOutput: "The model did not return usable minutes."
        case .transcriptTooLong(let n): "The transcript, or one stretch of it, is \(n) characters: too long to summarize."
        }
    }
}

public enum Pipeline {
    /// Transcribes a meeting's chunks and returns the meeting with its transcript
    /// stored. Segment IDs are assigned here so they are stable and unique.
    public static func transcribe(_ meeting: Meeting, store: MeetingStore,
                                  with transcriber: any Transcriber, locale: Locale) async throws -> Meeting {
        guard !meeting.chunks.isEmpty else { throw PipelineError.noAudio }
        let urls = meeting.chunks.map { store.chunkURL(meeting: meeting, chunk: $0) }
        let raw = try await transcriber.transcribe(chunks: urls, locale: locale)
        let segments = raw
            .filter { !$0.text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty }
            .enumerated()
            .map { i, s in
                var s = s
                s.id = String(format: "s%04d", i + 1)
                return s
            }
        guard !segments.isEmpty else { throw PipelineError.emptyTranscript }
        var out = meeting
        out.transcript = Transcript(provider: transcriber.providerName, locale: locale.identifier,
                                    segments: segments, timing: transcriber.timing == .exact ? nil : transcriber.timing)
        out.minutes = nil // derived output of an older transcript is stale
        out.transcribedAt = Date()
        try store.save(out)
        return out
    }

    /// Generates minutes and rejects any claim that is not tied to real segments.
    public static func generateMinutes(_ meeting: Meeting, store: MeetingStore,
                                       with generator: any MinutesGenerator, outputLanguage: String) async throws -> Meeting {
        guard let transcript = meeting.transcript else { throw PipelineError.emptyTranscript }
        let minutes = try await generator.generate(from: transcript, outputLanguage: outputLanguage,
                                                   meetingDate: MinutesParsing.meetingDate(meeting.createdAt))
        try validate(minutes, against: transcript)
        var out = meeting
        out.minutes = minutes
        try store.save(out)
        return out
    }

    public static func validate(_ minutes: Minutes, against transcript: Transcript) throws {
        let ids = Set(transcript.segments.map(\.id))
        func check(_ label: String, _ evidence: [String]) throws {
            if evidence.isEmpty { throw PipelineError.missingEvidence(label) }
            if let bad = evidence.first(where: { !ids.contains($0) }) {
                throw PipelineError.unknownEvidence("\(label): \(bad)")
            }
        }
        for p in minutes.summary { try check("summary: \(p.text)", p.evidence) }
        for a in minutes.actionItems { try check("action: \(a.task)", a.evidence) }
        for c in minutes.conclusions {
            try check("conclusion: \(c.text)", c.evidence)
            if c.kind == .conditional, (c.condition ?? "").trimmingCharacters(in: .whitespaces).isEmpty { throw PipelineError.badOutput }
        }
    }
}
