import Foundation

public struct FastRouterConfig: Codable, Equatable, Sendable {
    public var baseURL: String
    public var transcriptionModel: String
    public var summaryModel: String
    /// ISO-639-1 code, or nil for automatic detection by the provider.
    public var language: String?

    public init(baseURL: String = "https://api.fastrouter.ai/api/v1",
                transcriptionModel: String = "openai/gpt-transcribe",
                summaryModel: String = "openai/gpt-5.1", language: String? = nil) {
        self.baseURL = baseURL
        self.transcriptionModel = transcriptionModel
        self.summaryModel = summaryModel
        self.language = language
    }
}

public extension FastRouterConfig {
    /// OpenAI's gpt-transcribe family takes a `languages[]` list instead of `language`, and needs no response_format.
    static func usesLanguagesList(_ model: String) -> Bool {
        let name = model.split(separator: "/").last.map(String.init) ?? model
        return name == "gpt-transcribe" || name.hasPrefix("gpt-transcribe-")
    }
    /// Sarvam speech models served by FastRouter (sarvam/saaras:v3): BCP-47 `language_code`, no response_format, text
    /// only. Same rule as the server's IsSarvamModel.
    static func isSarvam(_ model: String) -> Bool { model.lowercased().hasPrefix("sarvam/") }
    /// Slices for Sarvam models stay under Sarvam's ~30 s per-request limit (server: SarvamSliceSecs).
    static let sarvamSliceSeconds: TimeInterval = 25
    /// Announced shutdown date (YYYY-MM-DD) of a transcription model, or nil. Source: OpenAI deprecations, notice
    /// 26 August 2026 (read 26 November 2026). Same list as the server's RetirementDate.
    static func retirementDate(_ model: String) -> String? {
        let name = model.split(separator: "/").last.map(String.init) ?? model
        let retiring = ["whisper-1", "gpt-4o-transcribe", "gpt-4o-transcribe-diarize", "gpt-4o-mini-transcribe"]
        return retiring.contains(name) || name.hasPrefix("gpt-4o-mini-transcribe-") ? "2027-02-26" : nil
    }
}

public enum FastRouterError: LocalizedError, Equatable {
    case missingKey
    case invalidBaseURL
    case invalidModel
    case http(Int, String)
    case badResponse

    public var errorDescription: String? {
        switch self {
        case .missingKey: "No FastRouter API key is saved."
        case .invalidBaseURL: "The FastRouter base URL must be an https URL."
        case .invalidModel: "Choose an explicit model ID; automatic routing is not allowed."
        case .http(let code, let msg): "FastRouter returned HTTP \(code)\(msg.isEmpty ? "" : ": \(msg)")."
        case .badResponse: "FastRouter returned a response this app could not read."
        }
    }
}

/// Minimal FastRouter client. The key is only ever placed in the Authorization
/// header; it is never logged and never appears in error text.
public struct FastRouterClient: Sendable {
    public let config: FastRouterConfig
    private let apiKey: String
    private let session: URLSession
    private let retryDelay: TimeInterval

    public init(config: FastRouterConfig, apiKey: String, session: URLSession = .shared, retryDelay: TimeInterval = 1) {
        self.config = config
        self.apiKey = apiKey
        self.session = session
        self.retryDelay = retryDelay
    }

    public func validate(model: String) throws -> URL {
        guard !apiKey.isEmpty else { throw FastRouterError.missingKey }
        let trimmed = model.trimmingCharacters(in: .whitespaces)
        guard !trimmed.isEmpty, !trimmed.lowercased().hasPrefix("fastrouter/auto") else { throw FastRouterError.invalidModel }
        guard let url = URL(string: config.baseURL), url.scheme == "https", url.host != nil else {
            throw FastRouterError.invalidBaseURL
        }
        return url
    }

    /// Uploads one audio slice and returns the plain transcript text.
    public func transcribe(audio file: URL) async throws -> String {
        let base = try validate(model: config.transcriptionModel)
        var form = MultipartForm()
        form.field("model", config.transcriptionModel)
        let list = FastRouterConfig.usesLanguagesList(config.transcriptionModel)
        let sarvam = FastRouterConfig.isSarvam(config.transcriptionModel)
        if !list && !sarvam { form.field("response_format", "json") }
        if let language = config.language, !language.isEmpty, language != "auto" {
            if sarvam { form.field("language_code", language.contains("-") ? language : language + "-IN") }
            else { form.field(list ? "languages[]" : "language", language) }
        }
        form.file("file", filename: file.lastPathComponent, mime: "audio/mp4", data: try Data(contentsOf: file))
        var request = URLRequest(url: base.appendingPathComponent("audio/transcriptions"))
        request.httpMethod = "POST"
        request.timeoutInterval = 180
        form.finish()
        request.setValue(form.contentType, forHTTPHeaderField: "Content-Type")
        request.httpBody = form.body
        struct Reply: Decodable { var text: String }
        return try await send(request, as: Reply.self).text
    }

    /// One chat completion with a system and a user message; returns the reply text.
    public func complete(system: String, user: String) async throws -> String {
        let base = try validate(model: config.summaryModel)
        struct Message: Encodable { var role: String; var content: String }
        struct Body: Encodable { var model: String; var temperature: Double; var messages: [Message] }
        var request = URLRequest(url: base.appendingPathComponent("chat/completions"))
        request.httpMethod = "POST"
        request.timeoutInterval = 300
        request.setValue("application/json", forHTTPHeaderField: "Content-Type")
        request.httpBody = try JSONEncoder().encode(Body(model: config.summaryModel, temperature: 0,
            messages: [Message(role: "system", content: system), Message(role: "user", content: user)]))
        struct Reply: Decodable {
            struct Choice: Decodable { struct Msg: Decodable { var content: String? }; var message: Msg }
            var choices: [Choice]
        }
        guard let content = try await send(request, as: Reply.self).choices.first?.message.content else {
            throw FastRouterError.badResponse
        }
        return content
    }

    private func send<T: Decodable>(_ request: URLRequest, as type: T.Type) async throws -> T {
        var request = request
        request.setValue("Bearer \(apiKey)", forHTTPHeaderField: "Authorization")
        var lastError: Error = FastRouterError.badResponse
        for attempt in 0...2 {
            if attempt > 0, retryDelay > 0 { try await Task.sleep(for: .seconds(retryDelay * Double(attempt))) }
            do {
                let (data, response) = try await session.data(for: request)
                guard let http = response as? HTTPURLResponse else { throw FastRouterError.badResponse }
                if (200..<300).contains(http.statusCode) {
                    guard let value = try? JSONDecoder().decode(T.self, from: data) else { throw FastRouterError.badResponse }
                    return value
                }
                let error = FastRouterError.http(http.statusCode, Self.message(from: data))
                // Client errors (bad key, bad model) will not improve on retry.
                if http.statusCode != 429, (400..<500).contains(http.statusCode) { throw error }
                lastError = error
            } catch let error as FastRouterError {
                if case .http(let code, _) = error, code == 429 || code >= 500 { lastError = error; continue }
                throw error
            } catch is CancellationError {
                throw CancellationError()
            } catch {
                lastError = error
            }
        }
        throw lastError
    }

    private static func message(from data: Data) -> String {
        struct Wrapper: Decodable {
            struct Err: Decodable { var message: String? }
            var error: Err?
            var message: String?
        }
        let text = (try? JSONDecoder().decode(Wrapper.self, from: data)).flatMap { $0.error?.message ?? $0.message } ?? ""
        return String(text.prefix(300))
    }
}

struct MultipartForm {
    private let boundary = "mindmax-" + UUID().uuidString
    private(set) var body = Data()
    var contentType: String { "multipart/form-data; boundary=\(boundary)" }

    mutating func field(_ name: String, _ value: String) {
        append("--\(boundary)\r\nContent-Disposition: form-data; name=\"\(name)\"\r\n\r\n\(value)\r\n")
    }

    mutating func file(_ name: String, filename: String, mime: String, data: Data) {
        append("--\(boundary)\r\nContent-Disposition: form-data; name=\"\(name)\"; filename=\"\(filename)\"\r\nContent-Type: \(mime)\r\n\r\n")
        body.append(data)
        append("\r\n")
    }

    mutating func finish() { append("--\(boundary)--\r\n") }

    private mutating func append(_ s: String) { body.append(Data(s.utf8)) }
}
