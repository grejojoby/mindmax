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
struct OnDeviceMinutes: MinutesGenerator {
    let providerName = "apple-systemlanguagemodel-ondevice"

    func generate(from transcript: MindmaxCore.Transcript, outputLanguage: String, meetingDate: String?) async throws -> Minutes {
        let model = SystemLanguageModel.default
        guard case .available = model.availability else {
            throw MinutesError.modelUnavailable(String(describing: model.availability))
        }
        let session = LanguageModelSession(model: model, instructions: MinutesParsing.system(outputLanguage: outputLanguage, meetingDate: meetingDate))
        let response = try await session.respond(to: try MinutesParsing.user(for: transcript), options: GenerationOptions(temperature: 0))
        return try MinutesParsing.parse(response.content, outputLanguage: outputLanguage, provider: providerName)
    }
}
