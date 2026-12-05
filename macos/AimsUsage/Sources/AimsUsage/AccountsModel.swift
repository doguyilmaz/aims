import Foundation
import Observation
import UsageCore

/// The accounts aims manages, read with aims status --json.
@MainActor @Observable
final class AccountsModel {
    private(set) var tools: [ToolAccounts] = []
    private(set) var loaded = false
    private(set) var verifying: Set<String> = []
    private(set) var switching: String?
    /// The thresholds of every account; nil from a CLI without aims failover threshold --json.
    private(set) var globalThresholds: FailoverThresholds?
    /// Accounts ("tool/name", or Self.global) with a command running.
    private(set) var changing: Set<String> = []
    /// What the last failed change of each account (or Self.global) said.
    private(set) var changeErrors: [String: String] = [:]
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
        do {
            tools = try ToolAccounts.decode(try await run(["status", "--json"])).filter {
                $0.installed || !$0.profiles.isEmpty
            }
            error = nil
        } catch is CancellationError {
            return
        } catch {
            self.error = error.localizedDescription
        }
        globalThresholds = try? FailoverThresholds.decode(try await run(["failover", "threshold", "--json"]))
        loaded = true
    }

    /// Asks the provider which account each login of tool belongs to.
    func verify(_ tool: String) async {
        guard !verifying.contains(tool) else { return }
        verifying.insert(tool)
        defer { verifying.remove(tool) }
        do {
            let fresh = try ToolAccounts.decode(try await run(["status", tool, "--verify", "--json"]))
            guard let verified = fresh.first(where: { $0.tool == tool }),
                let index = tools.firstIndex(where: { $0.tool == tool })
            else { return }
            tools[index] = verified
            error = nil
        } catch is CancellationError {
        } catch {
            self.error = error.localizedDescription
        }
    }

    /// Makes name the account new sessions of tool start on, in every folder without an order of its own.
    func use(_ tool: String, _ name: String) async {
        guard switching == nil else { return }
        switching = "\(tool)/\(name)"
        defer { switching = nil }
        do {
            _ = try await run(["use", "--global", tool, name])
            await load()
        } catch is CancellationError {
        } catch {
            self.error = error.localizedDescription
        }
    }

    /// Puts an account back in rotation, or takes it out (aims hold).
    func setInRotation(_ tool: String, _ name: String, _ inRotation: Bool) async {
        await change("\(tool)/\(name)", ["hold", tool, name] + (inRotation ? ["--off"] : []))
    }

    /// Sets an account's own threshold of one window.
    func setThreshold(_ tool: String, _ name: String, _ window: ThresholdWindow, _ percent: Int) async {
        await change("\(tool)/\(name)", ["failover", "threshold", tool, name, window.flag, String(percent)])
    }

    /// Drops an account's own thresholds so it follows every account's.
    func useGlobalThresholds(_ tool: String, _ name: String) async {
        await change("\(tool)/\(name)", ["failover", "threshold", tool, name, "--reset"])
    }

    /// Sets how aims picks among a tool's usable accounts (aims failover strategy).
    func setStrategy(_ tool: String, _ strategy: String) async {
        await change(tool, ["failover", "strategy", tool, strategy])
    }

    /// Sets the thresholds of every account without its own.
    func setGlobalThresholds(_ thresholds: FailoverThresholds) async {
        await change(
            Self.global,
            ["failover", "threshold", "--5h", String(Int(thresholds.short)), "--7d", String(Int(thresholds.weekly))])
    }

    private func change(_ key: String, _ arguments: [String]) async {
        guard !readOnly, !changing.contains(key) else { return }
        changing.insert(key)
        defer { changing.remove(key) }
        do {
            _ = try await run(arguments)
            changeErrors[key] = nil
        } catch is CancellationError {
            return
        } catch {
            changeErrors[key] = error.localizedDescription
        }
        await load()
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
