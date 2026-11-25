import Foundation

/// Parsing for the Mindmax server address the user types into the native app.
public enum ServerURL {
    /// Returns the server origin (scheme, host, optional port) or nil if unusable.
    /// A missing scheme defaults to http for loopback and https otherwise. Plain
    /// http is accepted only for loopback, matching the server's own rule.
    public static func parse(_ input: String) -> URL? {
        let trimmed = input.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else { return nil }
        let withScheme = trimmed.contains("://") ? trimmed : (looksLoopback(trimmed) ? "http://" : "https://") + trimmed
        guard var parts = URLComponents(string: withScheme), let scheme = parts.scheme?.lowercased(),
              scheme == "http" || scheme == "https", let host = parts.host, !host.isEmpty,
              parts.user == nil, parts.password == nil else { return nil }
        if scheme == "http", !isLoopback(host) { return nil }
        parts.scheme = scheme
        parts.path = ""
        parts.query = nil
        parts.fragment = nil
        return parts.url
    }

    public static func isLoopback(_ host: String) -> Bool {
        ["localhost", "127.0.0.1", "::1", "[::1]"].contains(host.lowercased()) || host.lowercased().hasSuffix(".localhost")
    }

    public static func sameOrigin(_ a: URL, _ b: URL) -> Bool {
        a.scheme?.lowercased() == b.scheme?.lowercased() && a.host?.lowercased() == b.host?.lowercased()
            && (a.port ?? defaultPort(a)) == (b.port ?? defaultPort(b))
    }

    /// Whether the web view may load `url` itself: the configured origin (any path, query or
    /// fragment, so in-page links such as `#note=<id>` stay in the app) plus the inert schemes the
    /// web app uses for generated files. Everything else is handed off or refused.
    public static func allowsInApp(_ url: URL, origin: URL) -> Bool {
        ["about", "blob", "data"].contains(url.scheme?.lowercased() ?? "") || sameOrigin(url, origin)
    }

    private static func defaultPort(_ u: URL) -> Int { u.scheme?.lowercased() == "https" ? 443 : 80 }

    private static func looksLoopback(_ s: String) -> Bool {
        let host = s.split(separator: "/").first.map(String.init) ?? s
        let bare = host.hasPrefix("[") ? String(host.prefix { $0 != "]" }) + "]" : String(host.split(separator: ":").first ?? "")
        return isLoopback(bare)
    }
}
