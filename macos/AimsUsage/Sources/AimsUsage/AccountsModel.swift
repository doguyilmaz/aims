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
    var error: String?
    private let run: @MainActor ([String]) async throws -> Data

    init(run: @escaping @MainActor ([String]) async throws -> Data) { self.run = run }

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
}
