import XCTest
@testable import MindmaxCore

/// UI refresh 13: menu commands call the page's own command runner by a fixed ID.
final class MenuCommandTests: XCTestCase {
    func testScriptsNameTheWebCommand() {
        XCTAssertEqual(MenuCommand.today.script, "window.mindmaxCommand && window.mindmaxCommand(\"today\")")
        XCTAssertEqual(MenuCommand.newNote.rawValue, "new-note")
        XCTAssertEqual(Set(MenuCommand.allCases.map(\.rawValue)).count, MenuCommand.allCases.count)
        for c in MenuCommand.allCases {
            XCTAssertNotNil(c.rawValue.range(of: "^[a-z-]+$", options: .regularExpression), c.rawValue)
        }
    }

    func testChromeScriptOnlySetsTheMarker() {
        XCTAssertEqual(NativeChrome.script, "document.documentElement.dataset.nativeChrome = \"mac\";")
    }
}
