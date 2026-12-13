import Foundation
import Observation
import UsageCore

/// The sessions aims started that still run, read with aims sessions --json while the dashboard shows.
@MainActor @Observable
final class SessionsModel {
    private(set) var sessions: [SessionStatus] = []
    private(set) var loaded = false
    var error: String?
    /// The accounts of each tool a watched session could move to, from aims status --json.
    private(set) var accounts: [String: [AccountStatus]] = [:]
    /// Sessions (by pid) with a move being asked for.
    private(set) var moving: Set<Int> = []
    /// What the last failed move of each session said.
    private(set) var moveErrors: [Int: String] = [:]
    /// The preview build: nothing can be changed.
    let readOnly: Bool
    static let interval: Duration = .seconds(15)
    private let run: @MainActor ([String]) async throws -> Data
    private let now: @MainActor () -> Date

    init(
        readOnly: Bool = false, now: @escaping @MainActor () -> Date = Date.init,
        run: @escaping @MainActor ([String]) async throws -> Data
    ) {
        self.readOnly = readOnly
        self.now = now
        self.run = run
    }

    /// Reads the sessions now and every interval until cancelled: while the dashboard shows.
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
            do { try await Task.sleep(for: Self.interval) } catch { return }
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
        }
    }

    /// The accounts a watched session could move to: the tool's others.
    func targets(for session: SessionStatus) -> [AccountStatus] {
        guard session.isWatched else { return [] }
        return (accounts[session.tool] ?? []).filter { $0.name != session.profile }
    }

    /// Asks the session's aims to move its conversation to profile (aims move --session).
    func move(_ session: SessionStatus, to profile: String) async {
        guard !readOnly, error == nil, session.isWatched, !moving.contains(session.pid),
              sessions.contains(where: {
                  $0.pid == session.pid && $0.started == session.started && $0.tool == session.tool
                      && $0.profile == session.profile && $0.conversation == session.conversation && $0.isWatched
                      && $0.state != .moving
              }) else { return }
        moving.insert(session.pid)
        defer { moving.remove(session.pid) }
        do {
            _ = try await run(["move", "--session", String(session.pid), profile])
            moveErrors[session.pid] = nil
        } catch is CancellationError {
            return
        } catch {
            moveErrors[session.pid] = error.localizedDescription
        }
        await load()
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
