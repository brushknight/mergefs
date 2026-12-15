import Foundation

public enum ClientError: Error, Equatable {
    case notSetUp // no server address yet
    case unauthorized // the token did not work
    case noAnswer // the service did not answer
    case refused(Int, String) // it answered with an error
}

/// The service's REST API. Every button in the app is one call here; the app never touches files.
public struct Client: Sendable {
    public var server: URL?
    public var token: String
    var session: URLSession

    public init(server: URL?, token: String, session: URLSession = .shared) {
        self.server = server
        self.token = token
        self.session = session
    }

    /// "http://nas:8080", "nas:8080" or "nas" as typed: nil when it cannot be an address.
    public static func address(_ text: String) -> URL? {
        var t = text.trimmingCharacters(in: .whitespacesAndNewlines)
        if t.isEmpty { return nil }
        if !t.contains("://") { t = "http://" + t }
        while t.hasSuffix("/") { t.removeLast() }
        guard let u = URL(string: t), let scheme = u.scheme, ["http", "https"].contains(scheme), u.host != nil else {
            return nil
        }
        return u
    }

    static let decoder: JSONDecoder = {
        let d = JSONDecoder()
        d.keyDecodingStrategy = .convertFromSnakeCase
        return d
    }()

    func call<T: Decodable>(_ method: String, _ path: String, query: [URLQueryItem] = [], body: [String: Any]? = nil,
                            auth: Bool = true) async throws -> T {
        guard let server else { throw ClientError.notSetUp }
        var c = URLComponents(url: server.appending(path: path), resolvingAgainstBaseURL: false)!
        if !query.isEmpty { c.queryItems = query }
        var r = URLRequest(url: c.url!, timeoutInterval: 10)
        r.httpMethod = method
        if auth { r.setValue("Bearer \(token)", forHTTPHeaderField: "Authorization") }
        if let body {
            r.setValue("application/json", forHTTPHeaderField: "Content-Type")
            r.httpBody = try JSONSerialization.data(withJSONObject: body)
        }
        let data: Data
        let res: URLResponse
        do {
            (data, res) = try await session.data(for: r)
        } catch {
            throw ClientError.noAnswer
        }
        let status = (res as? HTTPURLResponse)?.statusCode ?? 0
        if status == 401 { throw ClientError.unauthorized }
        if status == 502 || status == 504 { throw ClientError.noAnswer }
        guard (200..<300).contains(status) else {
            let msg = (try? JSONSerialization.jsonObject(with: data) as? [String: Any])?["error"] as? String
            throw ClientError.refused(status, msg ?? HTTPURLResponse.localizedString(forStatusCode: status))
        }
        return try Self.decoder.decode(T.self, from: data)
    }

    struct Drives: Decodable { var drives: [Drive] }
    struct Ignored: Decodable {}

    public func health() async throws -> Health { try await call("GET", "/healthz", auth: false) }
    public func drives() async throws -> [Drive] { try await (call("GET", "/api/v1/drives") as Drives).drives }
    public func activity(limit: Int = 5) async throws -> Activity {
        try await call("GET", "/api/v1/activity", query: [URLQueryItem(name: "limit", value: String(limit))])
    }
    public func settings() async throws -> ServerSettings { try await call("GET", "/api/v1/settings") }

    public func move(_ paths: [String], to: Location) async throws -> MoveResult {
        try await call("POST", "/api/v1/moves", body: ["paths": paths, "to": to.rawValue])
    }

    /// Cancels every job of a move that has not finished.
    public func cancel(move id: Int64) async throws {
        let _: Ignored = try await call("DELETE", "/api/v1/activity/\(id)")
    }
}
