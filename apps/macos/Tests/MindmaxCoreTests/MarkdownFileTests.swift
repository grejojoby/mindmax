import Foundation
import XCTest
@testable import MindmaxCore

final class MarkdownFileTests: XCTestCase {
    private func fixture() throws -> URL {
        let directory = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        try FileManager.default.createDirectory(at: directory, withIntermediateDirectories: false)
        addTeardownBlock { try FileManager.default.removeItem(at: directory) }
        return directory.appendingPathComponent("Standalone.md")
    }

    func testSavePreservesPermissionsAndSkipsUnchangedWrite() throws {
        let file = try fixture()
        let initial = Data("__text__\r\n".utf8)
        let edited = Data("__preserved__\r\n".utf8)
        try initial.write(to: file)
        try FileManager.default.setAttributes([.posixPermissions: 0o640, .modificationDate: Date(timeIntervalSince1970: 100)], ofItemAtPath: file.path)
        let before = try FileManager.default.attributesOfItem(atPath: file.path)
        XCTAssertTrue(try MarkdownFile.save(file, expected: initial, bytes: initial))
        XCTAssertEqual(try FileManager.default.attributesOfItem(atPath: file.path)[.systemFileNumber] as? NSNumber,
                       before[.systemFileNumber] as? NSNumber)
        XCTAssertTrue(try MarkdownFile.save(file, expected: initial, bytes: edited))
        let result = try XCTUnwrap(MarkdownFile.read(file))
        XCTAssertEqual(result.bytes, edited)
        XCTAssertGreaterThan(result.modified, 100_000)
        XCTAssertEqual(try FileManager.default.attributesOfItem(atPath: file.path)[.posixPermissions] as? NSNumber, 0o640)
    }

    func testOutsideReplacementAndRacingPublisherArePreserved() throws {
        let file = try fixture()
        let initial = Data("initial\n".utf8), outside = Data("outside\n".utf8), draft = Data("draft\n".utf8)
        try outside.write(to: file)
        XCTAssertFalse(try MarkdownFile.save(file, expected: initial, bytes: draft))
        XCTAssertEqual(try Data(contentsOf: file), outside)
        try initial.write(to: file)
        XCTAssertFalse(try MarkdownFile.save(file, expected: initial, bytes: draft, beforeExchange: {
            try outside.write(to: file, options: .atomic)
        }))
        XCTAssertEqual(try Data(contentsOf: file), outside)
        XCTAssertEqual(try FileManager.default.contentsOfDirectory(atPath: file.deletingLastPathComponent().path), [file.lastPathComponent])
    }

    func testRemovalAndSymbolicLinkNeverRecreateOrFollowTheFile() throws {
        let file = try fixture()
        let bytes = Data("initial".utf8)
        XCTAssertFalse(try MarkdownFile.save(file, expected: bytes, bytes: Data("new".utf8)))
        XCTAssertNil(try MarkdownFile.read(file))
        let target = file.deletingLastPathComponent().appendingPathComponent("original.txt")
        try bytes.write(to: target)
        try FileManager.default.createSymbolicLink(at: file, withDestinationURL: target)
        XCTAssertThrowsError(try MarkdownFile.read(file))
        XCTAssertThrowsError(try MarkdownFile.save(file, expected: bytes, bytes: Data("new".utf8)))
        XCTAssertEqual(try Data(contentsOf: target), bytes)
    }
}
