enum AccountCommand {
    static func makeDefault(_ tool: String, _ name: String, global: Bool = true) -> [String] {
        ["use"] + (global ? ["--global"] : []) + [tool, name]
    }

    static func rotation(_ tool: String, _ name: String, resume: Bool) -> [String] {
        ["hold", tool, name] + (resume ? ["--off"] : [])
    }

    static func verify(_ tool: String) -> [String] { ["status", tool, "--verify", "--json"] }

    static func clear(_ tool: String, _ name: String) -> [String] { ["clear", tool, name] }

    static func logout(_ tool: String, _ name: String) -> [String] { ["logout", tool, name] }

    /// OpenCode asks which login to log out, which needs a terminal.
    static func logsOutInTerminal(_ tool: String) -> Bool { tool == "opencode" }

    static func login(_ tool: String, _ name: String, share: AccountShare? = nil) -> [String] {
        ["login", tool, name] + (share.map { ["--share", $0.rawValue] } ?? [])
    }

    static func adopt(_ tool: String, _ name: String) -> [String] { ["add", tool, name, "--existing"] }

    static func remove(_ tool: String, _ name: String, purge: Bool) -> [String] {
        ["rm", tool, name] + (purge ? ["--purge"] : []) + ["--yes"]
    }

    static func order(_ tool: String, _ names: [String]) -> [String] {
        ["order", "--global", tool] + names
    }

    static func strategy(_ tool: String, _ strategy: String) -> [String] {
        ["failover", "strategy", tool, strategy]
    }

    static func threshold(_ window: ThresholdWindow, _ percent: Int, account: [String] = []) -> [String] {
        ["failover", "threshold"] + account + [window.flag, String(percent)]
    }

    static func resetThresholds(_ tool: String, _ name: String) -> [String] {
        ["failover", "threshold", tool, name, "--reset"]
    }

    static let onwardTools = ["failover", "tools", "--cached", "--json"]

    /// The tools conversations go on in when every account is limited; without one they wait.
    static func setOnwardTools(_ tools: [String]) -> [String] {
        ["failover", "tools"] + (tools.isEmpty ? ["--off"] : tools + ["--cached"])
    }

    static func help(_ arguments: [String]) -> String { (["aims"] + arguments).joined(separator: " ") }
}
