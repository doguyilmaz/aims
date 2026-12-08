enum AccountCommand {
    static func makeDefault(_ tool: String, _ name: String) -> [String] {
        ["use", "--global", tool, name]
    }

    static func rotation(_ tool: String, _ name: String, resume: Bool) -> [String] {
        ["hold", tool, name] + (resume ? ["--off"] : [])
    }

    static func verify(_ tool: String) -> [String] { ["status", tool, "--verify", "--json"] }

    static func clear(_ tool: String, _ name: String) -> [String] { ["clear", tool, name] }

    static func logout(_ tool: String, _ name: String) -> [String] { ["logout", tool, name] }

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

    static func help(_ arguments: [String]) -> String { (["aims"] + arguments).joined(separator: " ") }
}
