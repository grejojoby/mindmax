import Foundation

/// A text model that answers one prompt (P4.5 parity). Generators wrap a provider (FastRouter) or Apple's on-device
/// model in this so long transcripts can be summarised in windows and merged, as the server does.
public protocol TextModel: Sendable {
    var providerName: String { get }
    /// The longest transcript text (in characters) one request should carry.
    var maxTranscriptCharacters: Int { get }
    func complete(system: String, user: String) async throws -> String
}

/// Minutes from a TextModel. A transcript that fits in one request is summarised once. A longer one (up to
/// `maxTotalCharacters`) is cut into windows at segment boundaries, each summarised and checked on its own, then the
/// parts are merged; the merge may cite only lines the parts cited. Mirrors internal/meetings/pipeline.go Minutes.
public struct WindowedMinutes: MinutesGenerator {
    public let model: any TextModel
    public var maxTotalCharacters: Int
    public var providerName: String { model.providerName }

    public init(model: any TextModel, maxTotalCharacters: Int = 500_000) {
        self.model = model
        self.maxTotalCharacters = maxTotalCharacters
    }

    public func generate(from transcript: Transcript, outputLanguage: String, meetingDate: String?) async throws -> Minutes {
        let length = MinutesParsing.textLength(transcript.segments)
        guard length <= maxTotalCharacters else { throw PipelineError.transcriptTooLong(length) }
        let limit = model.maxTranscriptCharacters
        let system = MinutesParsing.system(outputLanguage: outputLanguage, meetingDate: meetingDate)
        if length <= limit {
            return try await once(transcript, system: system, outputLanguage: outputLanguage, limit: limit)
        }
        // Windows a bit under the limit leave room for segment ids in the prompt.
        var parts: [Minutes] = []
        var cited = Set<String>()
        for window in MinutesParsing.windows(transcript.segments, limit: limit * 6 / 10) {
            try Task.checkCancellation()
            let part = Transcript(provider: transcript.provider, locale: transcript.locale, segments: window, timing: transcript.timing)
            let m = try await once(part, system: system, outputLanguage: outputLanguage, limit: limit)
            try Pipeline.validate(m, against: part)
            cited.formUnion(MinutesParsing.evidence(m))
            parts.append(m)
        }
        let merged = try await merge(parts, outputLanguage: outputLanguage, limit: limit)
        if let stray = MinutesParsing.evidence(merged).first(where: { !cited.contains($0) }) {
            throw PipelineError.unknownEvidence("merge: \(stray)")
        }
        return merged
    }

    private func once(_ transcript: Transcript, system: String, outputLanguage: String, limit: Int) async throws -> Minutes {
        let reply = try await model.complete(system: system, user: try MinutesParsing.user(for: transcript, limit: limit))
        return try MinutesParsing.parse(reply, outputLanguage: outputLanguage, provider: providerName)
    }

    /// Merges parts in one request, or, when they do not fit, merges each half first.
    private func merge(_ parts: [Minutes], outputLanguage: String, limit: Int) async throws -> Minutes {
        if parts.count == 1 { return parts[0] }
        let user = try MinutesParsing.mergeUser(parts)
        if user.count > limit, parts.count > 2 {
            let mid = parts.count / 2
            let left = try await merge(Array(parts[..<mid]), outputLanguage: outputLanguage, limit: limit)
            let right = try await merge(Array(parts[mid...]), outputLanguage: outputLanguage, limit: limit)
            return try await merge([left, right], outputLanguage: outputLanguage, limit: limit)
        }
        let reply = try await model.complete(system: MinutesParsing.mergeSystem(outputLanguage: outputLanguage), user: user)
        return try MinutesParsing.parse(reply, outputLanguage: outputLanguage, provider: providerName)
    }
}
