import AppKit
import MindmaxCore
import SwiftUI
import WebKit

/// The Mindmax web app hosted in a native window. Notes, navigation, attachments,
/// recovery and server meetings are the web app's own UI, so they match it exactly.
/// Navigation is confined to the configured server origin; other links open in the
/// default browser. Sign-in state lives in the web view's persistent cookie store.
struct WebWorkspaceView: View {
    @Bindable var model: AppModel
    @State private var state = WebState.loading

    var body: some View {
        if let origin = model.serverURL {
            ZStack {
                WebView(origin: origin, reloadToken: model.reloadToken, bridge: model.bridge) { state = $0 }
                // The hidden title bar's drag strip: the page leaves this band empty (data-native-chrome).
                VStack(spacing: 0) {
                    Color.clear.frame(height: NativeChrome.barHeight).contentShape(Rectangle()).gesture(WindowDragGesture())
                    Spacer(minLength: 0).allowsHitTesting(false)
                }
                if case .failed(let message) = state {
                    ContentUnavailableView {
                        Label("Can't reach your Mindmax server", systemImage: "wifi.exclamationmark")
                    } description: {
                        Text("\(message)\n\(origin.absoluteString)")
                    } actions: {
                        Button("Try again") { model.reloadToken += 1 }
                        Button("Change server") { model.serverURL = nil }
                    }
                    .background(.background)
                }
            }
            .ignoresSafeArea(.container, edges: .top)
        } else {
            ServerForm(model: model)
        }
    }
}

enum WebState: Equatable { case loading, loaded, failed(String) }

struct ServerForm: View {
    @Bindable var model: AppModel
    @State private var text = ""
    @State private var problem: String?

    var body: some View {
        Form {
            Section("Connect to your Mindmax server") {
                TextField("Server address", text: $text, prompt: Text("notes.example.com or 127.0.0.1:9766"))
                    .onSubmit(connect)
                Text("Use the address you open in a browser. Plain http works only for localhost.")
                    .font(.caption).foregroundStyle(.secondary)
                if let problem { Text(problem).foregroundStyle(.red) }
                Button("Connect", action: connect).buttonStyle(.borderedProminent).disabled(text.isEmpty)
            }
        }
        .formStyle(.grouped)
        .frame(maxWidth: 520)
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .onAppear { text = model.serverURL?.absoluteString ?? "" }
    }

    private func connect() {
        guard let url = ServerURL.parse(text) else {
            problem = "Enter a valid https address (http only for localhost)."
            return
        }
        problem = nil
        model.serverURL = url
    }
}

struct WebView: NSViewRepresentable {
    let origin: URL
    let reloadToken: Int
    let bridge: NativeBridge
    let onState: (WebState) -> Void

    func makeCoordinator() -> Coordinator { Coordinator(origin: origin, onState: onState) }

    func makeNSView(context: Context) -> WKWebView {
        let config = WKWebViewConfiguration()
        config.websiteDataStore = .default() // persistent cookies, IndexedDB and local storage
        config.userContentController.addScriptMessageHandler(bridge, contentWorld: .page, name: NativeBridge.name)
        config.userContentController.addUserScript(WKUserScript(source: NativeChrome.script, injectionTime: .atDocumentStart, forMainFrameOnly: true))
        let view = WKWebView(frame: .zero, configuration: config)
        view.navigationDelegate = context.coordinator
        view.uiDelegate = context.coordinator
        context.coordinator.view = view
        bridge.webView = view
        view.load(URLRequest(url: origin))
        return view
    }

    func updateNSView(_ view: WKWebView, context: Context) {
        let c = context.coordinator
        c.onState = onState
        if !ServerURL.sameOrigin(c.origin, origin) {
            c.origin = origin
            view.load(URLRequest(url: origin))
        } else if c.lastReload != reloadToken {
            c.lastReload = reloadToken
            view.reload()
        }
    }

    final class Coordinator: NSObject, WKNavigationDelegate, WKUIDelegate, WKDownloadDelegate {
        var origin: URL
        var onState: (WebState) -> Void
        var lastReload = 0
        weak var view: WKWebView?

        init(origin: URL, onState: @escaping (WebState) -> Void) {
            self.origin = origin
            self.onState = onState
        }

        // MARK: Navigation

        func webView(_ webView: WKWebView, didStartProvisionalNavigation navigation: WKNavigation!) { report(.loading) }
        func webView(_ webView: WKWebView, didFinish navigation: WKNavigation!) { report(.loaded) }
        func webView(_ webView: WKWebView, didFail navigation: WKNavigation!, withError error: Error) { fail(error) }
        func webView(_ webView: WKWebView, didFailProvisionalNavigation navigation: WKNavigation!, withError error: Error) { fail(error) }

        private func report(_ s: WebState) { DispatchQueue.main.async { self.onState(s) } }
        private func fail(_ error: Error) {
            let e = error as NSError
            if e.domain == NSURLErrorDomain && e.code == NSURLErrorCancelled { return }
            report(.failed(e.localizedDescription))
        }

        func webView(_ webView: WKWebView, decidePolicyFor action: WKNavigationAction,
                     decisionHandler: @escaping (WKNavigationActionPolicy) -> Void) {
            if action.shouldPerformDownload { decisionHandler(.download); return }
            guard let url = action.request.url else { decisionHandler(.cancel); return }
            if ServerURL.allowsInApp(url, origin: origin) {
                decisionHandler(.allow)
            } else {
                if action.navigationType == .linkActivated, ["http", "https", "mailto"].contains(url.scheme ?? "") {
                    NSWorkspace.shared.open(url)
                }
                decisionHandler(.cancel)
            }
        }

        func webView(_ webView: WKWebView, decidePolicyFor response: WKNavigationResponse,
                     decisionHandler: @escaping (WKNavigationResponsePolicy) -> Void) {
            let disposition = (response.response as? HTTPURLResponse)?.value(forHTTPHeaderField: "Content-Disposition") ?? ""
            decisionHandler(disposition.lowercased().hasPrefix("attachment") || !response.canShowMIMEType ? .download : .allow)
        }

        func webView(_ webView: WKWebView, navigationAction: WKNavigationAction, didBecome download: WKDownload) { download.delegate = self }
        func webView(_ webView: WKWebView, navigationResponse: WKNavigationResponse, didBecome download: WKDownload) { download.delegate = self }

        // MARK: Downloads (exports, attachments)

        func download(_ download: WKDownload, decideDestinationUsing response: URLResponse,
                      suggestedFilename: String, completionHandler: @escaping (URL?) -> Void) {
            DispatchQueue.main.async {
                let panel = NSSavePanel()
                panel.nameFieldStringValue = suggestedFilename
                completionHandler(panel.runModal() == .OK ? panel.url : nil)
            }
        }

        // MARK: UI (uploads, new windows, microphone)

        func webView(_ webView: WKWebView, runOpenPanelWith parameters: WKOpenPanelParameters,
                     initiatedByFrame frame: WKFrameInfo, completionHandler: @escaping ([URL]?) -> Void) {
            let panel = NSOpenPanel()
            panel.allowsMultipleSelection = parameters.allowsMultipleSelection
            panel.canChooseDirectories = parameters.allowsDirectories
            panel.begin { completionHandler($0 == .OK ? panel.urls : nil) }
        }

        func webView(_ webView: WKWebView, createWebViewWith configuration: WKWebViewConfiguration,
                     for action: WKNavigationAction, windowFeatures: WKWindowFeatures) -> WKWebView? {
            guard let url = action.request.url else { return nil }
            if ServerURL.sameOrigin(url, origin) { webView.load(action.request) } else { NSWorkspace.shared.open(url) }
            return nil
        }

        /// The web recorder needs the microphone; grant it only to the configured server.
        func webView(_ webView: WKWebView, requestMediaCapturePermissionFor origin: WKSecurityOrigin,
                     initiatedByFrame frame: WKFrameInfo, type: WKMediaCaptureType,
                     decisionHandler: @escaping (WKPermissionDecision) -> Void) {
            let ok = type == .microphone && origin.host.lowercased() == self.origin.host?.lowercased()
            decisionHandler(ok ? .grant : .deny)
        }
    }
}
