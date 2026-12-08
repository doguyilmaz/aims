import Foundation
import Observation
import UsageCore

/// The accounts aims manages, read with aims status --json.
@MainActor @Observable
final class AccountsModel {
    private(set) var tools: [ToolAccounts] = []
    private(set) var loaded = false
    /// The thresholds of every account; nil from a CLI without aims failover threshold --json.
    private(set) var globalThresholds: FailoverThresholds?
    /// Accounts, providers or global limits with a command running.
    private(set) var changing: Set<String> = []
    /// What the last failed change of each account (or Self.global) said.
    private(set) var changeErrors: [String: String] = [:]
    private var verifiedAccounts: [String: AccountStatus] = [:]
    @ObservationIgnored private var loadSequence = 0
    @ObservationIgnored private var appliedLoad = 0
    var error: String?
    /// The preview build: nothing can be changed.
    let readOnly: Bool
    private let run: @MainActor ([String]) async throws -> Data

    static let global = "every account"

    init(readOnly: Bool = false, run: @escaping @MainActor ([String]) async throws -> Data) {
        self.readOnly = readOnly
        self.run = run
    }

    func load() async {
        loadSequence += 1
        let sequence = loadSequence
        do {
            let fresh = try ToolAccounts.decode(try await run(["status", "--json"])).filter {
                $0.installed || !$0.profiles.isEmpty
            }
            let thresholds = try? FailoverThresholds.decode(try await run(["failover", "threshold", "--json"]))
            try Task.checkCancellation()
            guard sequence > appliedLoad else { return }
            appliedLoad = sequence
            tools = fresh
            globalThresholds = thresholds
            error = nil
            loaded = true
            let current = fresh.flatMap { tool in tool.profiles.map { (key(tool.tool, $0.name), $0) } }
            let byKey = Dictionary(uniqueKeysWithValues: current)
            verifiedAccounts = verifiedAccounts.filter { key, verified in
                byKey[key].map { sameLogin(verified, $0) } ?? false
            }
        } catch is CancellationError {
        } catch {
            guard sequence > appliedLoad else { return }
            appliedLoad = sequence
            self.error = error.localizedDescription
            loaded = true
        }
    }

    func key(_ tool: String, _ name: String) -> String { "\(tool)/\(name)" }

    func isBusy(_ tool: String, _ name: String? = nil) -> Bool {
        if let name { return changing.contains(tool) || changing.contains(key(tool, name)) }
        return changing.contains(tool) || changing.contains { $0.hasPrefix(tool + "/") }
    }

    func verification(_ tool: String, _ account: AccountStatus) -> VerifiedAccount? {
        if let verified = verifiedAccounts[key(tool, account.name)], sameLogin(verified, account) {
            return verified.verified
        }
        return account.verified
    }

    func verify(_ tool: String) async {
        guard !isBusy(tool) else { return }
        changing.insert(tool)
        defer { changing.remove(tool) }
        do {
            let fresh = try ToolAccounts.decode(try await run(AccountCommand.verify(tool)))
            if let verified = fresh.first(where: { $0.tool == tool }) {
                for account in verified.profiles { verifiedAccounts[key(tool, account.name)] = account }
            }
            changeErrors[tool] = nil
        } catch is CancellationError {
        } catch {
            changeErrors[tool] = error.localizedDescription
        }
    }

    func use(_ tool: String, _ name: String) async {
        guard !isBusy(tool) else { return }
        await change(tool, AccountCommand.makeDefault(tool, name))
    }

    func setInRotation(_ tool: String, _ name: String, _ resume: Bool) async {
        guard !isBusy(tool, name) else { return }
        await change(key(tool, name), AccountCommand.rotation(tool, name, resume: resume))
    }

    func clear(_ tool: String, _ name: String) async {
        guard !isBusy(tool, name) else { return }
        await change(key(tool, name), AccountCommand.clear(tool, name))
    }

    func logout(_ tool: String, _ name: String) async {
        guard !isBusy(tool, name) else { return }
        let key = key(tool, name)
        await change(key, AccountCommand.logout(tool, name), invalidatesLogin: true)
    }

    func setThreshold(_ tool: String, _ name: String, _ window: ThresholdWindow, _ percent: Int) async {
        guard !isBusy(tool, name) else { return }
        await change(key(tool, name), AccountCommand.threshold(window, percent, account: [tool, name]))
    }

    func useGlobalThresholds(_ tool: String, _ name: String) async {
        guard !isBusy(tool, name) else { return }
        await change(key(tool, name), AccountCommand.resetThresholds(tool, name))
    }

    func setStrategy(_ tool: String, _ strategy: String) async {
        guard !isBusy(tool) else { return }
        await change(tool, AccountCommand.strategy(tool, strategy))
    }

    func setOrder(_ tool: String, _ names: [String]) async {
        guard !isBusy(tool) else { return }
        await change(tool, AccountCommand.order(tool, names))
    }

    func setGlobalThreshold(_ window: ThresholdWindow, _ percent: Int) async {
        await change(Self.global, AccountCommand.threshold(window, percent))
    }

    private func change(_ key: String, _ arguments: [String], invalidatesLogin: Bool = false) async {
        guard !readOnly, !changing.contains(key) else { return }
        changing.insert(key)
        defer { changing.remove(key) }
        do {
            _ = try await run(arguments)
            if invalidatesLogin { verifiedAccounts[key] = nil }
            changeErrors[key] = nil
        } catch is CancellationError {
            return
        } catch {
            changeErrors[key] = error.localizedDescription
        }
        await load()
    }

    private func sameLogin(_ lhs: AccountStatus, _ rhs: AccountStatus) -> Bool {
        lhs.dir == rhs.dir && lhs.email == rhs.email && lhs.plan == rhs.plan && lhs.loggedIn == rhs.loggedIn
            && lhs.needsLogin == rhs.needsLogin && lhs.stale == rhs.stale
    }

}

enum ThresholdWindow {
    case short, weekly

    var flag: String { self == .short ? "--5h" : "--7d" }
    var label: String { self == .short ? "5h" : "7d" }
}

extension AccountsModel {
    /// Reads a fixture instead of aims: the preview build's accounts.
    static func preview(_ status: URL) -> AccountsModel {
        AccountsModel(readOnly: true) { arguments in
            if arguments == ["failover", "threshold", "--json"] { return Data(#"{"5h":95,"7d":95}"#.utf8) }
            guard arguments.first == "status" else { throw CocoaError(.featureUnsupported) }
            return try Data(contentsOf: status)
        }
    }
}
