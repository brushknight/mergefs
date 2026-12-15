import Foundation
import Testing

@testable import MergefsKit

@Suite struct ClientTests {
    @Test func sendsTheTokenAndReadsDrives() async throws {
        let s = try Fixture.server()
        let drives = try await Client(server: s.url, token: "t0ken").drives()
        #expect(drives.count == 2)
        #expect(drives[0] == Drive(name: .fast, path: "/srv/fast", total: 2_000_000_000_000, used: 1_200_000_000_000,
                                   free: 800_000_000_000))
        #expect(s.requests.last?.headers["authorization"] == "Bearer t0ken")
    }

    @Test func healthNeedsNoToken() async throws {
        let s = try Fixture.server()
        let h = try await Client(server: s.url, token: "").health()
        #expect(h.media == "mounted")
        #expect(s.requests.last?.headers["authorization"] == nil)
    }

    @Test func aWrongTokenIsUnauthorized() async throws {
        let s = try StubServer()
        s.on("GET /api/v1/drives", status: 401, json: #"{"error":"unauthorized"}"#)
        await #expect(throws: ClientError.unauthorized) { try await Client(server: s.url, token: "x").drives() }
    }

    @Test func aRefusalKeepsTheServicesWords() async throws {
        let s = try StubServer()
        s.on("POST /api/v1/moves", status: 409, json: #"{"error":"not enough room on fast"}"#)
        await #expect(throws: ClientError.refused(409, "not enough room on fast")) {
            try await Client(server: s.url, token: "x").move(["a"], to: .fast)
        }
    }

    @Test func nobodyListeningIsNoAnswer() async throws {
        var port: UInt16 = 0
        do { port = try StubServer().port } // started and gone: nothing listens there now
        let c = Client(server: URL(string: "http://127.0.0.1:\(port)")!, token: "x")
        await #expect(throws: ClientError.noAnswer) { try await c.drives() }
    }

    @Test func movePostsPathsAndDirection() async throws {
        let s = try StubServer()
        s.on("POST /api/v1/moves", json: #"{"group":4,"jobs":[1,2],"skipped":[]}"#)
        let r = try await Client(server: s.url, token: "x").move(["shoot/C0002.MP4"], to: .slow)
        #expect(r.group == 4 && r.jobs == [1, 2])
        let body = try #require(s.requests.last).json
        #expect(body["paths"] as? [String] == ["shoot/C0002.MP4"])
        #expect(body["to"] as? String == "slow")
    }

    @Test func cancelDeletesTheMove() async throws {
        let s = try StubServer()
        s.on("DELETE /api/v1/activity/9", json: #"{"cancelled_group":9}"#)
        try await Client(server: s.url, token: "x").cancel(move: 9)
        #expect(s.requests.last?.method == "DELETE")
        #expect(s.requests.last?.path == "/api/v1/activity/9")
    }

    @Test func addressesAsTyped() {
        #expect(Client.address("server:8080")?.absoluteString == "http://server:8080")
        #expect(Client.address(" https://server/ ")?.absoluteString == "https://server")
        #expect(Client.address("") == nil)
        #expect(Client.address("ftp://server") == nil)
    }
}

@Suite struct FormatTests {
    @Test func sizes() {
        #expect(Format.size(800_000_000_000) == "800 GB")
        #expect(Format.size(1_200_000_000_000) == "1.2 TB")
        #expect(Format.size(31_000_000_000_000) == "31 TB")
        #expect(Format.size(512) == "512 B")
    }

    @Test func timeLeftAndCounts() {
        #expect(Format.timeLeft(40) == "40 s left")
        #expect(Format.timeLeft(180) == "3 min left")
        #expect(Format.timeLeft(7800) == "2 h 10 min left")
        #expect(Format.count(1, "file") == "1 file")
        #expect(Format.count(8306, "file") == "8,306 files")
    }

    @Test func whenTodayOrNot() {
        let cal = Calendar.current
        let now = cal.date(from: DateComponents(year: 2026, month: 12, day: 14, hour: 12))!
        let today = Int64(cal.date(from: DateComponents(year: 2026, month: 12, day: 14, hour: 11, minute: 38))!
            .timeIntervalSince1970)
        let before = Int64(cal.date(from: DateComponents(year: 2026, month: 12, day: 13, hour: 11, minute: 41))!
            .timeIntervalSince1970)
        #expect(Format.when(today, now: now) == "11:38")
        #expect(Format.when(before, now: now) == "13 Dec, 11:41")
    }
}

@Suite struct ConfigTests {
    @Test func tokenGoesToTheStoreTheRestToDefaults() throws {
        let d = try #require(UserDefaults(suiteName: "mergefs-test-\(UUID())"))
        let tokens = MemoryToken()
        Config(server: "server:8080", mountPath: "/Volumes/media", token: "s3cret").save(d, tokens: tokens)
        #expect(d.string(forKey: Config.serverKey) == "server:8080")
        #expect(d.dictionaryRepresentation().values.contains { ($0 as? String) == "s3cret" } == false)
        let back = Config.load(d, tokens: tokens)
        #expect(back.token == "s3cret" && back.mountPath == "/Volumes/media" && back.isSetUp)
        #expect(!Config(server: "server", token: "").isSetUp)
    }
}
