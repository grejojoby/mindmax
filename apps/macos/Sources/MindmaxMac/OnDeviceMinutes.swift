import Foundation
import FoundationModels
import MindmaxCore

enum MinutesError: LocalizedError {
    case modelUnavailable(String)
    case badOutput
    var errorDescription: String? {
        switch self {
        case .modelUnavailable(let why): "The on-device language model is unavailable (\(why))."
        case .badOutput: "The model did not return usable minutes. Your transcript is unchanged; try again."
        }
    }
}

/// Minutes from Apple's on-device SystemLanguageModel only. It never uses the
/// Private Cloud Compute model, so transcript text stays on this Mac.
/// Output is untrusted: Pipeline.validate rejects claims without real evidence.
struct OnDeviceMinutes: MinutesGenerator {
    let providerName = "apple-systemlanguagemodel-ondevice"

    func generate(from transcript: MindmaxCore.Transcript, outputLanguage: String) async throws -> Minutes {
        let model = SystemLanguageModel.default
        guard case .available = model.availability else {
            throw MinutesError.modelUnavailable(String(describing: model.availability))
        }
        let lines = transcript.segments.map { "[\($0.id)] \($0.text)" }.joined(separator: "\n")
        let instructions = """
        You write meeting minutes from a transcript. Write all output text in \(outputLanguage), \
        keeping names, numbers and negations exact. Only state what the transcript says. \
        Never invent an owner or deadline: leave them null unless a speaker names them. \
        Every item must cite the transcript segment ids it relies on, such as s0003. \
        A proposal that was not accepted is kind "proposal", an agreed outcome is "decision", \
        and anything unresolved is "open". Reply with one JSON object and nothing else.
        """
        let prompt = """
        Return JSON with this shape:
        {"summary":[{"text":"","evidence":["s0001"]}],
         "actionItems":[{"task":"","owner":null,"deadline":null,"evidence":["s0001"]}],
         "conclusions":[{"kind":"decision|proposal|open","text":"","evidence":["s0001"]}]}

        Transcript:
        \(lines)
        """
        let session = LanguageModelSession(model: model, instructions: instructions)
        let response = try await session.respond(to: prompt, options: GenerationOptions(temperature: 0))
        return try Self.parse(response.content, outputLanguage: outputLanguage, provider: providerName)
    }

    static func parse(_ text: String, outputLanguage: String, provider: String) throws -> Minutes {
        guard let open = text.firstIndex(of: "{"), let close = text.lastIndex(of: "}"), open < close,
              let data = String(text[open...close]).data(using: .utf8) else { throw MinutesError.badOutput }
        struct Raw: Decodable {
            var summary: [SummaryPoint]
            var actionItems: [ActionItem]
            var conclusions: [Conclusion]
        }
        guard let raw = try? JSONDecoder().decode(Raw.self, from: data) else { throw MinutesError.badOutput }
        return Minutes(provider: provider, outputLanguage: outputLanguage, summary: raw.summary,
                       actionItems: raw.actionItems, conclusions: raw.conclusions)
    }
}
