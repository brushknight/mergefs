import Foundation
import Observation

/// Something to fix, shown above the moves and on the menu-bar icon.
public enum Trouble: Equatable, Sendable {
    case notSetUp
    case wrongToken
    case noAnswer
    case notMounted
    case notMoved(name: String, why: String, path: String?, to: Location)

    public var title: String {
        switch self {
        case .notSetUp: "Not set up yet"
        case .wrongToken: "That token did not work"
        case .noAnswer: "No answer from mergefs"
        case .notMounted: "Merged folder not mounted"
        case let .notMoved(name, _, _, _): "\(name) was not moved"
        }
    }

    public var text: String {
        switch self {
        case .notSetUp: "Add the server and its token in Settings"
        case .wrongToken: "Check it in Settings"
        case .noAnswer: "It tries again by itself"
        case .notMounted: "Your files are still on both storages"
        case let .notMoved(_, why, _, _): why
        }
    }
}

/// A finished move as the panel lists it: "C0002.MP4 / on fast, 11:38 / To safe".
public struct LastMove: Equatable, Sendable, Identifiable {
    public var id: Int64
    public var title: String
    public var detail: String
    public var path: String?
    public var back: Location? // the button: move it the other way
}

/// What the menu-bar panel shows, and its buttons. The views only read this.
@MainActor @Observable
public final class Panel {
    public private(set) var drives: [Drive] = []
    public private(set) var moves: [Move] = []
    public private(set) var background = Activity.Background(queued: 0, running: 0)
    public private(set) var health: Health?
    public private(set) var server: ServerSettings?
    public private(set) var trouble: Trouble?
    public private(set) var failedAction: Trouble?
    public var config: Config

    public init(config: Config) { self.config = config }

    var client: Client { config.client }

    public var fast: Drive? { drives.first { $0.name == .fast } }
    public var safe: Drive? { drives.first { $0.name == .slow } }

    /// The move running now, or the next one.
    public var running: Move? { moves.first { $0.state == "running" } ?? moves.first { $0.state == "queued" } }

    public var waiting: Int {
        guard let now = running else { return 0 }
        return moves.filter { $0.id != now.id && $0.isOpen }.count + now.waiting
    }

    /// "62%, 3 min left"
    public var progress: String {
        guard let m = running else { return "" }
        if m.state == "queued" { return "Next" }
        let p = "\(Int(m.percent.rounded(.down)))%"
        return m.secondsLeft.map { "\(p), \(Format.timeLeft($0))" } ?? p
    }

    public func last(_ n: Int = 3, now: Date = Date()) -> [LastMove] {
        moves.filter { !$0.isOpen }.prefix(n).map { m in
            let at = m.finishedAt.map { Format.when($0, now: now) } ?? ""
            let what: String = switch m.state {
            case "done": m.to == .fast ? "on fast" : "released"
            case "cancelled": "cancelled"
            case "partial": "\(Format.count(m.done, "file")) of \(m.files) moved"
            default: "not moved"
            }
            let back: Location? = m.state == "done" && m.path != nil ? (m.to == .fast ? .slow : .fast) : nil
            return LastMove(id: m.id, title: m.title, detail: at.isEmpty ? what : "\(what), \(at)", path: m.path, back: back)
        }
    }

    /// The first thing to fix: an action that just failed, then the service, then the last move.
    public var shownTrouble: Trouble? { failedAction ?? trouble }

    /// The menu-bar icon's look.
    public var symbol: String {
        if shownTrouble != nil { return "exclamationmark.triangle" }
        if running != nil { return "arrow.left.arrow.right.circle" }
        return "externaldrive"
    }

    public func refresh() async {
        guard config.isSetUp else {
            trouble = .notSetUp
            return
        }
        do {
            let h = try await client.health()
            health = h
            async let d = client.drives()
            async let a = client.activity(limit: 10)
            let (drives, activity) = try await (d, a)
            self.drives = drives
            moves = activity.moves
            background = activity.background
            if server == nil { server = try? await client.settings() }
            if h.media == "not mounted" {
                trouble = .notMounted
            } else if let m = moves.first, m.state == "failed" {
                let path = m.failedPath ?? m.path
                trouble = .notMoved(name: path.map { ($0 as NSString).lastPathComponent } ?? m.title,
                                    why: m.error ?? "", path: path, to: m.to)
            } else {
                trouble = nil
            }
        } catch ClientError.unauthorized {
            trouble = .wrongToken
        } catch ClientError.notSetUp {
            trouble = .notSetUp
        } catch {
            trouble = .noAnswer
        }
    }

    /// How long to wait before the next look: every second while a move runs.
    public var nextLook: Duration { running != nil ? .seconds(1) : .seconds(5) }

    public func cancel() async {
        guard let m = running else { return }
        await act(m.title, path: nil, to: m.to) { try await self.client.cancel(move: m.id) }
    }

    public func move(_ path: String, to: Location) async {
        let name = (path as NSString).lastPathComponent
        await act(name, path: path, to: to) { _ = try await self.client.move([path], to: to) }
    }

    public func again(_ last: LastMove) async {
        guard let path = last.path, let to = last.back else { return }
        await move(path, to: to)
    }

    /// Try again, for a move that failed.
    public func retry() async {
        guard case let .notMoved(_, _, path?, to) = shownTrouble else { return }
        failedAction = nil
        await move(path, to: to)
    }

    func act(_ name: String, path: String?, to: Location, _ run: @escaping () async throws -> Void) async {
        do {
            try await run()
            failedAction = nil
        } catch let ClientError.refused(_, why) {
            failedAction = .notMoved(name: name, why: why, path: path, to: to)
        } catch ClientError.unauthorized {
            failedAction = .wrongToken
        } catch {
            failedAction = .noAnswer
        }
        await refresh()
    }

    /// Keeps looking until the task is cancelled.
    public func follow() async {
        while !Task.isCancelled {
            await refresh()
            try? await Task.sleep(for: nextLook)
        }
    }

    public func applied(_ c: Config) {
        config = c
        server = nil
        failedAction = nil
    }
}
