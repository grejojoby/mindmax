import Foundation

/// Mixes several mono sample streams of the same rate into one (L1 system audio): the microphone and the Mac's own
/// output during a call. Streams arrive in bursts at their own pace, so each is queued and mixed frames are released
/// only when every source has them. A source that falls more than `maxLagFrames` behind (an app that stopped playing
/// audio, a muted microphone) is treated as silent for the gap, so the others are never held back for long.
public final class AudioMixer {
    private var queues: [[Float]]
    private let maxLag: Int

    public init(sources: Int, maxLagFrames: Int) {
        precondition(sources > 0 && maxLagFrames > 0)
        queues = Array(repeating: [], count: sources)
        maxLag = maxLagFrames
    }

    /// Adds samples from one source and returns the mixed frames that are now ready, in order.
    public func push(_ samples: [Float], source: Int) -> [Float] {
        queues[source].append(contentsOf: samples)
        // A source far behind the busiest one is silent for the difference.
        let longest = queues.map(\.count).max() ?? 0
        for i in queues.indices where longest - queues[i].count > maxLag {
            queues[i].append(contentsOf: repeatElement(0, count: longest - maxLag - queues[i].count))
        }
        return take(queues.map(\.count).min() ?? 0)
    }

    /// Releases everything queued, padding shorter sources with silence (at the end of a recording).
    public func flush() -> [Float] {
        take(queues.map(\.count).max() ?? 0)
    }

    private func take(_ n: Int) -> [Float] {
        guard n > 0 else { return [] }
        var out = [Float](repeating: 0, count: n)
        for i in queues.indices {
            let q = queues[i]
            for j in 0..<min(n, q.count) { out[j] += q[j] }
            queues[i].removeFirst(min(n, q.count))
        }
        for j in out.indices { out[j] = max(-1, min(1, out[j])) }
        return out
    }
}
