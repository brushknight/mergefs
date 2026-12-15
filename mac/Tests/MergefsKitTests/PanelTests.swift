import Foundation
import Testing

@testable import MergefsKit

@MainActor @Suite struct PanelTests {
    let finished = Int64(Date().timeIntervalSince1970) - 60

    @Test func showsBothStoragesTheRunningMoveAndTheLastMoves() async throws {
        let s = try Fixture.server(activity: Fixture.activity(finished: finished))
        let p = Fixture.panel(s)
        await p.refresh()
        #expect(p.trouble == nil)
        #expect(p.fast?.free == 800_000_000_000 && p.safe?.free == 31_000_000_000_000)
        #expect(p.running?.title == "C0003.MP4")
        #expect(p.progress == "62%, 3 min left")
        #expect(p.waiting == 1)
        #expect(p.symbol == "arrow.left.arrow.right.circle")
        let last = p.last()
        #expect(last.map(\.title) == ["C0002.MP4", "2026-11-20_travel"])
        #expect(last[0].detail == "on fast, \(Format.when(finished))")
        #expect(last[0].back == .slow)
        #expect(last[1].detail.hasPrefix("released, "))
        #expect(last[1].back == .fast)
        #expect(p.server?.mergedFolder.smbAddress == "smb://server/media")
    }

    @Test func cancelStopsTheRunningMove() async throws {
        let s = try Fixture.server(activity: Fixture.activity(finished: finished))
        s.on("DELETE /api/v1/activity/9", json: #"{"cancelled_group":9}"#)
        let p = Fixture.panel(s)
        await p.refresh()
        await p.cancel()
        #expect(s.requests.contains { $0.method == "DELETE" && $0.path == "/api/v1/activity/9" })
        #expect(p.failedAction == nil)
    }

    @Test func aLastMoveGoesBackTheOtherWay() async throws {
        let s = try Fixture.server(activity: Fixture.activity(finished: finished))
        s.on("POST /api/v1/moves", json: #"{"group":10,"jobs":[11],"skipped":[]}"#)
        let p = Fixture.panel(s)
        await p.refresh()
        await p.again(p.last()[0])
        let post = try #require(s.requests.first { $0.method == "POST" })
        #expect(post.json["paths"] as? [String] == ["shoot/C0002.MP4"])
        #expect(post.json["to"] as? String == "slow")
    }

    @Test func aRefusedMoveIsTroubleAndCanBeTriedAgain() async throws {
        let s = try Fixture.server()
        s.on("POST /api/v1/moves", status: 409, json: #"{"error":"not enough room on fast"}"#)
        let p = Fixture.panel(s)
        await p.refresh()
        await p.move("shoot/C0001.MP4", to: .fast)
        #expect(p.shownTrouble == .notMoved(name: "C0001.MP4", why: "not enough room on fast", path: "shoot/C0001.MP4",
                                            to: .fast))
        #expect(p.symbol == "exclamationmark.triangle")
        s.on("POST /api/v1/moves", json: #"{"jobs":[1],"skipped":[]}"#)
        await p.retry()
        #expect(s.requests.filter { $0.method == "POST" }.count == 2)
        #expect(p.shownTrouble == nil)
    }

    @Test func aFailedMoveOnTheServerIsTrouble() async throws {
        let s = try Fixture.server(activity: Fixture.failed)
        let p = Fixture.panel(s)
        await p.refresh()
        #expect(p.trouble?.title == "C0007.MP4 was not moved")
        #expect(p.trouble?.text == "No space left on safe storage")
    }

    @Test func notMounted() async throws {
        let s = try Fixture.server(health: Fixture.notMounted)
        let p = Fixture.panel(s)
        await p.refresh()
        #expect(p.trouble == .notMounted)
    }

    @Test func wrongTokenNoAnswerNotSetUp() async throws {
        let s = try StubServer()
        s.on("GET /healthz", json: Fixture.health)
        s.on("GET /api/v1/drives", status: 401, json: "{}")
        s.on("GET /api/v1/activity", status: 401, json: "{}")
        let p = Fixture.panel(s, token: "nope")
        await p.refresh()
        #expect(p.trouble == .wrongToken)

        var port: UInt16 = 0
        do { port = try StubServer().port }
        let gone = Panel(config: Config(server: "127.0.0.1:\(port)", token: "x"))
        await gone.refresh()
        #expect(gone.trouble == .noAnswer)
        #expect(gone.trouble?.text == "It tries again by itself")

        let fresh = Panel(config: Config())
        await fresh.refresh()
        #expect(fresh.trouble == .notSetUp)
    }

    @Test func looksEverySecondOnlyWhileMoving() async throws {
        let s = try Fixture.server(activity: Fixture.activity(finished: finished))
        let p = Fixture.panel(s)
        await p.refresh()
        #expect(p.nextLook == .seconds(1))
        s.on("GET /api/v1/activity", json: Fixture.idle)
        await p.refresh()
        #expect(p.nextLook == .seconds(5))
        #expect(p.running == nil && p.symbol == "externaldrive")
    }
}
