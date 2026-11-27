import Foundation
import FoundationModels
import MindmaxCore

enum MinutesError: LocalizedError {
    case modelUnavailable(String)
    var errorDescription: String? {
        switch self {
        case .modelUnavailable(let why): "The on-device language model is unavailable (\(why))."
        }
    }
}

/// Minutes from Apple's on-device SystemLanguageModel only. It never uses the
/// Private Cloud Compute model, so transcript text stays on this Mac.
/// Output is untrusted: Pipeline.validate rejects claims without real evidence.
struct OnDeviceMinutes: TextModel {
    let providerName = "apple-systemlanguagemodel-ondevice"
    /// The on-device model's context is about 4,000 tokens for instructions, prompt and answer together, so
    /// transcripts go in small windows (WindowedMinutes merges them).
    let maxTranscriptCharacters = 6_000

    func complete(system: String, user: String) async throws -> String {
        let model = SystemLanguageModel.default
        guard case .available = model.availability else {
            throw MinutesError.modelUnavailable(String(describing: model.availability))
        }
        // A fresh session per request: windows must not see each other through the session's history.
        let session = LanguageModelSession(model: model, instructions: system)
        return try await session.respond(to: user, options: GenerationOptions(temperature: 0)).content
    }
}
