import AppKit
import MindmaxCore
import UniformTypeIdentifiers
import WebKit

@MainActor
final class MarkdownWindows {
    private var windows: [URL: MarkdownWindow] = [:]
    var activeView: WKWebView? { windows.values.first { $0.window.isKeyWindow }?.view }

    func chooseFile() {
        let panel = NSOpenPanel()
        panel.allowedContentTypes = [.mindmaxMarkdown]
        panel.allowsMultipleSelection = true
        panel.begin { [weak self] response in
            if response == .OK { self?.open(panel.urls) }
        }
    }

    func open(_ urls: [URL]) {
        for requested in urls {
            let key = requested.standardizedFileURL
            if let document = windows[key] {
                document.window.makeKeyAndOrderFront(nil)
                continue
            }
            guard key.isFileURL, ["md", "markdown"].contains(key.pathExtension.lowercased()) else { continue }
            let document = MarkdownWindow(url: requested) { [weak self] in self?.windows.removeValue(forKey: key) }
            windows[key] = document
            document.window.makeKeyAndOrderFront(nil)
        }
        if !urls.isEmpty { NSApp.activate() }
    }

    func canQuit() -> Bool {
        if windows.values.contains(where: { $0.isSaving }) { return false }
        guard windows.values.contains(where: { $0.window.isDocumentEdited }) else { return true }
        return MarkdownWindow.confirmDiscard()
    }
}

private extension UTType {
    static let mindmaxMarkdown = UTType(importedAs: "net.daringfireball.markdown", conformingTo: .plainText)
}

@MainActor
private final class MarkdownWindow: NSObject, NSWindowDelegate, WKNavigationDelegate, WKScriptMessageHandlerWithReply {
    let window: NSWindow
    let view: WKWebView
    private let grant: MarkdownAccess
    private let onClose: () -> Void
    private let resources = MarkdownResources()
    private(set) var isSaving = false

    init(url: URL, onClose: @escaping () -> Void) {
        grant = MarkdownAccess(url)
        self.onClose = onClose
        let configuration = WKWebViewConfiguration()
        configuration.websiteDataStore = .nonPersistent()
        configuration.setURLSchemeHandler(resources, forURLScheme: "mindmax-document")
        view = WKWebView(frame: .zero, configuration: configuration)
        window = NSWindow(contentRect: NSRect(x: 0, y: 0, width: 820, height: 650),
                          styleMask: [.titled, .closable, .resizable, .miniaturizable], backing: .buffered, defer: false)
        super.init()
        configuration.userContentController.addScriptMessageHandler(self, contentWorld: .page, name: "markdownDocument")
        view.navigationDelegate = self
        window.delegate = self
        window.title = url.lastPathComponent
        window.representedURL = url
        window.isReleasedWhenClosed = false
        window.contentView = view
        window.center()
        view.load(URLRequest(url: MarkdownResources.entry))
    }

    func windowShouldClose(_ sender: NSWindow) -> Bool {
        !isSaving && (!sender.isDocumentEdited || Self.confirmDiscard())
    }

    static func confirmDiscard() -> Bool {
        let alert = NSAlert()
        alert.messageText = "Discard unsaved Markdown edits?"
        alert.informativeText = "Keep editing to save your changes or a draft copy."
        alert.addButton(withTitle: "Keep Editing")
        alert.addButton(withTitle: "Discard Edits")
        return alert.runModal() == .alertSecondButtonReturn
    }

    func windowWillClose(_ notification: Notification) {
        view.configuration.userContentController.removeScriptMessageHandler(forName: "markdownDocument", contentWorld: .page)
        onClose()
    }

    func webView(_ webView: WKWebView, decidePolicyFor action: WKNavigationAction,
                 decisionHandler: @escaping (WKNavigationActionPolicy) -> Void) {
        decisionHandler(action.targetFrame?.isMainFrame == true && action.request.url == MarkdownResources.entry ? .allow : .cancel)
    }

    func userContentController(_ controller: WKUserContentController, didReceive message: WKScriptMessage,
                               replyHandler reply: @escaping (Any?, String?) -> Void) {
        guard message.webView === view, message.frameInfo.isMainFrame,
              message.frameInfo.request.url == MarkdownResources.entry,
              let input = message.body as? [String: Any], let op = input["op"] as? String else {
            reply(nil, "Invalid document request.")
            return
        }
        switch op {
        case "dirty":
            guard let dirty = input["dirty"] as? Bool else { reply(nil, "Invalid document state."); return }
            window.isDocumentEdited = dirty
            reply(true, nil)
        case "read":
            let grant = self.grant
            DispatchQueue.global(qos: .userInitiated).async {
                let result = Result { try MarkdownFile.read(grant.url) }
                DispatchQueue.main.async {
                    switch result {
                    case .success(let snapshot):
                        guard let snapshot else { reply(NSNull(), nil); return }
                        reply(["name": grant.url.lastPathComponent, "size": snapshot.size, "modified": snapshot.modified,
                               "bytes": snapshot.bytes.base64EncodedString()], nil)
                    case .failure(let error): reply(nil, error.localizedDescription)
                    }
                }
            }
        case "write":
            guard !isSaving, let expected = payload(input["expected"]), let bytes = payload(input["bytes"]) else {
                reply(nil, "Invalid save request.")
                return
            }
            isSaving = true
            let grant = self.grant
            DispatchQueue.global(qos: .userInitiated).async { [weak self] in
                var problem: NSError?
                var result: Result<Bool, Error> = .success(false)
                NSFileCoordinator().coordinate(writingItemAt: grant.url, options: .forReplacing, error: &problem) { url in
                    result = Result { try MarkdownFile.save(url, expected: expected, bytes: bytes) }
                }
                if let problem { result = .failure(problem) }
                let completed = result
                DispatchQueue.main.async {
                    self?.isSaving = false
                    switch completed {
                    case .success(let ok): reply(ok, nil)
                    case .failure(let error): reply(nil, error.localizedDescription)
                    }
                }
            }
        case "copy":
            guard let name = input["name"] as? String, let bytes = payload(input["bytes"]) else {
                reply(nil, "Invalid draft copy.")
                return
            }
            let panel = NSSavePanel()
            panel.allowedContentTypes = [.mindmaxMarkdown]
            panel.nameFieldStringValue = (name as NSString).lastPathComponent
            panel.beginSheetModal(for: window) { [grant] response in
                guard response == .OK, let selected = panel.url else { reply(false, nil); return }
                let original = grant.url.resolvingSymlinksInPath().standardizedFileURL
                let destination = selected.resolvingSymlinksInPath().standardizedFileURL
                let key: Set<URLResourceKey> = [.fileResourceIdentifierKey]
                let originalID = (try? original.resourceValues(forKeys: key).fileResourceIdentifier) as? NSObject
                let destinationID = (try? destination.resourceValues(forKeys: key).fileResourceIdentifier) as? NSObject
                guard destination != original, originalID == nil || originalID != destinationID else {
                    reply(nil, "Choose a different filename for the draft.")
                    return
                }
                do { try bytes.write(to: selected, options: .atomic); reply(true, nil) }
                catch { reply(nil, error.localizedDescription) }
            }
        default: reply(nil, "Unknown document request.")
        }
    }

    private func payload(_ value: Any?) -> Data? {
        guard let encoded = value as? String, encoded.utf8.count <= (MarkdownFile.limit + 2) / 3 * 4,
              let data = Data(base64Encoded: encoded), data.count <= MarkdownFile.limit else { return nil }
        return data
    }
}

/// Keep the security scope with the selected document, including an in-flight
/// save. Developer builds also accept ordinary files the user can open.
private final class MarkdownAccess: Sendable {
    let url: URL
    private let scoped: Bool

    init(_ selected: URL) {
        let accessed = selected.startAccessingSecurityScopedResource()
        if accessed, let bookmark = try? selected.bookmarkData(options: .withSecurityScope,
                                                               includingResourceValuesForKeys: nil, relativeTo: nil) {
            var stale = false
            if let reopened = try? URL(resolvingBookmarkData: bookmark, options: [.withSecurityScope, .withoutUI],
                                       relativeTo: nil, bookmarkDataIsStale: &stale),
               !stale, reopened.startAccessingSecurityScopedResource() {
                selected.stopAccessingSecurityScopedResource()
                url = reopened
                scoped = true
                return
            }
        }
        url = selected
        scoped = accessed
    }

    deinit { if scoped { url.stopAccessingSecurityScopedResource() } }
}

private final class MarkdownResources: NSObject, WKURLSchemeHandler {
    static let entry = URL(string: "mindmax-document://editor/markdown.html")!

    func webView(_ webView: WKWebView, start task: WKURLSchemeTask) {
        guard let url = task.request.url, url.scheme == "mindmax-document", url.host == "editor",
              let root = Bundle.main.resourceURL?.appendingPathComponent("MarkdownEditor", isDirectory: true) else {
            task.didFailWithError(URLError(.resourceUnavailable)); return
        }
        let path = url.path
        let file = url.lastPathComponent
        let mime: String
        if path == "/markdown.html" { mime = "text/html; charset=utf-8" }
        else if path == "/assets/" + file, file.range(of: #"^[a-zA-Z0-9_-][a-zA-Z0-9._-]*$"#, options: .regularExpression) != nil {
            switch url.pathExtension {
            case "js": mime = "text/javascript"
            case "css": mime = "text/css"
            case "wasm": mime = "application/wasm"
            default: task.didFailWithError(URLError(.resourceUnavailable)); return
            }
        } else { task.didFailWithError(URLError(.resourceUnavailable)); return }
        do {
            let bytes = try Data(contentsOf: root.appendingPathComponent(String(path.dropFirst())))
            let policy = "default-src 'none'; script-src mindmax-document: 'wasm-unsafe-eval'; style-src mindmax-document:; connect-src mindmax-document:; img-src data: mindmax-document:; base-uri 'none'; form-action 'none'; frame-src 'none'"
            let response = HTTPURLResponse(url: url, statusCode: 200, httpVersion: "HTTP/1.1", headerFields: [
                "Content-Type": mime, "Content-Length": String(bytes.count), "Access-Control-Allow-Origin": "*",
                "Content-Security-Policy": policy
            ])!
            task.didReceive(response)
            task.didReceive(bytes)
            task.didFinish()
        } catch { task.didFailWithError(error) }
    }

    func webView(_ webView: WKWebView, stop task: WKURLSchemeTask) {}
}
