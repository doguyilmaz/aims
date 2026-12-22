import Foundation
import Observation
import UsageCore

/// The accounts aims manages, read with aims status --json --meters.
@MainActor @Observable
final class AccountsModel {
    private(set) var tools: [ToolAccounts] = []
    private(set) var loaded = false
    /// The thresholds of every account; nil from a CLI without aims failover threshold --json.
    private(set) var globalThresholds: FailoverThresholds?
    /// Where conversations go on when every account is limited; nil from a CLI that cannot say.
    private(set) var onward: OnwardTools?
    /// Accounts, providers or global limits with a command running.
    private(set) var changing: Set<String> = []
    /// What the last failed change of each account (or Self.global, Self.onwardTools) said.
    private(set) var changeErrors: [String: String] = [:]
    private var verifiedAccounts: [String: AccountStatus] = [:]
    @ObservationIgnored private var loadSequence = 0
    @ObservationIgnored private var appliedLoad = 0
    private(set) var error: String?
    /// The preview build: nothing can be changed.
    let readOnly: Bool
    private let previewStart = Date()
    private let terminalCommand: (([String]) throws -> AccountTerminalCommand)?
    private let terminalDidFinish: (@MainActor () async -> Void)?
    private let run: @MainActor ([String]) async throws -> Data

    static let global = "every account"
    static let onwardTools = "onward tools"

    init(
        readOnly: Bool = false, terminalCommand: (([String]) throws -> AccountTerminalCommand)? = nil,
        terminalDidFinish: (@MainActor () async -> Void)? = nil,
        run: @escaping @MainActor ([String]) async throws -> Data
    ) {
        self.readOnly = readOnly
        self.terminalCommand = terminalCommand
        self.terminalDidFinish = terminalDidFinish
        self.run = run
    }

    func load() async {
        loadSequence += 1
        let sequence = loadSequence
        do {
            let data = try await readStatus()
            let report = try readOnly ? ToolAccounts.decodePreview(data, now: previewStart) : ToolAccounts.decode(data)
            let fresh = report.filter {
                AccountCapabilities($0).hasProfiles && ($0.installed || !$0.profiles.isEmpty)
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

    private func readStatus() async throws -> Data {
        let arguments = ["status", "--json"]
        do {
            return try await run(arguments + ["--meters"])
        } catch UsageError.commandFailed(_, let message)
            where message == nil || message?.contains("unknown flag: --meters") == true
        {
            try Task.checkCancellation()
            return try await run(arguments)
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

    func use(_ tool: ToolAccounts, _ name: String) async {
        guard !isBusy(tool.id) else { return }
        await change(tool.id, AccountCommand.makeDefault(tool.id, name, global: tool.kind != "meter"))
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
        if AccountCommand.logsOutInTerminal(tool) {
            _ = await openInTerminal(tool, name, AccountCommand.logout(tool, name))
            return
        }
        await change(key(tool, name), AccountCommand.logout(tool, name), invalidatesLogin: true)
    }

    func openLogin(_ tool: String, _ name: String, share: AccountShare? = nil) async -> Bool {
        guard !isBusy(tool, name) else { return false }
        return await openInTerminal(tool, name, AccountCommand.login(tool, name, share: share))
    }

    private func openInTerminal(_ tool: String, _ name: String, _ arguments: [String]) async -> Bool {
        guard !readOnly, let terminalCommand else { return false }
        let key = key(tool, name)
        changing.insert(key)
        changeErrors[key] = nil
        defer { changing.remove(key) }
        do {
            let script = try await terminalCommand(arguments).open()
            if let terminalDidFinish {
                Task {
                    do { try await AccountTerminalCommand.waitForExit(script) } catch { return }
                    await terminalDidFinish()
                }
            }
            verifiedAccounts[key] = nil
            return true
        } catch {
            changeErrors[key] = error.localizedDescription
            return false
        }
    }

    func copyLogin(_ tool: String, _ name: String, share: AccountShare?) throws {
        guard !readOnly, let terminalCommand else { return }
        try terminalCommand(AccountCommand.login(tool, name, share: share)).copy()
    }

    func adopt(_ tool: String, _ name: String) async -> Bool {
        guard !isBusy(tool) else { return false }
        return await change(tool, AccountCommand.adopt(tool, name))
    }

    func remove(_ tool: String, _ name: String, purge: Bool) async -> Bool {
        guard !isBusy(tool, name) else { return false }
        return await change(key(tool, name), AccountCommand.remove(tool, name, purge: purge), invalidatesLogin: true)
    }

    func clearError(_ tool: String, _ name: String) {
        changeErrors[key(tool, name)] = nil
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

    func loadOnwardTools() async {
        guard let data = try? await run(AccountCommand.onwardTools), !Task.isCancelled else { return }
        onward = try? OnwardTools.decode(data)
    }

    func setOnwardTools(_ tools: [String]) async {
        guard !readOnly, !changing.contains(Self.onwardTools) else { return }
        changing.insert(Self.onwardTools)
        changeErrors[Self.onwardTools] = nil
        defer { changing.remove(Self.onwardTools) }
        do {
            _ = try await run(AccountCommand.setOnwardTools(tools))
        } catch is CancellationError {
            return
        } catch {
            changeErrors[Self.onwardTools] = error.localizedDescription
        }
        await loadOnwardTools()
    }

    @discardableResult
    private func change(_ key: String, _ arguments: [String], invalidatesLogin: Bool = false) async -> Bool {
        guard !readOnly, !changing.contains(key) else { return false }
        changing.insert(key)
        changeErrors[key] = nil
        defer { changing.remove(key) }
        do {
            _ = try await run(arguments)
            if invalidatesLogin { verifiedAccounts[key] = nil }
            await load()
            return true
        } catch is CancellationError {
            return false
        } catch {
            changeErrors[key] = error.localizedDescription
            await load()
            return false
        }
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
            if arguments == AccountCommand.onwardTools { return Data(onwardSample.utf8) }
            guard arguments.first == "status" else { throw CocoaError(.featureUnsupported) }
            return try Data(contentsOf: status)
        }
    }

    private static let onwardSample = """
        {"tools":["codex","grok"],"states":[
          {"id":"claude","title":"Claude Code","account":"personal","installed":true,"usable":true},
          {"id":"codex","title":"Codex","account":"personal","installed":true,"usable":true},
          {"id":"kiro","title":"Kiro","installed":true,"usable":false,"why":"its usage is not known"},
          {"id":"grok","title":"Grok","installed":true,"usable":true},
          {"id":"agy","title":"Antigravity","installed":true,"usable":true},
          {"id":"opencode","title":"OpenCode","installed":false,"usable":false,"why":"not installed"}]}
        """
}
