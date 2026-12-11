import Darwin
import Foundation

public struct MarkdownFileSnapshot {
    public let bytes: Data
    public let size: Int
    public let modified: Double
}

public enum MarkdownFileError: LocalizedError {
    case changed, unsupported, readOnly
    case retained(String)

    public var errorDescription: String? {
        switch self {
        case .changed: return "The file changed outside Mindmax."
        case .unsupported: return "Choose a regular Markdown file."
        case .readOnly: return "The file is read only."
        case .retained(let name): return "The file changed during the save. A displaced version remains beside it as \(name)."
        }
    }
}

public enum MarkdownFile {
    public static let limit = 4 * 1024 * 1024

    public static func read(_ url: URL) throws -> MarkdownFileSnapshot? {
        do { return try inDirectory(url) { dir, name in try snapshot(dir, name) } }
        catch let error as POSIXError where error.code == .ENOENT { return nil }
    }

    /// Stage on the same filesystem, exchange atomically, then verify the
    /// displaced inode. If an outside write raced, restore it when safe.
    public static func save(_ url: URL, expected: Data, bytes: Data) throws -> Bool {
        try save(url, expected: expected, bytes: bytes, beforeExchange: {})
    }

    static func save(_ url: URL, expected: Data, bytes: Data, beforeExchange: () throws -> Void) throws -> Bool {
        guard expected.count <= limit, bytes.count <= limit else { throw MarkdownFileError.unsupported }
        return try inDirectory(url) { dir, name in
            guard let original = try snapshot(dir, name), original.bytes == expected else { return false }
            if expected == bytes { return true }
            if faccessat(dir, name, W_OK, 0) != 0 { throw MarkdownFileError.readOnly }
            let previous = openat(dir, name, O_RDONLY | O_NOFOLLOW | O_NONBLOCK | O_CLOEXEC)
            guard previous >= 0 else {
                if errno == ENOENT || errno == ELOOP { return false }
                throw ioError()
            }
            defer { _ = close(previous) }
            let staged = ".mindmax-\(UUID().uuidString).tmp"
            let output = openat(dir, staged, O_WRONLY | O_CREAT | O_EXCL | O_NOFOLLOW | O_CLOEXEC, 0o600)
            guard output >= 0 else { throw ioError() }
            var removeStaged = true
            defer {
                _ = close(output)
                if removeStaged { _ = unlinkat(dir, staged, 0) }
            }
            let handle = FileHandle(fileDescriptor: output, closeOnDealloc: false)
            try handle.write(contentsOf: bytes)
            guard fcopyfile(previous, output, nil, copyfile_flags_t(COPYFILE_METADATA)) == 0 else { throw ioError() }
            guard futimens(output, nil) == 0, fsync(output) == 0 else { throw ioError() }
            guard let latest = try snapshot(dir, name), latest.bytes == expected else { return false }
            try beforeExchange()
            if renameatx_np(dir, staged, dir, name, UInt32(RENAME_SWAP)) != 0 {
                if errno == ENOENT { return false }
                throw ioError()
            }

            // Keep the displaced version until it is verified, even on an I/O error.
            removeStaged = false
            if (try? snapshot(dir, staged))?.bytes != expected {
                guard (try? snapshot(dir, name))?.bytes == bytes,
                      renameatx_np(dir, staged, dir, name, UInt32(RENAME_SWAP)) == 0 else {
                    throw MarkdownFileError.retained(staged)
                }
                removeStaged = (try? snapshot(dir, staged))?.bytes == bytes
                _ = fsync(dir)
                if !removeStaged { throw MarkdownFileError.retained(staged) }
                return false
            }
            guard fsync(dir) == 0 else { throw MarkdownFileError.retained(staged) }
            removeStaged = true
            return true
        }
    }

    private static func inDirectory<T>(_ url: URL, _ body: (Int32, String) throws -> T) throws -> T {
        guard url.isFileURL, ["md", "markdown"].contains(url.pathExtension.lowercased()) else {
            throw MarkdownFileError.unsupported
        }
        let dir = open(url.deletingLastPathComponent().path, O_RDONLY | O_DIRECTORY | O_CLOEXEC)
        guard dir >= 0 else { throw ioError() }
        defer { _ = close(dir) }
        return try body(dir, url.lastPathComponent)
    }

    private static func snapshot(_ dir: Int32, _ name: String) throws -> MarkdownFileSnapshot? {
        let fd = openat(dir, name, O_RDONLY | O_NOFOLLOW | O_NONBLOCK | O_CLOEXEC)
        guard fd >= 0 else {
            if errno == ENOENT { return nil }
            if errno == ELOOP { throw MarkdownFileError.unsupported }
            throw ioError()
        }
        defer { _ = close(fd) }
        var first = stat(), last = stat(), entry = stat()
        guard fstat(fd, &first) == 0 else { throw ioError() }
        guard first.st_mode & S_IFMT == S_IFREG else { throw MarkdownFileError.unsupported }
        let handle = FileHandle(fileDescriptor: fd, closeOnDealloc: false)
        var bytes = Data()
        while bytes.count <= limit {
            guard let chunk = try handle.read(upToCount: limit + 1 - bytes.count), !chunk.isEmpty else { break }
            bytes.append(chunk)
        }
        guard bytes.count == min(Int(first.st_size), limit + 1),
              fstat(fd, &last) == 0, fstatat(dir, name, &entry, AT_SYMLINK_NOFOLLOW) == 0,
              first.st_dev == entry.st_dev, first.st_ino == entry.st_ino, first.st_size == last.st_size,
              first.st_mtimespec.tv_sec == last.st_mtimespec.tv_sec, first.st_mtimespec.tv_nsec == last.st_mtimespec.tv_nsec,
              first.st_ctimespec.tv_sec == last.st_ctimespec.tv_sec, first.st_ctimespec.tv_nsec == last.st_ctimespec.tv_nsec else {
            throw MarkdownFileError.changed
        }
        return MarkdownFileSnapshot(bytes: bytes, size: Int(first.st_size),
                                    modified: Double(first.st_mtimespec.tv_sec) * 1000 + Double(first.st_mtimespec.tv_nsec) / 1_000_000)
    }

    private static func ioError() -> POSIXError { POSIXError(POSIXErrorCode(rawValue: errno) ?? .EIO) }
}
