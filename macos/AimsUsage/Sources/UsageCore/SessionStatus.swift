import Foundation

/// The sessions aims started that still run, as aims sessions --json reports them.
public struct SessionsReport: Decodable, Sendable, Equatable {
    public let generatedAt: Date?
    public let sessions: [SessionStatus]

    public init(generatedAt: Date?, sessions: [SessionStatus]) {
        self.generatedAt = generatedAt
        self.sessions = sessions
    }

    public static func decode(_ data: Data) throws -> Self { try aimsDecoder().decode(Self.self, from: data) }

    private enum CodingKeys: String, CodingKey { case generatedAt, sessions }

    public init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        generatedAt = try? c.decodeIfPresent(Date.self, forKey: .generatedAt)
        // One record an older or newer aims wrote differently does not hide the others.
        let rows = try c.decodeIfPresent([Lenient<SessionStatus>].self, forKey: .sessions) ?? []
        sessions = rows.compactMap(\.value)
    }

    /// The report with every time moved so that generatedAt is now: a fixture reads as fresh.
    public func rebased(to now: Date) -> Self {
        guard let generatedAt else { return self }
        let offset = now.timeIntervalSince(generatedAt)
        return Self(generatedAt: now, sessions: sessions.map { $0.shifted(by: offset) })
    }
}

/// One open session. Every field but pid may be missing.
public struct SessionStatus: Decodable, Identifiable, Sendable, Equatable {
    public enum Mode: Sendable, Equatable {
        case watched, pinned, unwatched, other(String)
        init(_ raw: String?) {
            switch raw {
            case "watched": self = .watched
            case "pinned": self = .pinned
            case "unwatched", nil: self = .unwatched
            case let raw?: self = .other(raw)
            }
        }
    }

    public enum State: Sendable, Equatable {
        case running, idle, waiting, moving, other(String)
        init?(_ raw: String?) {
            switch raw {
            case nil, "": return nil
            case "running": self = .running
            case "idle": self = .idle
            case "waiting": self = .waiting
            case "moving": self = .moving
            case let raw?: self = .other(raw)
            }
        }
    }

    public struct Waiting: Decodable, Sendable, Equatable {
        public let on: String
        public let at: Date?

        public init(on: String, at: Date?) {
            self.on = on
            self.at = at
        }
    }

    public struct Moving: Decodable, Sendable, Equatable {
        public let to: String
        /// asked, hold or limit.
        public let why: String?
        /// The tool, when that changes too. to can then be empty: its own login.
        public let tool: String?
        /// The folder, when that changes too.
        public let dir: String?

        public init(to: String, why: String?, tool: String? = nil, dir: String? = nil) {
            self.to = to
            self.why = why
            self.tool = tool
            self.dir = dir
        }
    }

    public let pid: Int
    public let tool: String
    public let profile: String
    public let mode: Mode
    public let dir: String?
    public let started: Date?
    public let lastActivity: Date?
    /// Known for watched sessions only.
    public let state: State?
    public let stateSince: Date?
    public let waiting: Waiting?
    public let moving: Moving?
    /// The tool's id of the conversation, once known.
    public let conversation: String?
    /// Its aims can go on with the conversation in another folder.
    public let canChangeFolder: Bool
    /// Its aims can go on with the conversation in another tool.
    public let canChangeTool: Bool

    public var id: Int { pid }
    /// aims moves the session between accounts, and aims move --session can.
    public var isWatched: Bool { mode == .watched }

    public init(
        pid: Int, tool: String, profile: String, mode: Mode, dir: String? = nil, started: Date? = nil,
        lastActivity: Date? = nil, state: State? = nil, stateSince: Date? = nil, waiting: Waiting? = nil,
        moving: Moving? = nil, conversation: String? = nil, canChangeFolder: Bool = false, canChangeTool: Bool = false
    ) {
        self.pid = pid
        self.tool = tool
        self.profile = profile
        self.mode = mode
        self.dir = dir
        self.started = started
        self.lastActivity = lastActivity
        self.state = state
        self.stateSince = stateSince
        self.waiting = waiting
        self.moving = moving
        self.conversation = conversation
        self.canChangeFolder = canChangeFolder
        self.canChangeTool = canChangeTool
    }

    private enum CodingKeys: String, CodingKey {
        case pid, tool, profile, mode, dir, started, lastActivity, state, stateSince, waiting, moving, conversation
        case canChangeFolder, canChangeTool
    }

    public init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        pid = try c.decode(Int.self, forKey: .pid)
        tool = (try? c.decodeIfPresent(String.self, forKey: .tool)) ?? ""
        profile = (try? c.decodeIfPresent(String.self, forKey: .profile)) ?? ""
        mode = Mode((try? c.decodeIfPresent(String.self, forKey: .mode)) ?? nil)
        dir = try? c.decodeIfPresent(String.self, forKey: .dir)
        started = try? c.decodeIfPresent(Date.self, forKey: .started)
        lastActivity = try? c.decodeIfPresent(Date.self, forKey: .lastActivity)
        state = State((try? c.decodeIfPresent(String.self, forKey: .state)) ?? nil)
        stateSince = try? c.decodeIfPresent(Date.self, forKey: .stateSince)
        waiting = try? c.decodeIfPresent(Waiting.self, forKey: .waiting)
        moving = try? c.decodeIfPresent(Moving.self, forKey: .moving)
        conversation = try? c.decodeIfPresent(String.self, forKey: .conversation)
        canChangeFolder = ((try? c.decodeIfPresent(Bool.self, forKey: .canChangeFolder)) ?? nil) ?? false
        canChangeTool = ((try? c.decodeIfPresent(Bool.self, forKey: .canChangeTool)) ?? nil) ?? false
    }

    func shifted(by offset: TimeInterval) -> Self {
        Self(
            pid: pid, tool: tool, profile: profile, mode: mode, dir: dir, started: started?.addingTimeInterval(offset),
            lastActivity: lastActivity?.addingTimeInterval(offset), state: state,
            stateSince: stateSince?.addingTimeInterval(offset),
            waiting: waiting.map { Waiting(on: $0.on, at: $0.at?.addingTimeInterval(offset)) }, moving: moving,
            conversation: conversation, canChangeFolder: canChangeFolder, canChangeTool: canChangeTool)
    }

    /// The command that resumes this conversation through aims in its folder, when its id is known and safe to paste.
    public var resumeCommand: String? {
        guard let conversation, Self.safeID(conversation) else { return nil }
        let command: String
        switch tool {
        case "claude": command = "aims claude --resume \(conversation)"
        case "codex": command = "aims codex resume \(conversation)"
        default: return nil
        }
        guard let dir, dir.hasPrefix("/"), !Shell.hasControls(dir) else { return command }
        return "cd \(Shell.quote(dir)) && \(command)"
    }

    static func safeID(_ id: String) -> Bool {
        !id.isEmpty && id.count <= 128 && !id.hasPrefix("-")
            && id.unicodeScalars.allSatisfy {
                ($0.isASCII && CharacterSet.alphanumerics.contains($0)) || "-_.".unicodeScalars.contains($0)
            }
    }

    /// The folder with the home folder as ~.
    public static func abbreviatedPath(_ path: String, home: String) -> String {
        let home = home.hasSuffix("/") ? String(home.dropLast()) : home
        guard !home.isEmpty else { return path }
        if path == home { return "~" }
        if path.hasPrefix(home + "/") { return "~" + path.dropFirst(home.count) }
        return path
    }

    /// "started 2h · active 3m ago".
    public func timing(now: Date) -> String? {
        var parts: [String] = []
        if let started { parts.append("started \(Self.duration(now.timeIntervalSince(started)))") }
        // Only activity after the start says something: unwatched sessions report none.
        if let lastActivity, started.map({ lastActivity.timeIntervalSince($0) >= 60 }) ?? true {
            let idle = now.timeIntervalSince(lastActivity)
            parts.append(idle < 60 ? "active now" : "active \(Self.duration(idle)) ago")
        }
        return parts.isEmpty ? nil : parts.joined(separator: " · ")
    }

    /// A short duration, as aims prints one: 45s is "now", then 3m, 2h, 1h30m, 3d.
    public static func duration(_ seconds: TimeInterval) -> String {
        guard seconds >= 30 else { return "now" }
        let minutes = Int((seconds + 30) / 60)
        switch minutes {
        case ..<60: return "\(max(minutes, 1))m"
        case ..<(48 * 60): return minutes % 60 == 0 ? "\(minutes / 60)h" : "\(minutes / 60)h\(minutes % 60)m"
        default: return "\((minutes + 12 * 60) / (24 * 60))d"
        }
    }
}

/// Decodes a value or nil, so one bad element does not fail the list.
private struct Lenient<T: Decodable & Sendable>: Decodable, Sendable {
    let value: T?

    init(from decoder: any Decoder) throws { value = try? T(from: decoder) }
}
