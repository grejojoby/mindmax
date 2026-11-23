import Foundation

/// Prompt text and parsing shared by every minutes generator. Mirrors
/// docs/meeting-ai-contract.md; change the contract first.
public enum MinutesParsing {
    public static let maxTranscriptCharacters = 100_000

    public static func system(outputLanguage: String) -> String {
        "You write meeting minutes from a transcript. Write all output text in \(outputLanguage), "
        + "keeping names, numbers and negations exact. Only state what the transcript says. "
        + "Never invent an owner or deadline: leave them null unless a speaker names them. "
        + "Every item must cite the transcript segment ids it relies on, such as s0003. "
        + "A proposal that was not accepted is kind \"proposal\", an agreed outcome is \"decision\", "
        + "and anything unresolved is \"open\". Reply with one JSON object and nothing else."
    }

    public static func user(for transcript: Transcript) throws -> String {
        let lines = transcript.segments.map { "[\($0.id)] \($0.text)" }.joined(separator: "\n")
        guard lines.count <= maxTranscriptCharacters else { throw PipelineError.transcriptTooLong(lines.count) }
        return """
        Return JSON with this shape:
        {"summary":[{"text":"","evidence":["s0001"]}],
         "actionItems":[{"task":"","owner":null,"deadline":null,"evidence":["s0001"]}],
         "conclusions":[{"kind":"decision|proposal|open","text":"","evidence":["s0001"]}]}

        Transcript:
        \(lines)
        """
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
