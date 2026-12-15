import Foundation

/// The JSON the service answers with (snake_case keys, decoded by `Client`).

public enum Location: String, Codable, Sendable {
    case fast, slow
}

public struct Drive: Codable, Sendable, Equatable {
    public var name: Location
    public var path: String
    public var total: Int64
    public var used: Int64
    public var free: Int64

    public init(name: Location, path: String, total: Int64, used: Int64, free: Int64) {
        self.name = name
        self.path = path
        self.total = total
        self.used = used
        self.free = free
    }
}

/// One move: every job a single "to fast" or "to safe" made.
public struct Move: Codable, Sendable, Equatable, Identifiable {
    public var id: Int64
    public var to: Location
    public var name: String?
    public var path: String?
    public var files: Int
    public var bytes: Int64
    public var state: String // queued, running, done, failed, partial, cancelled
    public var done: Int
    public var failed: Int
    public var cancelled: Int
    public var waiting: Int
    public var bytesDone: Int64
    public var percent: Double
    public var current: String?
    public var speed: Int64?
    public var secondsLeft: Int64?
    public var error: String?
    public var failedPath: String?
    public var createdAt: Int64
    public var finishedAt: Int64?

    public var isOpen: Bool { state == "queued" || state == "running" }
    /// "C0003.MP4", or "12 files" when several were asked for.
    public var title: String { name.flatMap { $0.isEmpty ? nil : $0 } ?? Format.count(files, "file") }
}

public struct Activity: Codable, Sendable, Equatable {
    public struct Background: Codable, Sendable, Equatable {
        public var queued: Int
        public var running: Int
    }

    public var moves: [Move]
    public var background: Background
}

public struct Health: Codable, Sendable, Equatable {
    public var ok: Bool
    public var db: Bool
    public var media: String // mounted, not mounted, not checked
    public var version: String
}

public struct Skipped: Codable, Sendable, Equatable {
    public var path: String
    public var reason: String
}

public struct MoveResult: Codable, Sendable, Equatable {
    public var group: Int64?
    public var jobs: [Int64]
    public var skipped: [Skipped]
}

/// The part of GET /api/v1/settings this app uses.
public struct ServerSettings: Codable, Sendable, Equatable {
    public struct MergedFolder: Codable, Sendable, Equatable {
        public var serverPath: String
        public var mounted: String
        public var smbAddress: String
        public var windowsAddress: String
    }

    public var mergedFolder: MergedFolder
}
