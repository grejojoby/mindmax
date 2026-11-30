import Foundation

/// The JSON delivered to `POST /api/v1/meetings/{id}/results` (see
/// docs/meeting-ai-contract.md). Optional fields are written as explicit nulls.
public struct ResultPayload: Encodable, Equatable {
    public struct PTranscript: Encodable, Equatable {
        public var provider: String, locale: String, timing: String
        public var segments: [PSegment]
    }
    public struct PSegment: Encodable, Equatable {
        public var id: String, text: String
        public var start: Double, end: Double
        public var language: String?
        /// "Speaker 1", "Speaker 2"… when the engine separates speakers (Sarvam); null otherwise.
        public var speaker: String? = nil
        public func encode(to e: Encoder) throws {
            var c = e.container(keyedBy: Keys.self)
            try c.encode(id, forKey: .id); try c.encode(start, forKey: .start); try c.encode(end, forKey: .end)
            try c.encode(text, forKey: .text); try c.encode(language, forKey: .language); try c.encode(speaker, forKey: .speaker)
        }
        enum Keys: String, CodingKey { case id, start, end, text, language, speaker }
    }
    public struct PMinutes: Encodable, Equatable {
        public var provider: String, outputLanguage: String
        public var summary: [SummaryPoint]
        public var actionItems: [PAction]
        public var conclusions: [Conclusion]
    }
    public struct PAction: Encodable, Equatable {
        public var task: String
        public var owner: String?, deadline: String?
        public var evidence: [String]
        public var review: String? = nil
        public func encode(to e: Encoder) throws {
            var c = e.container(keyedBy: Keys.self)
            try c.encode(task, forKey: .task); try c.encode(owner, forKey: .owner)
            try c.encode(deadline, forKey: .deadline); try c.encode(evidence, forKey: .evidence)
            try c.encodeIfPresent(review, forKey: .review)
        }
        enum Keys: String, CodingKey { case task, owner, deadline, evidence, review }
    }

    public var transcript: PTranscript
    /// Nil for a transcript-only result (Apple transcript on this Mac; the server can write the minutes later).
    public var minutes: PMinutes?

    /// nil unless the meeting has both a transcript and minutes.
    public init?(_ meeting: Meeting) {
        guard let t = meeting.transcript else { return nil }
        transcript = PTranscript(provider: t.provider, locale: t.locale, timing: (t.timing ?? .exact).rawValue,
                                 segments: t.segments.map { PSegment(id: $0.id, text: $0.text, start: $0.start, end: $0.end, language: $0.language, speaker: $0.speaker) })
        minutes = meeting.minutes.map { m in
            PMinutes(provider: m.provider, outputLanguage: m.outputLanguage, summary: m.summary,
                     actionItems: m.actionItems.map { PAction(task: $0.task, owner: $0.owner, deadline: $0.deadline, evidence: $0.evidence, review: $0.review) },
                     conclusions: m.conclusions)
        }
    }

    /// A JSON object for a WKScriptMessage reply.
    public func jsonObject() throws -> Any {
        try JSONSerialization.jsonObject(with: JSONEncoder().encode(self))
    }
}

/// Meeting IDs arrive from web content and become directory names. Accept only a
/// canonical UUID so a page can never pick a path.
public enum MeetingID {
    public static func canonical(_ raw: String) -> String? {
        guard raw.count == 36, let uuid = UUID(uuidString: raw) else { return nil }
        return uuid.uuidString
    }
}
