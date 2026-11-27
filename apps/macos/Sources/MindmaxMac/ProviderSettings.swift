import Foundation
import MindmaxCore
import Observation
import Security

/// API key storage in the macOS Keychain, one item per provider. Keys are write-only from the UI.
enum Keychain {
    static let fastRouter = "dev.mindmax.mac.fastrouter"
    static let sarvam = "dev.mindmax.mac.sarvam"
    private static let account = "api-key"

    private static func query(_ service: String) -> [String: Any] {
        [kSecClass as String: kSecClassGenericPassword, kSecAttrService as String: service, kSecAttrAccount as String: account]
    }

    static func read(_ service: String = fastRouter) -> String? {
        var q = query(service)
        q[kSecReturnData as String] = true
        q[kSecMatchLimit as String] = kSecMatchLimitOne
        var out: CFTypeRef?
        guard SecItemCopyMatching(q as CFDictionary, &out) == errSecSuccess, let data = out as? Data else { return nil }
        return String(data: data, encoding: .utf8)
    }

    static func save(_ key: String, _ service: String = fastRouter) -> Bool {
        SecItemDelete(query(service) as CFDictionary)
        var q = query(service)
        q[kSecValueData as String] = Data(key.utf8)
        q[kSecAttrAccessible as String] = kSecAttrAccessibleWhenUnlockedThisDeviceOnly
        return SecItemAdd(q as CFDictionary, nil) == errSecSuccess
    }

    static func remove(_ service: String = fastRouter) { SecItemDelete(query(service) as CFDictionary) }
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
        /// Sarvam speech-to-text with speaker labels (P4.3 parity); its own key and its own audio consent, off by default.
        var sarvam = SarvamConfig()
        var sarvamAudioConsent = false

        init() {}
        // Settings saved by older versions lack the Sarvam fields.
        init(from decoder: Decoder) throws {
            let c = try decoder.container(keyedBy: CodingKeys.self)
            config = try c.decode(FastRouterConfig.self, forKey: .config)
            audioConsent = try c.decode(Bool.self, forKey: .audioConsent)
            textConsent = try c.decode(Bool.self, forKey: .textConsent)
            sarvam = try c.decodeIfPresent(SarvamConfig.self, forKey: .sarvam) ?? SarvamConfig()
            sarvamAudioConsent = try c.decodeIfPresent(Bool.self, forKey: .sarvamAudioConsent) ?? false
        }
    }

    var stored: Stored { didSet { persist() } }
    private(set) var hasKey: Bool
    private(set) var hasSarvamKey: Bool

    init() {
        if let data = UserDefaults.standard.data(forKey: Self.defaultsKey),
           let s = try? JSONDecoder().decode(Stored.self, from: data) { stored = s } else { stored = Stored() }
        hasKey = Keychain.read() != nil
        hasSarvamKey = Keychain.read(Keychain.sarvam) != nil
    }

    func saveSarvamKey(_ key: String) -> Bool {
        let trimmed = key.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty, Keychain.save(trimmed, Keychain.sarvam) else { return false }
        hasSarvamKey = true
        return true
    }

    func removeSarvamKey() { Keychain.remove(Keychain.sarvam); hasSarvamKey = false }

    func sarvamKey() throws -> String {
        guard let key = Keychain.read(Keychain.sarvam) else { throw SarvamError.missingKey }
        return key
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
