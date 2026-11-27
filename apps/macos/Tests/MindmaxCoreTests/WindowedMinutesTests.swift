import XCTest
@testable import MindmaxCore

/// A scripted text model: records prompts and answers each one from `reply`.
private final class ScriptedModel: TextModel, @unchecked Sendable {
    let providerName = "scripted"
    let maxTranscriptCharacters: Int
    var prompts: [(system: String, user: String)] = []
    let reply: (String, String) -> String

    init(limit: Int, reply: @escaping (String, String) -> String) {
        maxTranscriptCharacters = limit
        self.reply = reply
    }

    func complete(system: String, user: String) async throws -> String {
        prompts.append((system, user))
        return reply(system, user)
    }
}

/// Minutes citing the first segment id found in the prompt (a window's first line, or a part's first evidence).
private func citeFirst(_ system: String, _ user: String) -> String {
    // Skip the schema's example ids: look only after "Transcript:" or "Parts:".
    let body = user.range(of: "Transcript:").map { String(user[$0.upperBound...]) } ?? user.range(of: "Parts:").map { String(user[$0.upperBound...]) } ?? user
    let id = body.range(of: #"s\d{4}"#, options: .regularExpression).map { String(body[$0]) } ?? "s0001"
    return #"{"summary":[{"text":"point","evidence":[""# + id + #""]}],"actionItems":[],"conclusions":[{"kind":"open","text":"open","evidence":[""# + id + #""]}]}"#
}

private func transcript(_ count: Int, chars: Int) -> Transcript {
    Transcript(provider: "p", locale: "en", segments: (1...count).map {
        TranscriptSegment(id: String(format: "s%04d", $0), start: Double($0), end: Double($0) + 1, text: String(repeating: "a", count: chars))
    })
}

final class WindowedMinutesTests: XCTestCase {
    func testShortTranscriptIsOneRequest() async throws {
        let model = ScriptedModel(limit: 10_000, reply: citeFirst)
        let m = try await WindowedMinutes(model: model).generate(from: transcript(5, chars: 100), outputLanguage: "English", meetingDate: nil)
        XCTAssertEqual(model.prompts.count, 1)
        XCTAssertEqual(m.summary.first?.evidence, ["s0001"])
    }

    func testLongTranscriptIsWindowedThenMerged() async throws {
        let model = ScriptedModel(limit: 1_000, reply: citeFirst)
        let t = transcript(30, chars: 100) // 3,000 characters, windows of at most 600
        let m = try await WindowedMinutes(model: model).generate(from: t, outputLanguage: "Hindi", meetingDate: nil)
        let windows = model.prompts.filter { $0.user.contains("Transcript:") }
        let merges = model.prompts.filter { $0.user.contains("Parts:") }
        XCTAssertEqual(windows.count, 5)
        XCTAssertGreaterThanOrEqual(merges.count, 1)
        XCTAssertTrue(merges.allSatisfy { $0.system.contains("You merge meeting minutes") && $0.system.contains("Hindi") })
        XCTAssertTrue(windows.allSatisfy { $0.user.count < 1_000 + 600 })
        try Pipeline.validate(m, against: t)
    }

    func testMergesThatDoNotFitAreSplitInHalves() async throws {
        let model = ScriptedModel(limit: 900, reply: citeFirst)
        _ = try await WindowedMinutes(model: model).generate(from: transcript(60, chars: 90), outputLanguage: "English", meetingDate: nil)
        let merges = model.prompts.filter { $0.user.contains("Parts:") }
        XCTAssertGreaterThan(merges.count, 1, "parts too large for one merge are merged in halves first")
    }

    func testMergeMayCiteOnlyWhatThePartsCited() async throws {
        let model = ScriptedModel(limit: 1_000) { system, user in
            if user.contains("Parts:") { // the merge invents evidence no window cited
                return #"{"summary":[{"text":"x","evidence":["s0029"]}],"actionItems":[],"conclusions":[]}"#
            }
            return citeFirst(system, user)
        }
        do {
            _ = try await WindowedMinutes(model: model).generate(from: transcript(30, chars: 100), outputLanguage: "English", meetingDate: nil)
            XCTFail("a merge citing new lines must be rejected")
        } catch let e as PipelineError {
            guard case .unknownEvidence = e else { return XCTFail("\(e)") }
        }
    }

    func testOverTheTotalLimitIsRefusedBeforeAnyRequest() async {
        let model = ScriptedModel(limit: 1_000, reply: citeFirst)
        do {
            _ = try await WindowedMinutes(model: model, maxTotalCharacters: 2_000).generate(from: transcript(30, chars: 100), outputLanguage: "English", meetingDate: nil)
            XCTFail("expected a refusal")
        } catch {
            XCTAssertEqual(model.prompts.count, 0)
        }
    }

    func testWindowsCutAtSegmentBoundaries() {
        let w = MinutesParsing.windows(transcript(10, chars: 100).segments, limit: 250)
        XCTAssertEqual(w.map(\.count), [2, 2, 2, 2, 2])
        XCTAssertEqual(MinutesParsing.windows(transcript(1, chars: 999).segments, limit: 10).count, 1, "one long segment stays whole")
    }
}
