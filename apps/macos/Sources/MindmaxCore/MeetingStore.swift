import AVFAudio
import Foundation

/// Local meeting storage: one directory per meeting with an atomically written
/// manifest and audio chunks. Not a backup and not encrypted at the app layer.
public final class MeetingStore: @unchecked Sendable {
    public let root: URL
    private let lock = NSLock()
    private let fm = FileManager.default

    public init(root: URL) throws {
        self.root = root
        try fm.createDirectory(at: root, withIntermediateDirectories: true,
                               attributes: [.posixPermissions: 0o700])
    }

    public static func defaultRoot() -> URL {
        let support = FileManager.default.urls(for: .applicationSupportDirectory, in: .userDomainMask)[0]
        return support.appendingPathComponent("Mindmax/Meetings", isDirectory: true)
    }

    public func directory(for id: String) -> URL {
        root.appendingPathComponent(id, isDirectory: true)
    }

    public func chunkURL(meeting: Meeting, chunk: ChunkInfo) -> URL {
        directory(for: meeting.id).appendingPathComponent(chunk.file)
    }

    public func create(title: String, id: String = UUID().uuidString) throws -> Meeting {
        guard let canonical = MeetingID.canonical(id) else { throw CocoaError(.fileWriteInvalidFileName) }
        let meeting = Meeting(id: canonical, title: title)
        try fm.createDirectory(at: directory(for: meeting.id), withIntermediateDirectories: true,
                               attributes: [.posixPermissions: 0o700])
        try save(meeting)
        return meeting
    }

    public func save(_ meeting: Meeting) throws {
        lock.lock(); defer { lock.unlock() }
        let enc = JSONEncoder()
        enc.outputFormatting = [.prettyPrinted, .sortedKeys]
        enc.dateEncodingStrategy = .iso8601
        let data = try enc.encode(meeting)
        try data.write(to: directory(for: meeting.id).appendingPathComponent("meeting.json"), options: .atomic)
    }

    public func load(id: String) throws -> Meeting {
        let data = try Data(contentsOf: directory(for: id).appendingPathComponent("meeting.json"))
        let dec = JSONDecoder()
        dec.dateDecodingStrategy = .iso8601
        return try dec.decode(Meeting.self, from: data)
    }

    /// Newest first. Directories with an unreadable manifest are skipped, not deleted.
    public func list() -> [Meeting] {
        let ids = (try? fm.contentsOfDirectory(atPath: root.path)) ?? []
        return ids.compactMap { try? load(id: $0) }.sorted { $0.createdAt > $1.createdAt }
    }

    /// Run at launch. A meeting still marked `recording` was cut off: mark it
    /// interrupted and adopt readable chunk files the manifest never recorded.
    @discardableResult
    public func recoverInterrupted() -> [Meeting] {
        var recovered: [Meeting] = []
        for var meeting in list() where meeting.state == .recording {
            let known = Set(meeting.chunks.map(\.file))
            let files = ((try? fm.contentsOfDirectory(atPath: directory(for: meeting.id).path)) ?? [])
                .filter { $0.hasPrefix("chunk-") && $0.hasSuffix(".caf") && !known.contains($0) }
                .sorted()
            for file in files {
                let url = directory(for: meeting.id).appendingPathComponent(file)
                guard let audio = try? AVAudioFile(forReading: url), audio.length > 0 else { continue }
                let index = Int(file.dropFirst(6).dropLast(4)) ?? meeting.chunks.count + 1
                meeting.chunks.append(ChunkInfo(index: index, file: file, frames: audio.length,
                                                sampleRate: audio.processingFormat.sampleRate))
            }
            meeting.chunks.sort { $0.index < $1.index }
            meeting.state = .interrupted
            if (try? save(meeting)) != nil { recovered.append(meeting) }
        }
        return recovered
    }
}
