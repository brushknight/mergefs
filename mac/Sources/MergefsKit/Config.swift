import Foundation
import Security

/// Where the token is kept. The app uses the Keychain; tests use memory.
public protocol TokenStore: Sendable {
    func read() -> String
    func write(_ token: String)
}

/// A generic password in the login Keychain, service "mergefs".
public struct KeychainToken: TokenStore {
    let service: String
    let account = "token"

    public init(service: String = "mergefs") { self.service = service }

    var query: [String: Any] {
        [kSecClass as String: kSecClassGenericPassword, kSecAttrService as String: service,
         kSecAttrAccount as String: account]
    }

    public func read() -> String {
        var q = query
        q[kSecReturnData as String] = true
        q[kSecMatchLimit as String] = kSecMatchLimitOne
        var out: CFTypeRef?
        guard SecItemCopyMatching(q as CFDictionary, &out) == errSecSuccess, let d = out as? Data else { return "" }
        return String(decoding: d, as: UTF8.self)
    }

    public func write(_ token: String) {
        SecItemDelete(query as CFDictionary)
        if token.isEmpty { return }
        var q = query
        q[kSecValueData as String] = Data(token.utf8)
        q[kSecAttrAccessible as String] = kSecAttrAccessibleAfterFirstUnlock
        SecItemAdd(q as CFDictionary, nil)
    }
}

public final class MemoryToken: TokenStore, @unchecked Sendable {
    private let lock = NSLock()
    private var value: String
    public init(_ value: String = "") { self.value = value }
    public func read() -> String { lock.withLock { value } }
    public func write(_ token: String) { lock.withLock { value = token } }
}

/// The app's settings: the server's address and the token, and where the merged folder is mounted on this Mac.
public struct Config: Sendable {
    public var server: String
    public var mountPath: String
    public var token: String

    public static let serverKey = "server"
    public static let mountKey = "mountPath"

    public init(server: String = "", mountPath: String = "", token: String = "") {
        self.server = server
        self.mountPath = mountPath
        self.token = token
    }

    public static func load(_ defaults: UserDefaults = .standard, tokens: TokenStore) -> Config {
        Config(server: defaults.string(forKey: serverKey) ?? "", mountPath: defaults.string(forKey: mountKey) ?? "",
               token: tokens.read())
    }

    public func save(_ defaults: UserDefaults = .standard, tokens: TokenStore) {
        defaults.set(server, forKey: Self.serverKey)
        defaults.set(mountPath, forKey: Self.mountKey)
        tokens.write(token)
    }

    public var client: Client { Client(server: Client.address(server), token: token) }
    public var isSetUp: Bool { Client.address(server) != nil && !token.isEmpty }
}
