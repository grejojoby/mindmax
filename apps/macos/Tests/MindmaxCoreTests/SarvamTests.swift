import AVFAudio
import XCTest
@testable import MindmaxCore

/// A scripted Sarvam: answers by method and path, and records every request.
private final class ScriptedSarvam: SarvamTransport, @unchecked Sendable {
    var requests: [URLRequest] = []
    var uploads: [(URLRequest, Int)] = []
    var statusReplies = ["Running", "Completed"]
    var createStatus = 200
    var result = #"{"transcript":"x","language_code":"hi-IN","diarized_transcript":{"entries":[{"transcript":"Budget is fixed.","start_time_seconds":0.5,"end_time_seconds":2.0,"speaker_id":"7"},{"transcript":"Ship on Friday.","start_time_seconds":2.0,"end_time_seconds":3.5,"speaker_id":"3"},{"transcript":"Agreed.","start_time_seconds":3.5,"end_time_seconds":99,"speaker_id":"7"}]}}"#

    func send(_ request: URLRequest) async throws -> (Data, Int) {
        requests.append(request)
        let path = request.url!.path
        switch (request.httpMethod ?? "GET", path) {
        case ("POST", "/speech-to-text/job/v1"): return (Data(#"{"job_id":"job-1"}"#.utf8), createStatus)
        case ("POST", "/speech-to-text/job/v1/upload-files"): return (Data(#"{"upload_urls":{"meeting.m4a":{"file_url":"https://blob.example/up?sig=1"}}}"#.utf8), 200)
        case ("POST", "/speech-to-text/job/v1/job-1/start"): return (Data("{}".utf8), 200)
        case ("GET", "/speech-to-text/job/v1/job-1/status"):
            let state = statusReplies.isEmpty ? "Completed" : statusReplies.removeFirst()
            return (Data(#"{"job_state":"\#(state)","job_details":[{"outputs":[{"file_name":"out.json"}]}]}"#.utf8), 200)
        case ("POST", "/speech-to-text/job/v1/download-files"): return (Data(#"{"download_urls":{"out.json":{"file_url":"https://blob.example/down?sig=2"}}}"#.utf8), 200)
        case ("GET", "/down"): return (Data(result.utf8), 200)
        default: return (Data(), 404)
        }
    }

    func upload(_ request: URLRequest, file: URL) async throws -> Int {
        let size = (try? FileManager.default.attributesOfItem(atPath: file.path)[.size] as? NSNumber)?.intValue ?? 0
        uploads.append((request, size))
        return 201
    }
}

final class SarvamTests: XCTestCase {
    private func transcriber(_ fake: ScriptedSarvam) -> SarvamTranscriber {
        var config = SarvamConfig()
        config.language = "hi"
        return SarvamTranscriber(config: config, apiKey: "test-key", workDirectory: FileManager.default.temporaryDirectory.appendingPathComponent("sarvam-\(UUID().uuidString)"),
                                 transport: fake, pollEvery: .milliseconds(1))
    }

    private func recording() throws -> URL {
        let dir = FileManager.default.temporaryDirectory.appendingPathComponent("sarvam-rec-\(UUID().uuidString)")
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        let format = AVAudioFormat(commonFormat: .pcmFormatFloat32, sampleRate: 16_000, channels: 1, interleaved: false)!
        let url = dir.appendingPathComponent("chunk-0001.caf")
        let file = try AVAudioFile(forWriting: url, settings: format.settings)
        let buf = AVAudioPCMBuffer(pcmFormat: format, frameCapacity: 64_000)!
        buf.frameLength = 64_000
        for i in 0..<64_000 { buf.floatChannelData![0][i] = sinf(Float(i) * 0.05) * 0.3 }
        try file.write(from: buf)
        return url
    }

    func testBatchJobGivesSpeakerTurnsAndKeepsTheKeyOffStorage() async throws {
        let fake = ScriptedSarvam()
        let segments = try await transcriber(fake).transcribe(chunks: [try recording()], locale: Locale(identifier: "hi-IN"))
        XCTAssertEqual(segments.map(\.speaker), ["Speaker 1", "Speaker 2", "Speaker 1"])
        XCTAssertEqual(segments.map(\.text), ["Budget is fixed.", "Ship on Friday.", "Agreed."])
        XCTAssertEqual(segments.last?.end ?? 0, 4, accuracy: 0.01, "times are clamped to the recording (4 s)")
        let create = try XCTUnwrap(fake.requests.first)
        let params = try XCTUnwrap((try JSONSerialization.jsonObject(with: create.httpBody!) as? [String: Any])?["job_parameters"] as? [String: Any])
        XCTAssertEqual(params["language_code"] as? String, "hi-IN")
        XCTAssertEqual(params["with_diarization"] as? Bool, true)
        XCTAssertTrue(fake.requests.filter { $0.url!.host == "api.sarvam.ai" }.allSatisfy { $0.value(forHTTPHeaderField: "api-subscription-key") == "test-key" })
        XCTAssertTrue(fake.requests.filter { $0.url!.host == "blob.example" }.allSatisfy { $0.value(forHTTPHeaderField: "api-subscription-key") == nil })
        let (put, size) = try XCTUnwrap(fake.uploads.first)
        XCTAssertNil(put.value(forHTTPHeaderField: "api-subscription-key"))
        XCTAssertEqual(put.value(forHTTPHeaderField: "x-ms-blob-type"), "BlockBlob")
        XCTAssertGreaterThan(size, 1_000, "the recording is uploaded as one m4a")
    }

    func testFailuresSayWhatHappened() async throws {
        let rejected = ScriptedSarvam()
        rejected.createStatus = 403
        do { _ = try await transcriber(rejected).transcribe(chunks: [try recording()], locale: .current); XCTFail() } catch { XCTAssertEqual(error as? SarvamError, .rejectedKey) }
        let failed = ScriptedSarvam()
        failed.statusReplies = ["Failed"]
        do { _ = try await transcriber(failed).transcribe(chunks: [try recording()], locale: .current); XCTFail() } catch { XCTAssertEqual(error as? SarvamError, .failed) }
        let silent = ScriptedSarvam()
        silent.result = #"{"transcript":"  "}"#
        do { _ = try await transcriber(silent).transcribe(chunks: [try recording()], locale: .current); XCTFail() } catch { XCTAssertEqual(error as? SarvamError, .noSpeech) }
    }

    func testStorageAddressesMustBeSafe() {
        XCTAssertNotNil(SarvamTranscriber.presigned("https://blob.example/x?sig=1"))
        XCTAssertNotNil(SarvamTranscriber.presigned("http://127.0.0.1:9/x"))
        XCTAssertNil(SarvamTranscriber.presigned("http://blob.example/x"))
        XCTAssertNil(SarvamTranscriber.presigned("https://user:pw@blob.example/x"))
        XCTAssertNil(SarvamTranscriber.presigned("file:///etc/passwd"))
    }

    func testTimestampsWithoutSpeakersAndPlainText() throws {
        let chunks = try SarvamTranscriber.segments(from: Data(#"{"timestamps":{"chunks":["a","b"],"start_time_seconds":[0,1],"end_time_seconds":[1,2]}}"#.utf8), duration: 5)
        XCTAssertEqual(chunks.map(\.text), ["a", "b"])
        XCTAssertNil(chunks.first?.speaker)
        let plain = try SarvamTranscriber.segments(from: Data(#"{"transcript":"hello"}"#.utf8), duration: 5)
        XCTAssertEqual(plain.first?.end, 5)
    }
}
