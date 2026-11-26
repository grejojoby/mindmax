import AVFAudio
import XCTest
@testable import MindmaxCore

private func tempStore() throws -> MeetingStore {
    try MeetingStore(root: FileManager.default.temporaryDirectory
        .appendingPathComponent("mindmax-test-\(UUID().uuidString)"))
}

private func sine(seconds: Double, rate: Double = 16_000) -> AVAudioPCMBuffer {
    let format = AVAudioFormat(commonFormat: .pcmFormatFloat32, sampleRate: rate, channels: 1, interleaved: false)!
    let n = AVAudioFrameCount(seconds * rate)
    let buf = AVAudioPCMBuffer(pcmFormat: format, frameCapacity: n)!
    buf.frameLength = n
    for i in 0..<Int(n) { buf.floatChannelData![0][i] = sinf(Float(i) * 0.05) * 0.3 }
    return buf
}

struct FakeTranscriber: Transcriber {
    var providerName = "fake"
    var segments: [TranscriptSegment]
    func transcribe(chunks: [URL], locale: Locale) async throws -> [TranscriptSegment] { segments }
}

struct FakeMinutes: MinutesGenerator {
    var providerName = "fake"
    var minutes: Minutes
    func generate(from transcript: Transcript, outputLanguage: String, meetingDate: String?) async throws -> Minutes { minutes }
}

final class StoreTests: XCTestCase {
    func testManifestRoundTripAndListOrder() throws {
        let store = try tempStore()
        let a = try store.create(title: "A")
        var b = try store.create(title: "B")
        b.createdAt = a.createdAt.addingTimeInterval(10)
        try store.save(b)
        XCTAssertEqual(store.list().map(\.title), ["B", "A"])
        XCTAssertEqual(try store.load(id: a.id).title, "A")
    }

    func testChunkWriterRotatesAndReportsClosedChunksOnly() throws {
        let store = try tempStore()
        let meeting = try store.create(title: "t")
        var done: [ChunkInfo] = []
        let w = ChunkWriter(directory: store.directory(for: meeting.id), chunkSeconds: 1) { done.append($0) }
        try w.append(sine(seconds: 0.6))
        XCTAssertTrue(done.isEmpty, "open chunk is not reported")
        try w.append(sine(seconds: 0.6)) // crosses 1 s -> closes chunk 1
        XCTAssertEqual(done.map(\.file), ["chunk-0001.caf"])
        try w.append(sine(seconds: 0.3))
        w.finish()
        XCTAssertEqual(done.map(\.file), ["chunk-0001.caf", "chunk-0002.caf"])
        XCTAssertEqual(done[0].frames, 19_200)
        let audio = try AVAudioFile(forReading: store.directory(for: meeting.id).appendingPathComponent("chunk-0001.caf"))
        XCTAssertEqual(audio.length, 19_200)
    }

    func testRecoverAdoptsUnrecordedChunkAndMarksInterrupted() throws {
        let store = try tempStore()
        let meeting = try store.create(title: "crash") // state == .recording
        let w = ChunkWriter(directory: store.directory(for: meeting.id), chunkSeconds: 60) { _ in }
        try w.append(sine(seconds: 1))
        w.finish() // file exists on disk but the manifest never learned of it
        let recovered = store.recoverInterrupted()
        XCTAssertEqual(recovered.count, 1)
        let m = try store.load(id: meeting.id)
        XCTAssertEqual(m.state, .interrupted)
        XCTAssertEqual(m.chunks.map(\.file), ["chunk-0001.caf"])
        XCTAssertEqual(m.chunks[0].frames, 16_000)
        XCTAssertTrue(store.recoverInterrupted().isEmpty, "idempotent")
    }
}

final class PipelineTests: XCTestCase {
    private func savedMeeting(_ store: MeetingStore) throws -> Meeting {
        var m = try store.create(title: "m")
        let w = ChunkWriter(directory: store.directory(for: m.id), chunkSeconds: 60) { m.chunks.append($0) }
        try w.append(sine(seconds: 1))
        w.finish()
        m.state = .saved
        try store.save(m)
        return m
    }

    func testTranscribeAssignsStableIDsDropsBlankAndClearsStaleMinutes() async throws {
        let store = try tempStore()
        var m = try savedMeeting(store)
        m.minutes = Minutes(provider: "old", outputLanguage: "en", summary: [], actionItems: [], conclusions: [])
        let t = FakeTranscriber(segments: [
            TranscriptSegment(id: "x", start: 0, end: 1, text: "Hello"),
            TranscriptSegment(id: "y", start: 1, end: 2, text: "  "),
            TranscriptSegment(id: "z", start: 2, end: 3, text: "Namaste"),
        ])
        let out = try await Pipeline.transcribe(m, store: store, with: t, locale: Locale(identifier: "en_IN"))
        XCTAssertEqual(out.transcript?.segments.map(\.id), ["s0001", "s0002"])
        XCTAssertNil(out.minutes)
        XCTAssertEqual(try store.load(id: m.id).transcript?.locale, "en_IN")
    }

    func testTranscribeRequiresAudioAndText() async throws {
        let store = try tempStore()
        let empty = try store.create(title: "none")
        do { _ = try await Pipeline.transcribe(empty, store: store, with: FakeTranscriber(segments: []), locale: .current); XCTFail() }
        catch { XCTAssertEqual(error as? PipelineError, .noAudio) }
        let m = try savedMeeting(store)
        do { _ = try await Pipeline.transcribe(m, store: store, with: FakeTranscriber(segments: []), locale: .current); XCTFail() }
        catch { XCTAssertEqual(error as? PipelineError, .emptyTranscript) }
    }

    func testMinutesRejectMissingAndUnknownEvidence() async throws {
        let store = try tempStore()
        var m = try savedMeeting(store)
        m.transcript = Transcript(provider: "p", locale: "en", segments: [TranscriptSegment(id: "s0001", start: 0, end: 1, text: "Ship Friday")])
        func minutes(_ evidence: [String]) -> Minutes {
            Minutes(provider: "g", outputLanguage: "en",
                    summary: [SummaryPoint(text: "Ship", evidence: ["s0001"])],
                    actionItems: [ActionItem(task: "Ship", evidence: evidence)], conclusions: [])
        }
        do { _ = try await Pipeline.generateMinutes(m, store: store, with: FakeMinutes(minutes: minutes([])), outputLanguage: "en"); XCTFail() }
        catch { XCTAssertEqual(error as? PipelineError, .missingEvidence("action: Ship")) }
        do { _ = try await Pipeline.generateMinutes(m, store: store, with: FakeMinutes(minutes: minutes(["s9999"])), outputLanguage: "en"); XCTFail() }
        catch { XCTAssertEqual(error as? PipelineError, .unknownEvidence("action: Ship: s9999")) }
        let ok = try await Pipeline.generateMinutes(m, store: store, with: FakeMinutes(minutes: minutes(["s0001"])), outputLanguage: "en")
        XCTAssertNotNil(ok.minutes)
    }
}
