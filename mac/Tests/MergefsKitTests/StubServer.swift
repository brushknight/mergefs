import Foundation
import Network

/// A real HTTP server on 127.0.0.1 with canned answers, so the client is tested over the wire.
final class StubServer: @unchecked Sendable {
    struct Request: Sendable {
        var method: String
        var path: String
        var query: [String: String]
        var headers: [String: String]
        var body: Data

        var json: [String: Any] { (try? JSONSerialization.jsonObject(with: body)) as? [String: Any] ?? [:] }
    }

    typealias Answer = @Sendable (Request) -> (Int, String)

    private let listener: NWListener
    private let queue = DispatchQueue(label: "stub")
    private let lock = NSLock()
    private var routes: [String: Answer] = [:]
    private var seen: [Request] = []
    private(set) var port: UInt16 = 0

    var url: URL { URL(string: "http://127.0.0.1:\(port)")! }
    var requests: [Request] { lock.withLock { seen } }

    init() throws {
        let params = NWParameters.tcp
        params.requiredLocalEndpoint = NWEndpoint.hostPort(host: "127.0.0.1", port: .any)
        listener = try NWListener(using: params)
        let ready = DispatchSemaphore(value: 0)
        listener.stateUpdateHandler = { state in
            if case .ready = state { ready.signal() }
        }
        listener.newConnectionHandler = { [weak self] c in self?.serve(c) }
        listener.start(queue: queue)
        _ = ready.wait(timeout: .now() + 5)
        port = listener.port?.rawValue ?? 0
    }

    deinit { listener.cancel() }

    /// on("GET /api/v1/drives") { _ in (200, "{...}") }
    func on(_ route: String, _ answer: @escaping Answer) { lock.withLock { routes[route] = answer } }
    func on(_ route: String, status: Int = 200, json: String) { on(route) { _ in (status, json) } }

    private func serve(_ c: NWConnection) {
        c.start(queue: queue)
        read(c, Data())
    }

    private func read(_ c: NWConnection, _ buf: Data) {
        c.receive(minimumIncompleteLength: 1, maximumLength: 1 << 16) { [weak self] data, _, done, error in
            guard let self else { return }
            var buf = buf
            if let data { buf.append(data) }
            if let req = Self.parse(buf) {
                self.answer(c, req)
            } else if done || error != nil {
                c.cancel()
            } else {
                self.read(c, buf)
            }
        }
    }

    private static func parse(_ buf: Data) -> Request? {
        guard let end = buf.range(of: Data("\r\n\r\n".utf8)) else { return nil }
        let head = String(decoding: buf[..<end.lowerBound], as: UTF8.self).components(separatedBy: "\r\n")
        let first = head[0].split(separator: " ")
        guard first.count >= 2 else { return nil }
        var headers: [String: String] = [:]
        for line in head.dropFirst() {
            if let i = line.firstIndex(of: ":") {
                headers[line[..<i].lowercased()] = line[line.index(after: i)...].trimmingCharacters(in: .whitespaces)
            }
        }
        let body = buf[end.upperBound...]
        if body.count < Int(headers["content-length"] ?? "0") ?? 0 { return nil }
        let target = URLComponents(string: String(first[1]))!
        var query: [String: String] = [:]
        for q in target.queryItems ?? [] { query[q.name] = q.value ?? "" }
        return Request(method: String(first[0]), path: target.path, query: query, headers: headers, body: Data(body))
    }

    private func answer(_ c: NWConnection, _ req: Request) {
        let route = lock.withLock { () -> Answer? in
            seen.append(req)
            return routes["\(req.method) \(req.path)"]
        }
        let (status, body) = route?(req) ?? (404, #"{"error":"not found"}"#)
        let bytes = Data(body.utf8)
        var head = "HTTP/1.1 \(status) X\r\nContent-Type: application/json\r\nContent-Length: \(bytes.count)\r\n"
        head += "Connection: close\r\n\r\n"
        c.send(content: Data(head.utf8) + bytes, completion: .contentProcessed { _ in c.cancel() })
    }
}
