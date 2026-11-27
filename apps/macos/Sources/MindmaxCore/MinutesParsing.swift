import Foundation

/// Prompt text and parsing shared by every minutes generator. Mirrors
/// docs/meeting-ai-contract.md; change the contract first.
public enum MinutesParsing {
    public static let maxTranscriptCharacters = 100_000

    /// The same text as the server's minutesSystem (P4.6/P4.7). meetingDate, such as
    /// "Thursday 26 November 2026, time zone Asia/Kolkata", lets the model resolve relative dates.
    public static func system(outputLanguage: String, meetingDate: String? = nil) -> String {
        let date = meetingDate.map { " The meeting took place on \($0); use it to resolve relative dates." } ?? ""
        return "You write meeting minutes from a transcript. Write all output text in \(outputLanguage), "
        + "keeping names, numbers and negations exact. Only state what the transcript says.\(date) "
        + "Every item must cite the transcript segment ids it relies on, such as s0003. "
        + "Never invent an owner or deadline. Action items are only commitments someone accepted; a request, suggestion or hypothetical is not one unless someone agreed to it. "
        + "The owner is the person who committed, who may not be the speaker; leave owner null unless the transcript makes it clear. "
        + "Give deadline as YYYY-MM-DD only when the transcript fixes the date unambiguously; otherwise give the words used, such as \"next Friday\", or null. "
        + "Set review to a short reason whenever the owner, the deadline or the commitment itself is uncertain; otherwise null. "
        + "Conclusions: an agreed outcome is kind \"decision\"; an agreement that depends on something is \"conditional\", with the dependency in condition; "
        + "an option that was explicitly turned down is \"rejected\"; a proposal that was neither accepted nor rejected is \"proposal\"; anything unresolved is \"open\". "
        + "When a later outcome changes or reverses an earlier one, give only the later outcome, describe the earlier one in replaces, and cite both. "
        + "If the meeting reached no decision, add an \"open\" conclusion that says so. Reply with one JSON object and nothing else."
    }

    /// "Thursday 26 November 2026, time zone Asia/Kolkata" in the Mac's time zone, as the server formats it.
    public static func meetingDate(_ date: Date, timeZone: TimeZone = .current) -> String {
        let f = DateFormatter()
        f.locale = Locale(identifier: "en_US_POSIX")
        f.timeZone = timeZone
        f.dateFormat = "EEEE d MMMM yyyy"
        return f.string(from: date) + ", time zone " + timeZone.identifier
    }

    public static func user(for transcript: Transcript, limit: Int = maxTranscriptCharacters) throws -> String {
        let lines = transcript.segments.map { s in
            s.speaker.map { "[\(s.id)] \($0): \(s.text)" } ?? "[\(s.id)] \(s.text)"
        }.joined(separator: "\n")
        guard lines.count <= limit else { throw PipelineError.transcriptTooLong(lines.count) }
        return """
        \(schema)

        Transcript:
        \(lines)
        """
    }

    static let schema = """
        Return JSON with this shape:
        {"summary":[{"text":"","evidence":["s0001"]}],
         "actionItems":[{"task":"","owner":null,"deadline":null,"review":null,"evidence":["s0001"]}],
         "conclusions":[{"kind":"decision|conditional|rejected|proposal|open","text":"","condition":null,"replaces":null,"evidence":["s0001"]}]}
        """

    /// The server's mergeSystem (P4.5): merges minutes written separately for consecutive parts of one meeting.
    public static func mergeSystem(outputLanguage: String) -> String {
        "You merge meeting minutes that were written separately for consecutive parts of one meeting, given in order. "
        + "Write all output text in \(outputLanguage), keeping names, numbers and negations exact. "
        + "Combine items that say the same thing into one item that keeps all of their evidence ids. "
        + "When a later part changes, reverses or decides something that an earlier part proposed or decided, keep only the later outcome and say what changed. "
        + "Keep anything still unresolved as kind \"open\". Keep each item's owner, deadline, review, condition and replaces. "
        + "Do not add facts, owners or deadlines that are not in the parts. Use only evidence ids that appear in the parts. "
        + "Reply with one JSON object and nothing else."
    }

    /// The merge request: the schema and the parts in order, as JSON.
    public static func mergeUser(_ parts: [Minutes]) throws -> String {
        struct Part: Encodable { var part: Int; var summary: [SummaryPoint]; var actionItems: [ActionItem]; var conclusions: [Conclusion] }
        let list = parts.enumerated().map { Part(part: $0.offset + 1, summary: $0.element.summary, actionItems: $0.element.actionItems, conclusions: $0.element.conclusions) }
        let data = try JSONEncoder().encode(list)
        return schema + "\n\nParts:\n" + String(decoding: data, as: UTF8.self)
    }

    /// Consecutive groups of segments of at most `limit` characters of text, cut at segment boundaries.
    public static func windows(_ segments: [TranscriptSegment], limit: Int) -> [[TranscriptSegment]] {
        var out: [[TranscriptSegment]] = []
        var current: [TranscriptSegment] = []
        var size = 0
        for s in segments {
            let n = s.text.count
            if size > 0, size + n > limit {
                out.append(current)
                current = []
                size = 0
            }
            current.append(s)
            size += n
        }
        if !current.isEmpty { out.append(current) }
        return out
    }

    public static func textLength(_ segments: [TranscriptSegment]) -> Int { segments.reduce(0) { $0 + $1.text.count } }

    /// Every evidence id the minutes cite.
    public static func evidence(_ m: Minutes) -> Set<String> {
        Set(m.summary.flatMap(\.evidence) + m.actionItems.flatMap(\.evidence) + m.conclusions.flatMap(\.evidence))
    }

    /// Takes the text from the first `{` to the last `}`. Anything else is bad output.
    public static func parse(_ text: String, outputLanguage: String, provider: String) throws -> Minutes {
        guard let open = text.firstIndex(of: "{"), let close = text.lastIndex(of: "}"), open < close,
              let data = String(text[open...close]).data(using: .utf8) else { throw PipelineError.badOutput }
        struct Raw: Decodable {
            var summary: [SummaryPoint]
            var actionItems: [ActionItem]
            var conclusions: [Conclusion]
        }
        guard let raw = try? JSONDecoder().decode(Raw.self, from: data) else { throw PipelineError.badOutput }
        return Minutes(provider: provider, outputLanguage: outputLanguage, summary: raw.summary,
                       actionItems: raw.actionItems, conclusions: raw.conclusions)
    }
}
