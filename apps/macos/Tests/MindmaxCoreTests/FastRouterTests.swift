import AVFAudio
import XCTest
@testable import MindmaxCore

final class StubProtocol: URLProtocol {
    nonisolated(unsafe) static var handler: ((URLRequest, Data) -> (Int, Data))?
    nonisolated(unsafe) static var requests: [(URLRequest, Data)] = []
    override class func canInit(with request: URLRequest) -> Bool { true }
    override class func canonicalRequest(for request: URLRequest) -> URLRequest { request }
    override func startLoading() {
        var body = request.httpBody ?? Data()
        if body.isEmpty, let stream = request.httpBodyStream {
            stream.open(); defer { stream.close() }
            var buf = [UInt8](repeating: 0, count: 65_536)
            while stream.hasBytesAvailable { let n = stream.read(&buf, maxLength: buf.count); if n <= 0 { break }; body.append(buf, count: n) }
        }
        Self.requests.append((request, body))
        let (status, data) = Self.handler?(request, body) ?? (500, Data())
        let response = HTTPURLResponse(url: request.url!, statusCode: status, httpVersion: nil, headerFields: nil)!
        client?.urlProtocol(self, didReceive: response, cacheStoragePolicy: .notAllowed)
        client?.urlProtocol(self, didLoad: data)
        client?.urlProtocolDidFinishLoading(self)
    }
    override func stopLoading() {}
}

private let secret = "sk-test-SECRET-123"

private func client(_ config: FastRouterConfig = .init(), key: String = secret) -> FastRouterClient {
    let cfg = URLSessionConfiguration.ephemeral
    cfg.protocolClasses = [StubProtocol.self]
    StubProtocol.requests = []
    return FastRouterClient(config: config, apiKey: key, session: URLSession(configuration: cfg), retryDelay: 0)
}

private func tempFile(_ name: String, _ bytes: String = "audio") throws -> URL {
    let url = FileManager.default.temporaryDirectory.appendingPathComponent("\(UUID().uuidString)-\(name)")
    try Data(bytes.utf8).write(to: url)
    return url
}

final class FastRouterClientTests: XCTestCase {
    func testTranscribeRequestShapeAutoLanguage() async throws {
        StubProtocol.handler = { _, _ in (200, Data(#"{"text":"Hello there."}"#.utf8)) }
        let c = client()
        let text = try await c.transcribe(audio: try tempFile("a.m4a"))
        XCTAssertEqual(text, "Hello there.")
        let (req, body) = StubProtocol.requests[0]
        XCTAssertEqual(req.url?.absoluteString, "https://api.fastrouter.ai/api/v1/audio/transcriptions")
        XCTAssertEqual(req.value(forHTTPHeaderField: "Authorization"), "Bearer \(secret)")
        XCTAssertTrue(req.value(forHTTPHeaderField: "Content-Type")!.hasPrefix("multipart/form-data; boundary="))
        let s = String(decoding: body, as: UTF8.self)
        XCTAssertTrue(s.contains("name=\"model\"\r\n\r\nopenai/gpt-transcribe"))
        XCTAssertFalse(s.contains("name=\"response_format\""), "gpt-transcribe needs no response_format")
        XCTAssertFalse(s.contains("name=\"language"), "auto detection omits the language")
        XCTAssertTrue(s.contains("filename=\"") && s.hasSuffix("--\r\n"))
    }

    func testTranscribeSendsExplicitLanguage() async throws {
        StubProtocol.handler = { _, _ in (200, Data(#"{"text":"x"}"#.utf8)) }
        _ = try await client(.init(language: "hi")).transcribe(audio: try tempFile("a.m4a"))
        let s = String(decoding: StubProtocol.requests[0].1, as: UTF8.self)
        XCTAssertTrue(s.contains("name=\"languages[]\"\r\n\r\nhi"), "gpt-transcribe takes a languages list")
        XCTAssertFalse(s.contains("name=\"language\"\r\n"))
    }

    func testOlderModelKeepsLanguageAndJSONFormat() async throws {
        StubProtocol.handler = { _, _ in (200, Data(#"{"text":"x"}"#.utf8)) }
        _ = try await client(.init(transcriptionModel: "openai/gpt-4o-transcribe", language: "hi")).transcribe(audio: try tempFile("a.m4a"))
        let s = String(decoding: StubProtocol.requests[0].1, as: UTF8.self)
        XCTAssertTrue(s.contains("name=\"language\"\r\n\r\nhi") && s.contains("name=\"response_format\"\r\n\r\njson"))
        XCTAssertEqual(FastRouterConfig.retirementDate("openai/gpt-4o-transcribe"), "2027-02-26")
        XCTAssertNil(FastRouterConfig.retirementDate("openai/gpt-transcribe"))
    }

    func testClientErrorIsNotRetriedAndNeverLeaksKey() async throws {
        StubProtocol.handler = { _, _ in (401, Data(#"{"error":{"message":"bad key"}}"#.utf8)) }
        do { _ = try await client().transcribe(audio: try tempFile("a.m4a")); XCTFail() }
        catch {
            XCTAssertEqual(error as? FastRouterError, .http(401, "bad key"))
            XCTAssertFalse(String(describing: error).contains(secret))
            XCTAssertFalse(error.localizedDescription.contains(secret))
        }
        XCTAssertEqual(StubProtocol.requests.count, 1)
    }

    func testServerErrorRetriesThenSucceeds() async throws {
        var n = 0
        StubProtocol.handler = { _, _ in n += 1; return n < 3 ? (503, Data()) : (200, Data(#"{"text":"ok"}"#.utf8)) }
        let text = try await client().transcribe(audio: try tempFile("a.m4a"))
        XCTAssertEqual(text, "ok")
        XCTAssertEqual(StubProtocol.requests.count, 3)
    }

    func testPersistentServerErrorFailsAfterThreeAttempts() async throws {
        StubProtocol.handler = { _, _ in (500, Data()) }
        do { _ = try await client().transcribe(audio: try tempFile("a.m4a")); XCTFail() }
        catch { XCTAssertEqual(error as? FastRouterError, .http(500, "")) }
        XCTAssertEqual(StubProtocol.requests.count, 3)
    }

    func testChatCompletionRequestAndReply() async throws {
        StubProtocol.handler = { _, _ in (200, Data(#"{"choices":[{"message":{"content":"{\"a\":1}"}}]}"#.utf8)) }
        let reply = try await client(.init(summaryModel: "openai/gpt-5.1")).complete(system: "sys", user: "usr")
        XCTAssertEqual(reply, "{\"a\":1}")
        let (req, body) = StubProtocol.requests[0]
        XCTAssertEqual(req.url?.path, "/api/v1/chat/completions")
        let json = try JSONSerialization.jsonObject(with: body) as! [String: Any]
        XCTAssertEqual(json["model"] as? String, "openai/gpt-5.1")
        XCTAssertEqual(json["temperature"] as? Double, 0)
        XCTAssertEqual((json["messages"] as! [[String: String]]).map { $0["role"]! }, ["system", "user"])
    }

    func testValidationRejectsBadConfig() throws {
        XCTAssertThrowsError(try client(key: "").validate(model: "m")) { XCTAssertEqual($0 as? FastRouterError, .missingKey) }
        XCTAssertThrowsError(try client().validate(model: "fastrouter/auto")) { XCTAssertEqual($0 as? FastRouterError, .invalidModel) }
        XCTAssertThrowsError(try client().validate(model: " ")) { XCTAssertEqual($0 as? FastRouterError, .invalidModel) }
        XCTAssertThrowsError(try client(.init(baseURL: "http://example.com")).validate(model: "m")) { XCTAssertEqual($0 as? FastRouterError, .invalidBaseURL) }
    }
}

final class TextAndAudioTests: XCTestCase {
    func testSentenceTimingEnglishAndHindiStayInsideSlice() {
        let segs = SentenceTiming.segments(text: "Ship it Friday. मैं कल भेजूंगा। Okay?", start: 100, end: 160, language: nil)
        XCTAssertEqual(segs.count, 3)
        XCTAssertEqual(segs.first?.start, 100)
        XCTAssertEqual(segs.last!.end, 160, accuracy: 0.001)
        for (a, b) in zip(segs, segs.dropFirst()) { XCTAssertEqual(a.end, b.start, accuracy: 0.001) }
        XCTAssertTrue(SentenceTiming.segments(text: "  ", start: 0, end: 1, language: nil).isEmpty)
    }

    func testMinutesContractMatchesServerAndCarriesNewFields() throws {
        let sys = MinutesParsing.system(outputLanguage: "English", meetingDate: "Friday 27 November 2026, time zone Asia/Kolkata")
        XCTAssertTrue(sys.contains("The meeting took place on Friday 27 November 2026, time zone Asia/Kolkata; use it to resolve relative dates."))
        XCTAssertTrue(sys.contains("Never invent an owner or deadline.") && sys.contains("\"conditional\"") && sys.contains("Set review to a short reason"))
        XCTAssertFalse(MinutesParsing.system(outputLanguage: "English").contains("took place"))
        let kolkata = TimeZone(identifier: "Asia/Kolkata")!
        XCTAssertEqual(MinutesParsing.meetingDate(Date(timeIntervalSince1970: 1_795_723_200), timeZone: kolkata), "Friday 27 November 2026, time zone Asia/Kolkata")
        let m = try MinutesParsing.parse(#"{"summary":[],"actionItems":[{"task":"Quote","owner":null,"deadline":"next Friday","review":"relative date","evidence":["s0001"]}],"conclusions":[{"kind":"conditional","text":"Launch","condition":"security review","evidence":["s0001"]},{"kind":"rejected","text":"Agency","evidence":["s0001"]}]}"#, outputLanguage: "English", provider: "x")
        XCTAssertEqual(m.actionItems[0].review, "relative date")
        XCTAssertEqual(m.conclusions[0].kind, .conditional)
        XCTAssertEqual(m.conclusions[0].condition, "security review")
        let t = Transcript(provider: "p", locale: "en", segments: [TranscriptSegment(id: "s0001", start: 0, end: 1, text: "x")])
        XCTAssertNoThrow(try Pipeline.validate(m, against: t))
        var bad = m
        bad.conclusions[0].condition = nil
        XCTAssertThrowsError(try Pipeline.validate(bad, against: t))
    }

    func testMinutesParsingToleratesProseAndRejectsGarbage() throws {
        let ok = "Here you go:\n{\"summary\":[{\"text\":\"a\",\"evidence\":[\"s0001\"]}],\"actionItems\":[],\"conclusions\":[{\"kind\":\"open\",\"text\":\"b\",\"evidence\":[\"s0001\"]}]}\nThanks"
        let m = try MinutesParsing.parse(ok, outputLanguage: "English", provider: "p")
        XCTAssertEqual(m.conclusions.first?.kind, .open)
        XCTAssertThrowsError(try MinutesParsing.parse("no json", outputLanguage: "English", provider: "p")) { XCTAssertEqual($0 as? PipelineError, .badOutput) }
        XCTAssertThrowsError(try MinutesParsing.parse("{\"summary\":3}", outputLanguage: "English", provider: "p"))
    }

    func testTranscriptTooLongIsRejected() {
        let big = Transcript(provider: "p", locale: "en", segments: [TranscriptSegment(id: "s0001", start: 0, end: 1, text: String(repeating: "a", count: 100_001))])
        XCTAssertThrowsError(try MinutesParsing.user(for: big)) { if case .transcriptTooLong = $0 as! PipelineError {} else { XCTFail() } }
    }

    private func signal(seconds: Double, rate: Double, silenceAt: Double) -> [Float] {
        (0..<Int(seconds * rate)).map { i in
            let t = Double(i) / rate
            return abs(t - silenceAt) < 0.1 ? 0 : sinf(Float(i) * 0.05) * 0.5
        }
    }

    func testQuietCutPicksTheSilentGap() {
        let rate = 16_000.0
        let samples = signal(seconds: 12, rate: rate, silenceAt: 9.0)
        let cut = Double(AudioSlicer.quietCut(samples, rate: rate, target: 10, search: 3)) / rate
        XCTAssertEqual(cut, 9.0, accuracy: 0.1)
    }

    func testSlicerCutsAtGapAndWritesReadableAAC() throws {
        let rate = 16_000.0
        let dir = FileManager.default.temporaryDirectory.appendingPathComponent("slicer-\(UUID().uuidString)")
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        let samples = signal(seconds: 14, rate: rate, silenceAt: 9.0)
        let format = AVAudioFormat(commonFormat: .pcmFormatFloat32, sampleRate: rate, channels: 1, interleaved: false)!
        var chunkURLs: [URL] = []
        for (i, range) in [(0..<7 * 16_000), (7 * 16_000..<samples.count)].enumerated() { // chunk edge at 7 s
            let buf = AVAudioPCMBuffer(pcmFormat: format, frameCapacity: AVAudioFrameCount(range.count))!
            buf.frameLength = AVAudioFrameCount(range.count)
            for (j, k) in range.enumerated() { buf.floatChannelData![0][j] = samples[k] }
            let w = ChunkWriter(directory: dir, chunkSeconds: 60, firstIndex: i + 1) { _ in }
            try w.append(buf); w.finish()
            chunkURLs.append(dir.appendingPathComponent(String(format: "chunk-%04d.caf", i + 1)))
        }
        let slices = try AudioSlicer.slices(chunks: chunkURLs, into: dir.appendingPathComponent("out"), target: 10, search: 3)
        XCTAssertEqual(slices.count, 2)
        XCTAssertEqual(slices[0].end, 9.0, accuracy: 0.1)
        XCTAssertEqual(slices[1].start, slices[0].end, accuracy: 0.001)
        XCTAssertEqual(slices[1].end, 14.0, accuracy: 0.05)
        let file = try AVAudioFile(forReading: slices[0].url)
        XCTAssertEqual(Double(file.length) / file.processingFormat.sampleRate, 9.0, accuracy: 0.3)
    }

    func testFastRouterTranscriberMergesSlicesWithEstimatedTiming() async throws {
        let rate = 16_000.0
        let store = try MeetingStore(root: FileManager.default.temporaryDirectory.appendingPathComponent("m-\(UUID().uuidString)"))
        var meeting = try store.create(title: "t")
        let format = AVAudioFormat(commonFormat: .pcmFormatFloat32, sampleRate: rate, channels: 1, interleaved: false)!
        let buf = AVAudioPCMBuffer(pcmFormat: format, frameCapacity: 16_000 * 6)!
        buf.frameLength = 16_000 * 6
        for i in 0..<Int(buf.frameLength) { buf.floatChannelData![0][i] = sinf(Float(i) * 0.05) * 0.4 }
        let w = ChunkWriter(directory: store.directory(for: meeting.id), chunkSeconds: 60) { meeting.chunks.append($0) }
        try w.append(buf); w.finish()
        meeting.state = .saved; try store.save(meeting)

        var call = 0
        StubProtocol.handler = { _, _ in call += 1; return (200, Data(#"{"text":"First part. Second part."}"#.utf8)) }
        let c = client()
        var t = FastRouterTranscriber(client: c, workDirectory: store.directory(for: meeting.id))
        t.sliceSeconds = 4
        let out = try await Pipeline.transcribe(meeting, store: store, with: t, locale: Locale(identifier: "auto"))
        XCTAssertEqual(call, 2)
        XCTAssertEqual(out.transcript?.timing, .estimated)
        XCTAssertEqual(out.transcript?.provider, "fastrouter:openai/gpt-transcribe")
        XCTAssertEqual(out.transcript?.locale, "auto")
        XCTAssertEqual(out.transcript?.segments.map(\.id), ["s0001", "s0002", "s0003", "s0004"])
        XCTAssertEqual(out.transcript!.segments.last!.end, 6.0, accuracy: 0.1)
        XCTAssertTrue(out.transcript!.segments[2].start >= out.transcript!.segments[1].end - 0.001)
    }

    func testFailedSliceLeavesNoPartialTranscript() async throws {
        let store = try MeetingStore(root: FileManager.default.temporaryDirectory.appendingPathComponent("m-\(UUID().uuidString)"))
        var meeting = try store.create(title: "t")
        let format = AVAudioFormat(commonFormat: .pcmFormatFloat32, sampleRate: 16_000, channels: 1, interleaved: false)!
        let buf = AVAudioPCMBuffer(pcmFormat: format, frameCapacity: 16_000 * 6)!
        buf.frameLength = 16_000 * 6
        let w = ChunkWriter(directory: store.directory(for: meeting.id), chunkSeconds: 60) { meeting.chunks.append($0) }
        try w.append(buf); w.finish()
        meeting.state = .saved; try store.save(meeting)
        var call = 0
        StubProtocol.handler = { _, _ in call += 1; return call == 1 ? (200, Data(#"{"text":"One."}"#.utf8)) : (401, Data()) }
        var t = FastRouterTranscriber(client: client(), workDirectory: store.directory(for: meeting.id))
        t.sliceSeconds = 4
        do { _ = try await Pipeline.transcribe(meeting, store: store, with: t, locale: Locale(identifier: "auto")); XCTFail() } catch {}
        XCTAssertNil(try store.load(id: meeting.id).transcript)
    }
}

final class ServerURLTests: XCTestCase {
    func testParseNormalizesToOrigin() {
        XCTAssertEqual(ServerURL.parse("mindmax.example.com")?.absoluteString, "https://mindmax.example.com")
        XCTAssertEqual(ServerURL.parse(" https://m.example.com:8443/notes?x=1#f ")?.absoluteString, "https://m.example.com:8443")
        XCTAssertEqual(ServerURL.parse("127.0.0.1:9766")?.absoluteString, "http://127.0.0.1:9766")
        XCTAssertEqual(ServerURL.parse("localhost")?.absoluteString, "http://localhost")
        XCTAssertEqual(ServerURL.parse("http://[::1]:9766")?.absoluteString, "http://[::1]:9766")
    }

    func testParseRejectsUnsafeOrJunk() {
        for bad in ["", "   ", "http://example.com", "ftp://example.com", "https://user:pw@example.com", "javascript:alert(1)", "https://"] {
            XCTAssertNil(ServerURL.parse(bad), bad)
        }
    }

    func testSameOrigin() {
        let a = URL(string: "https://m.example.com")!
        XCTAssertTrue(ServerURL.sameOrigin(a, URL(string: "https://M.example.com:443/x")!))
        XCTAssertFalse(ServerURL.sameOrigin(a, URL(string: "https://m.example.com:8443")!))
        XCTAssertFalse(ServerURL.sameOrigin(a, URL(string: "http://m.example.com")!))
        XCTAssertFalse(ServerURL.sameOrigin(a, URL(string: "https://evil.example.com")!))
    }

    func testInAppNavigationKeepsFragmentLinksAndRefusesFilesAndOtherOrigins() {
        let origin = URL(string: "http://127.0.0.1:9766")!
        let note = "#note=10000000-0000-4000-8000-000000000001"
        for ok in ["http://127.0.0.1:9766/\(note)", "http://127.0.0.1:9766/settings?x=1\(note)", "about:blank",
                   "blob:http://127.0.0.1:9766/abc", "data:text/plain,hi"] {
            XCTAssertTrue(ServerURL.allowsInApp(URL(string: ok)!, origin: origin), ok)
        }
        // A dropped file that the page does not handle would navigate to a file URL; it must be refused.
        for bad in ["file:///Users/someone/vault.zip", "https://evil.example.com/\(note)", "http://127.0.0.1:1/"] {
            XCTAssertFalse(ServerURL.allowsInApp(URL(string: bad)!, origin: origin), bad)
        }
    }
}

final class BridgePayloadTests: XCTestCase {
    func testPayloadShapeHasExplicitNullsAndEstimatedTiming() throws {
        var m = Meeting(title: "t")
        m.transcript = Transcript(provider: "fastrouter:x", locale: "auto",
                                  segments: [TranscriptSegment(id: "s0001", start: 0, end: 2, text: "Hi")], timing: .estimated)
        m.minutes = Minutes(provider: "p", outputLanguage: "English",
                            summary: [SummaryPoint(text: "a", evidence: ["s0001"])],
                            actionItems: [ActionItem(task: "do", evidence: ["s0001"])],
                            conclusions: [Conclusion(kind: .open, text: "b", evidence: ["s0001"])])
        let obj = try XCTUnwrap(ResultPayload(m)).jsonObject() as! [String: Any]
        let t = obj["transcript"] as! [String: Any]
        XCTAssertEqual(t["timing"] as? String, "estimated")
        let seg = (t["segments"] as! [[String: Any]])[0]
        XCTAssertTrue(seg["language"] is NSNull)
        let action = ((obj["minutes"] as! [String: Any])["actionItems"] as! [[String: Any]])[0]
        XCTAssertTrue(action["owner"] is NSNull && action["deadline"] is NSNull)
        XCTAssertEqual(((obj["minutes"] as! [String: Any])["conclusions"] as! [[String: Any]])[0]["kind"] as? String, "open")
        XCTAssertNil(ResultPayload(Meeting(title: "none")))
    }

    func testMeetingIDMustBeCanonicalUUID() throws {
        XCTAssertNotNil(MeetingID.canonical("123e4567-e89b-12d3-a456-426614174000"))
        XCTAssertEqual(MeetingID.canonical("123e4567-e89b-12d3-a456-426614174000"), "123E4567-E89B-12D3-A456-426614174000")
        for bad in ["../../etc", "", "123e4567e89b12d3a456426614174000", "123e4567-e89b-12d3-a456-426614174000/..", "{123e4567-e89b-12d3-a456-426614174000}"] {
            XCTAssertNil(MeetingID.canonical(bad), bad)
        }
        let store = try MeetingStore(root: FileManager.default.temporaryDirectory.appendingPathComponent("m-\(UUID().uuidString)"))
        XCTAssertThrowsError(try store.create(title: "x", id: "../escape"))
        XCTAssertEqual(try store.create(title: "x", id: "123e4567-e89b-12d3-a456-426614174000").id, "123E4567-E89B-12D3-A456-426614174000")
    }
}
