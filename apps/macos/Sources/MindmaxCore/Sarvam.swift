import AVFAudio
import Foundation

/// Sarvam batch speech-to-text from the Mac (P4.3 parity): speaker-labelled segments with exact times. Mirrors
/// internal/meetings/sarvam.go. Sends the meeting's audio off this Mac, so callers need the user's consent.
public struct SarvamConfig: Codable, Equatable, Sendable {
    public var baseURL = "https://api.sarvam.ai"
    public var model = "saaras:v4"
    /// transcribe, codemix, translit or verbatim.
    public var mode = "transcribe"
    /// nil asks Sarvam to detect the language; otherwise an ISO 639-1 code such as "hi".
    public var language: String?
    public init() {}

    public static let modes = ["transcribe", "codemix", "translit", "verbatim"]
    var languageCode: String { language.map { $0 + "-IN" } ?? "unknown" }
}

public enum SarvamError: Error, Equatable, LocalizedError {
    case missingKey
    case rejectedKey
    case rateLimited
    case http(step: String, status: Int)
    case badReply(String)
    case failed
    case timedOut
    case noSpeech

    public var errorDescription: String? {
        switch self {
        case .missingKey: "Add a Sarvam API key in the Mac app's settings."
        case .rejectedKey: "Sarvam rejected the API key. Check it in the Mac app's settings. The audio is kept."
        case .rateLimited: "Sarvam is limiting requests right now. Try again later. The audio is kept."
        case .http(let step, let status): "Sarvam rejected the transcription request (\(step), HTTP \(status)). The audio is kept."
        case .badReply(let what): "Sarvam returned \(what) Mindmax could not use. The audio is kept; try again."
        case .failed: "Sarvam could not transcribe this recording. The audio is kept; try again or use another engine."
        case .timedOut: "Sarvam did not finish within 3 hours. The audio is kept; try again."
        case .noSpeech: "No speech was recognized. The audio is kept."
        }
    }
}

/// The HTTP calls Sarvam needs; URLSession in the app, a script in tests.
public protocol SarvamTransport: Sendable {
    func send(_ request: URLRequest) async throws -> (Data, Int)
    func upload(_ request: URLRequest, file: URL) async throws -> Int
}

public struct URLSessionSarvamTransport: SarvamTransport {
    public init() {}
    public func send(_ request: URLRequest) async throws -> (Data, Int) {
        let (data, response) = try await URLSession.shared.data(for: request)
        return (data, (response as? HTTPURLResponse)?.statusCode ?? 0)
    }
    public func upload(_ request: URLRequest, file: URL) async throws -> Int {
        let (_, response) = try await URLSession.shared.upload(for: request, fromFile: file)
        return (response as? HTTPURLResponse)?.statusCode ?? 0
    }
}

public struct SarvamTranscriber: Transcriber {
    public let config: SarvamConfig
    let apiKey: String
    let workDirectory: URL
    let transport: any SarvamTransport
    var pollEvery: Duration
    var maxWait: TimeInterval

    public var providerName: String { "sarvam:\(config.model):\(config.mode)" }
    public var timing: TranscriptTiming { .exact }

    public init(config: SarvamConfig, apiKey: String, workDirectory: URL, transport: any SarvamTransport = URLSessionSarvamTransport(),
                pollEvery: Duration = .seconds(5), maxWait: TimeInterval = 3 * 3600) {
        self.config = config
        self.apiKey = apiKey
        self.workDirectory = workDirectory
        self.transport = transport
        self.pollEvery = pollEvery
        self.maxWait = maxWait
    }

    public func transcribe(chunks: [URL], locale: Locale) async throws -> [TranscriptSegment] {
        try FileManager.default.createDirectory(at: workDirectory, withIntermediateDirectories: true)
        let audio = workDirectory.appendingPathComponent("sarvam-\(UUID().uuidString).m4a")
        defer { try? FileManager.default.removeItem(at: audio) }
        let duration = try AudioSlicer.encodeWhole(chunks: chunks, to: audio)
        return try await run(audio: audio, duration: duration)
    }

    /// The batch job for an encoded recording: create, upload, start, poll, download.
    func run(audio: URL, duration: TimeInterval) async throws -> [TranscriptSegment] {
        struct Job: Decodable { var job_id: String }
        let params: [String: Any] = ["model": config.model, "mode": config.mode, "language_code": config.languageCode, "with_diarization": true]
        let job: Job = try await call("POST", "/speech-to-text/job/v1", ["job_parameters": params], step: "create job")
        guard !job.job_id.isEmpty, job.job_id.count <= 200, job.job_id.rangeOfCharacter(from: CharacterSet(charactersIn: "/?#% ")) == nil else {
            throw SarvamError.badReply("no usable job")
        }
        let name = "meeting.m4a"
        struct FileURL: Decodable { var file_url: String }
        struct Upload: Decodable { var upload_urls: [String: FileURL] }
        let up: Upload = try await call("POST", "/speech-to-text/job/v1/upload-files", ["job_id": job.job_id, "files": [name]], step: "upload")
        guard let target = up.upload_urls[name].flatMap({ Self.presigned($0.file_url) }) else { throw SarvamError.badReply("an unusable storage address") }
        var put = URLRequest(url: target)
        put.httpMethod = "PUT"
        put.setValue("BlockBlob", forHTTPHeaderField: "x-ms-blob-type")
        put.setValue("audio/mp4", forHTTPHeaderField: "Content-Type")
        let uploaded = try await transport.upload(put, file: audio)
        guard (200...299).contains(uploaded) else { throw SarvamError.http(step: "upload", status: uploaded) }
        let jobPath = "/speech-to-text/job/v1/" + (job.job_id.addingPercentEncoding(withAllowedCharacters: .urlPathAllowed) ?? job.job_id)
        let _: Empty = try await call("POST", jobPath + "/start", [String: Any](), step: "start")

        struct Output: Decodable { var file_name: String? }
        struct Detail: Decodable { var outputs: [Output]? }
        struct Status: Decodable { var job_state: String; var job_details: [Detail]? }
        let deadline = Date().addingTimeInterval(maxWait)
        var status: Status
        while true {
            try Task.checkCancellation()
            status = try await call("GET", jobPath + "/status", nil, step: "status")
            if status.job_state == "Completed" || status.job_state == "PartiallyCompleted" { break }
            if status.job_state == "Failed" { throw SarvamError.failed }
            if Date() > deadline { throw SarvamError.timedOut }
            try await Task.sleep(for: pollEvery)
        }
        guard let output = status.job_details?.lazy.compactMap({ $0.outputs?.lazy.compactMap(\.file_name).first }).first, !output.isEmpty else {
            throw SarvamError.badReply("no transcript")
        }
        struct Download: Decodable { var download_urls: [String: FileURL] }
        let down: Download = try await call("POST", "/speech-to-text/job/v1/download-files", ["job_id": job.job_id, "files": [output]], step: "download")
        guard let source = down.download_urls[output].flatMap({ Self.presigned($0.file_url) }) else { throw SarvamError.badReply("an unusable storage address") }
        let (data, code) = try await transport.send(URLRequest(url: source))
        guard code == 200 else { throw SarvamError.http(step: "download", status: code) }
        let segments = try Self.segments(from: data, duration: duration)
        guard !segments.isEmpty else { throw SarvamError.noSpeech }
        return segments
    }

    private struct Empty: Decodable {}

    /// One authenticated API call. The key goes only into the api-subscription-key header, never to storage URLs.
    private func call<T: Decodable>(_ method: String, _ path: String, _ body: Any?, step: String) async throws -> T {
        guard let url = URL(string: config.baseURL + path) else { throw SarvamError.badReply("an address") }
        var request = URLRequest(url: url)
        request.httpMethod = method
        request.setValue(apiKey, forHTTPHeaderField: "api-subscription-key")
        request.setValue("application/json", forHTTPHeaderField: "Accept")
        if let body {
            request.setValue("application/json", forHTTPHeaderField: "Content-Type")
            request.httpBody = try JSONSerialization.data(withJSONObject: body)
        }
        let (data, code) = try await transport.send(request)
        switch code {
        case 200...299: break
        case 401, 403: throw SarvamError.rejectedKey
        case 429: throw SarvamError.rateLimited
        default: throw SarvamError.http(step: step, status: code)
        }
        if T.self == Empty.self { return Empty() as! T }
        guard let out = try? JSONDecoder().decode(T.self, from: data) else { throw SarvamError.badReply("a response") }
        return out
    }

    /// A storage URL from Sarvam: https (http only for loopback), with no credentials in it.
    static func presigned(_ raw: String) -> URL? {
        guard let url = URL(string: raw), let host = url.host, !host.isEmpty, url.user == nil, url.password == nil else { return nil }
        if url.scheme == "https" { return url }
        if url.scheme == "http", ["127.0.0.1", "localhost", "::1"].contains(host) { return url }
        return nil
    }

    /// Turns Sarvam's result into segments: one per speaker turn ("Speaker 1", "Speaker 2"… in order of first
    /// appearance), otherwise one per timestamped chunk, otherwise one for the whole text. Times are clamped to the
    /// recording and kept in order.
    static func segments(from data: Data, duration: TimeInterval) throws -> [TranscriptSegment] {
        guard let root = try? JSONSerialization.jsonObject(with: data) as? [String: Any] else { throw SarvamError.badReply("a transcript") }
        var out: [TranscriptSegment] = []
        func clamp(_ v: Double) -> Double { v.isNaN || v < 0 ? 0 : (duration > 0 ? min(v, duration) : v) }
        func add(_ start: Double, _ end: Double, _ text: String, _ speaker: String?) {
            let t = text.trimmingCharacters(in: .whitespacesAndNewlines)
            guard !t.isEmpty else { return }
            var s = clamp(start), e = clamp(end)
            if let last = out.last, s < last.start { s = last.start }
            if e < s { e = s }
            out.append(TranscriptSegment(id: "", start: (s * 1000).rounded() / 1000, end: (e * 1000).rounded() / 1000, text: String(t.prefix(2000)), speaker: speaker))
        }
        if let diarized = root["diarized_transcript"] as? [String: Any], let entries = diarized["entries"] as? [[String: Any]], !entries.isEmpty {
            var labels: [String: String] = [:]
            for e in entries {
                let id = "\(e["speaker_id"] ?? "")"
                let label = labels[id] ?? "Speaker \(labels.count + 1)"
                labels[id] = label
                add(e["start_time_seconds"] as? Double ?? 0, e["end_time_seconds"] as? Double ?? 0, e["transcript"] as? String ?? "", label)
            }
            return out
        }
        if let ts = root["timestamps"] as? [String: Any] {
            let chunks = (ts["chunks"] as? [String]) ?? (ts["words"] as? [String]) ?? []
            let starts = ts["start_time_seconds"] as? [Double] ?? [], ends = ts["end_time_seconds"] as? [Double] ?? []
            if !chunks.isEmpty, chunks.count == starts.count, chunks.count == ends.count {
                for i in chunks.indices { add(starts[i], ends[i], chunks[i], nil) }
                return out
            }
        }
        if let text = root["transcript"] as? String { add(0, duration, text, nil) }
        return out
    }
}
