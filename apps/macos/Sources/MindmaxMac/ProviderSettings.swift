import Foundation
import MindmaxCore
import Observation
import Security

/// API key storage in the macOS Keychain. The key is write-only from the UI.
enum Keychain {
    private static let service = "dev.mindmax.mac.fastrouter"
    private static let account = "api-key"

    private static var query: [String: Any] {
        [kSecClass as String: kSecClassGenericPassword, kSecAttrService as String: service, kSecAttrAccount as String: account]
    }

    static func read() -> String? {
        var q = query
        q[kSecReturnData as String] = true
        q[kSecMatchLimit as String] = kSecMatchLimitOne
        var out: CFTypeRef?
        guard SecItemCopyMatching(q as CFDictionary, &out) == errSecSuccess, let data = out as? Data else { return nil }
        return String(data: data, encoding: .utf8)
    }

    static func save(_ key: String) -> Bool {
        SecItemDelete(query as CFDictionary)
        var q = query
        q[kSecValueData as String] = Data(key.utf8)
        q[kSecAttrAccessible as String] = kSecAttrAccessibleWhenUnlockedThisDeviceOnly
        return SecItemAdd(q as CFDictionary, nil) == errSecSuccess
    }

    static func remove() { SecItemDelete(query as CFDictionary) }
}

/// Non-secret configuration and consent. Both consent flags default to off and
/// are independent: text permission never implies audio permission.
@MainActor @Observable
final class ProviderSettings {
    private static let defaultsKey = "mindmax.providerSettings.v1"

    struct Stored: Codable {
        var config = FastRouterConfig()
        var audioConsent = false
        var textConsent = false
    }

    var stored: Stored { didSet { persist() } }
    private(set) var hasKey: Bool

    init() {
        if let data = UserDefaults.standard.data(forKey: Self.defaultsKey),
           let s = try? JSONDecoder().decode(Stored.self, from: data) { stored = s } else { stored = Stored() }
        hasKey = Keychain.read() != nil
    }

    func saveKey(_ key: String) -> Bool {
        let trimmed = key.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty, Keychain.save(trimmed) else { return false }
        hasKey = true
        return true
    }

    func removeKey() { Keychain.remove(); hasKey = false }

    func client() throws -> FastRouterClient {
        guard let key = Keychain.read() else { throw FastRouterError.missingKey }
        return FastRouterClient(config: stored.config, apiKey: key)
    }

    private func persist() {
        if let data = try? JSONEncoder().encode(stored) { UserDefaults.standard.set(data, forKey: Self.defaultsKey) }
    }
}
