import Foundation
import Observation
import UsageCore

/// Where a conversation can go on: on another account of its tool, or in another tool.
enum MoveTarget: Equatable {
    case account(String)
    case tool(OnwardTools.State)

    /// "work", or "Codex on work".
    var title: String {
        switch self {
        case .account(let name): name
        case .tool(let tool): tool.place
        }
    }

    /// What aims move takes.
    var argument: String {
        switch self {
        case .account(let name): name
        case .tool(let tool): tool.target
        }
    }
}

/// The sessions aims started that still run, read with aims sessions --json while the dashboard shows.
@MainActor @Observable
final class SessionsModel {
    private(set) var sessions: [SessionStatus] = []
    private(set) var loaded = false
    var error: String?
    /// The accounts of each tool a watched session could move to, from aims status --json.
    private(set) var accounts: [String: [AccountStatus]] = [:]
    /// The tools a conversation could go on in; empty from an aims that cannot.
    private(set) var tools: [OnwardTools.State] = []
    /// Sessions (by pid) with a move being asked for.
    private(set) var moving: Set<Int> = []
    /// What the last failed move of each session said.
    private(set) var moveErrors: [Int: String] = [:]
    /// The preview build: nothing can be changed.
    let readOnly: Bool
    static let interval: Duration = .seconds(15)
    private let run: @MainActor ([String]) async throws -> Data
    private let now: @MainActor () -> Date
    /// How long to wait between two looks at a session that is to move.
    private let pause: Duration

    init(
        readOnly: Bool = false, now: @escaping @MainActor () -> Date = Date.init, pause: Duration = .seconds(1),
        run: @escaping @MainActor ([String]) async throws -> Data
    ) {
        self.readOnly = readOnly
        self.now = now
        self.pause = pause
        self.run = run
    }

    /// Reads the sessions now and every interval until cancelled: while the dashboard shows. One on the move is
    /// looked at again sooner.
    func watch(refresh: @MainActor () async -> Void = {}) async {
        var first = true
        var recentlyRunning = false
        while !Task.isCancelled {
            await load(accounts: first)
            let running = sessions.contains { $0.isWatched && $0.state == .running }
            if !Task.isCancelled && (running || recentlyRunning || first && sessions.contains(where: \.isWatched)) {
                await refresh()
            }
            recentlyRunning = running
            first = false
            let moves = sessions.contains { $0.state == .moving }
            do { try await Task.sleep(for: moves ? pause : Self.interval) } catch { return }
        }
    }

    /// Reads the sessions; with accounts, also where watched ones could move.
    func load(accounts loadAccounts: Bool = false) async {
        do {
            let report = try SessionsReport.decode(try await run(["sessions", "--json"]))
            sessions = readOnly ? report.rebased(to: now()).sessions : report.sessions
            error = nil
            let live = Set(sessions.map(\.pid))
            moveErrors = moveErrors.filter { live.contains($0.key) }
        } catch is CancellationError {
            return
        } catch {
            self.error = error.localizedDescription
        }
        loaded = true
        if (loadAccounts || accounts.isEmpty) && sessions.contains(where: \.isWatched) {
            if let tools = try? ToolAccounts.decode(try await run(["status", "--json"])) {
                accounts = Dictionary(tools.map { ($0.tool, $0.profiles) }, uniquingKeysWith: { first, _ in first })
            }
            if sessions.contains(where: \.canChangeTool),
               let onward = try? OnwardTools.decode(try await run(AccountCommand.onwardTools)) {
                tools = onward.states.filter(\.installed)
            }
        }
    }

    /// The accounts a watched session could move to: the tool's others.
    func targets(for session: SessionStatus) -> [AccountStatus] {
        guard session.isWatched else { return [] }
        return (accounts[session.tool] ?? []).filter { $0.name != session.profile }
    }

    /// The other tools a watched session's conversation could go on in.
    func otherTools(for session: SessionStatus) -> [OnwardTools.State] {
        guard session.isWatched, session.canChangeTool else { return [] }
        return tools.filter { $0.id != session.tool }
    }

    /// Asks the session's aims to go on with its conversation elsewhere (aims move --session).
    func move(_ session: SessionStatus, to target: MoveTarget) async {
        guard canMove(session) else { return }
        await request(session, ["--session", String(session.pid), target.argument])
    }

    func canChangeFolder(of session: SessionStatus) -> Bool { session.canChangeFolder && canMove(session) }

    /// What changes when the conversation goes on in folder. nil when it cannot: moveErrors says why.
    func preview(_ session: SessionStatus, in folder: String) async -> FolderMove? {
        guard canChangeFolder(of: session) else { return nil }
        moving.insert(session.pid)
        defer { moving.remove(session.pid) }
        guard let data = await ask(session, [String(session.pid), folder, "--check", "--json"]) else { return nil }
        do {
            return try FolderMove.decode(data)
        } catch {
            moveErrors[session.pid] = error.localizedDescription
            return nil
        }
    }

    /// Asks the session's aims to go on in another folder, and copies the notes picked from its preview.
    func move(_ session: SessionStatus, by change: FolderMove, copying notes: [String]) async {
        guard canChangeFolder(of: session) else { return }
        await request(session, [String(session.pid), change.to, "--json"] + FolderMove.arguments(copying: notes))
    }

    /// Whether the session is still the one shown and aims can restart it now.
    private func canMove(_ session: SessionStatus) -> Bool {
        !readOnly && error == nil && session.isWatched && !moving.contains(session.pid)
            && sessions.contains {
                $0.pid == session.pid && $0.started == session.started && $0.tool == session.tool
                    && $0.profile == session.profile && $0.conversation == session.conversation && $0.isWatched
                    && $0.state != .moving
            }
    }

    /// Asks for a move, then looks until the session has moved. An idle one takes a few seconds.
    private func request(_ session: SessionStatus, _ arguments: [String]) async {
        moving.insert(session.pid)
        defer { moving.remove(session.pid) }
        guard await ask(session, arguments) != nil else { return await load() }
        for _ in 0..<10 {
            await load()
            guard let current = sessions.first(where: { $0.pid == session.pid }),
                  current.state == .moving
                    || current.tool == session.tool && current.profile == session.profile && current.dir == session.dir,
                  (try? await Task.sleep(for: pause)) != nil else { return }
        }
    }

    private func ask(_ session: SessionStatus, _ arguments: [String]) async -> Data? {
        do {
            let data = try await run(["move"] + arguments)
            moveErrors[session.pid] = nil
            return data
        } catch is CancellationError {
            return nil
        } catch {
            moveErrors[session.pid] = error.localizedDescription
            return nil
        }
    }
}

extension SessionsModel {
    /// Reads a fixture instead of aims: the preview build's sessions, which read as fresh.
    static func preview(sessions: URL, status: URL?) -> SessionsModel {
        SessionsModel(readOnly: true) { arguments in
            switch arguments.first {
            case "sessions": return try Data(contentsOf: sessions)
            case "status":
                guard let status else { throw CocoaError(.featureUnsupported) }
                return try Data(contentsOf: status)
            default: throw CocoaError(.featureUnsupported)
            }
        }
    }
}
