import Foundation

public enum MeetingState: String, Codable, Sendable {
    case recording, interrupted, saved
}

public struct ChunkInfo: Codable, Equatable, Sendable {
    public var index: Int
    public var file: String
    public var frames: Int64
    public var sampleRate: Double
    public var duration: TimeInterval { sampleRate > 0 ? Double(frames) / sampleRate : 0 }

    public init(index: Int, file: String, frames: Int64, sampleRate: Double) {
        self.index = index
        self.file = file
        self.frames = frames
        self.sampleRate = sampleRate
    }
}

public struct TranscriptSegment: Codable, Equatable, Sendable, Identifiable {
    public var id: String
    public var start: TimeInterval
    public var end: TimeInterval
    public var text: String
    /// Never guessed: nil until a provider reports it.
    public var language: String?
    public var speaker: String?

    public init(id: String, start: TimeInterval, end: TimeInterval, text: String,
                language: String? = nil, speaker: String? = nil) {
        self.id = id
        self.start = start
        self.end = end
        self.text = text
        self.language = language
        self.speaker = speaker
    }
}


public enum TranscriptTiming: String, Codable, Sendable {
    /// Times come from the speech engine.
    case exact
    /// The provider returned no timestamps; sentence times are interpolated inside each audio slice.
    case estimated
}

public struct Transcript: Codable, Equatable, Sendable {
    public var provider: String
    /// Spoken-language code, or "auto" when the provider detected it.
    public var locale: String
    public var createdAt: Date
    public var segments: [TranscriptSegment]
    /// nil in older manifests means exact.
    public var timing: TranscriptTiming?

    public var timingIsEstimated: Bool { timing == .estimated }

    public init(provider: String, locale: String, createdAt: Date = Date(),
                segments: [TranscriptSegment], timing: TranscriptTiming? = nil) {
        self.provider = provider
        self.locale = locale
        self.createdAt = createdAt
        self.segments = segments
        self.timing = timing
    }

}

public struct SummaryPoint: Codable, Equatable, Sendable {
    public var text: String
    public var evidence: [String]
    public init(text: String, evidence: [String]) {
        self.text = text
        self.evidence = evidence
    }
}

public struct ActionItem: Codable, Equatable, Sendable {
    public var task: String
    /// Only set when the transcript names the owner or deadline.
    public var owner: String?
    public var deadline: String?
    public var evidence: [String]
    /// Why the owner, deadline or commitment needs checking (P4.6).
    public var review: String?
    public init(task: String, owner: String? = nil, deadline: String? = nil, evidence: [String], review: String? = nil) {
        self.task = task
        self.owner = owner
        self.deadline = deadline
        self.evidence = evidence
        self.review = review
    }
}

public struct Conclusion: Codable, Equatable, Sendable {
    public enum Kind: String, Codable, Sendable { case decision, conditional, rejected, proposal, open }
    public var kind: Kind
    public var text: String
    public var evidence: [String]
    /// What a conditional agreement depends on, and the earlier outcome this one replaces (P4.7).
    public var condition: String?
    public var replaces: String?
    public init(kind: Kind, text: String, evidence: [String], condition: String? = nil, replaces: String? = nil) {
        self.kind = kind
        self.text = text
        self.evidence = evidence
        self.condition = condition
        self.replaces = replaces
    }
}

public struct Minutes: Codable, Equatable, Sendable {
    public var provider: String
    public var outputLanguage: String
    public var createdAt: Date
    public var summary: [SummaryPoint]
    public var actionItems: [ActionItem]
    public var conclusions: [Conclusion]

    public init(provider: String, outputLanguage: String, createdAt: Date = Date(),
                summary: [SummaryPoint], actionItems: [ActionItem], conclusions: [Conclusion]) {
        self.provider = provider
        self.outputLanguage = outputLanguage
        self.createdAt = createdAt
        self.summary = summary
        self.actionItems = actionItems
        self.conclusions = conclusions
    }
}

public struct Meeting: Codable, Equatable, Sendable, Identifiable {
    public var id: String
    public var title: String
    public var createdAt: Date
    public var state: MeetingState
    public var chunks: [ChunkInfo]
    public var transcript: Transcript?
    public var minutes: Minutes?
    /// P4.8 parity: when the transcript was made (retention counts from here), whether this meeting keeps its audio
    /// regardless of retention, and when the local audio was deleted. All absent in manifests from older versions.
    public var transcribedAt: Date?
    public var keepAudio: Bool?
    public var audioDeletedAt: Date?

    public var duration: TimeInterval { chunks.reduce(0) { $0 + $1.duration } }

    public init(id: String = UUID().uuidString, title: String, createdAt: Date = Date(),
                state: MeetingState = .recording, chunks: [ChunkInfo] = [],
                transcript: Transcript? = nil, minutes: Minutes? = nil) {
        self.id = id
        self.title = title
        self.createdAt = createdAt
        self.state = state
        self.chunks = chunks
        self.transcript = transcript
        self.minutes = minutes
    }
}
