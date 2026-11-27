import AppKit
import WebKit

// Signed-in offline check for the Mac app's web view: sign in, save a note, let the app sync, stop the server
// (externally), reload and confirm the note is shown from the device copy.
let origin = URL(string: CommandLine.arguments[1])!
// Usage: swiftc -O webview-offline-probe.swift -o probe && ./probe http://127.0.0.1:9767/ <file holding the test account password>
// The test account is tester@example.invalid on a disposable server; stop the server when the probe prints STOP.
let password = try! String(contentsOfFile: CommandLine.arguments[2], encoding: .utf8).trimmingCharacters(in: .whitespacesAndNewlines)
let setup = """
const login = await fetch('/api/v1/login', {method: 'POST', headers: {'Content-Type': 'application/json'}, body: JSON.stringify({email: 'tester@example.invalid', password})});
if (!login.ok) return 'login ' + login.status;
const s = await (await fetch('/api/v1/session')).json();
const id = crypto.randomUUID();
const put = await fetch('/api/v1/notes/' + id, {method: 'PUT', headers: {'Content-Type': 'application/json', 'X-Mindmax-User': s.user.id, 'X-Mindmax-Workspace': s.workspace.id},
  body: JSON.stringify({mutationId: crypto.randomUUID(), expectedRevision: 0, title: 'Mac offline probe', schemaVersion: 1, content: {type: 'doc', content: [{type: 'paragraph', attrs: {id: crypto.randomUUID()}, content: [{type: 'text', text: 'Written while online.'}]}]}})});
return 'put ' + put.status + ' ' + (await put.text());
"""
let read = "return document.body.innerText.includes('Mac offline probe') + ' ' + document.body.innerText.includes('Written while online.') + ' | ' + (navigator.serviceWorker.controller ? 'sw' : 'no-sw') + ' | ' + document.body.innerText.replace(/\\s+/g, ' ').slice(0, 300);"
final class D: NSObject, WKNavigationDelegate {
    var step = 0
    func webView(_ w: WKWebView, didFinish n: WKNavigation!) {
        step += 1
        let s = step
        switch s {
        case 1:
            w.callAsyncJavaScript(setup, arguments: ["password": password], in: nil, in: .page) { r in print("setup:", r); w.reload() }
        case 2:
            DispatchQueue.main.asyncAfter(deadline: .now() + 10) {
                w.callAsyncJavaScript(read, arguments: [:], in: nil, in: .page) { r in print("online:", r)
                    w.evaluateJavaScript("[...document.querySelectorAll('a,button,[role=treeitem]')].find(e => e.textContent.includes('Mac offline probe'))?.click(); 'clicked'") { _, _ in
                        DispatchQueue.main.asyncAfter(deadline: .now() + 6) {
                            w.evaluateJavaScript("document.body.innerText.includes('Written while online.')") { r, _ in print("opened:", r ?? ""); print("STOP"); fflush(stdout)
                                DispatchQueue.main.asyncAfter(deadline: .now() + 8) { w.load(URLRequest(url: origin)) } }
                        }
                    }
                }
            }
        default:
            DispatchQueue.main.asyncAfter(deadline: .now() + 8) {
                w.evaluateJavaScript("[...document.querySelectorAll('a,button,[role=treeitem]')].find(e => e.textContent.includes('Mac offline probe'))?.click(); 1") { _, _ in
                    DispatchQueue.main.asyncAfter(deadline: .now() + 4) {
                        w.callAsyncJavaScript(read, arguments: [:], in: nil, in: .page) { r in print("offline first open:", r)
                            w.evaluateJavaScript("[...document.querySelectorAll('a,button,[role=treeitem]')].find(e => e.textContent.trim() === 'Mac offline probe')?.click(); 1") { _, _ in
                                DispatchQueue.main.asyncAfter(deadline: .now() + 5) {
                                    w.callAsyncJavaScript(read, arguments: [:], in: nil, in: .page) { r in print("offline:", r); exit(0) } } } } }
                }
            }
        }
    }
    func webView(_ w: WKWebView, didFailProvisionalNavigation n: WKNavigation!, withError e: Error) { print("fail", e.localizedDescription); exit(1) }
}
let app = NSApplication.shared
let config = WKWebViewConfiguration()
config.websiteDataStore = .nonPersistent()
let w = WKWebView(frame: NSRect(x: 0, y: 0, width: 1200, height: 800), configuration: config)
let d = D()
w.navigationDelegate = d
w.load(URLRequest(url: origin))
DispatchQueue.main.asyncAfter(deadline: .now() + 90) { print("timeout"); exit(2) }
app.run()
