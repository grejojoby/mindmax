import Foundation

/// The transcription model returns plain text. Split a slice's text into sentences
/// and interpolate start/end by character position inside the slice's known time
/// range. These times are estimates and the transcript is marked `.estimated`.
public enum SentenceTiming {
    public static func segments(text: String, start: TimeInterval, end: TimeInterval, language: String?) -> [TranscriptSegment] {
        let ns = text as NSString
        var sentences: [String] = []
        ns.enumerateSubstrings(in: NSRange(location: 0, length: ns.length), options: .bySentences) { sub, _, _, _ in
            if let t = sub?.trimmingCharacters(in: .whitespacesAndNewlines), !t.isEmpty { sentences.append(t) }
        }
        guard !sentences.isEmpty else { return [] }
        let total = Double(sentences.reduce(0) { $0 + $1.count })
        var cursor = 0.0
        return sentences.map { sentence in
            let a = start + (end - start) * cursor / total
            cursor += Double(sentence.count)
            let b = start + (end - start) * cursor / total
            return TranscriptSegment(id: "", start: a, end: b, text: sentence, language: language)
        }
    }
}
