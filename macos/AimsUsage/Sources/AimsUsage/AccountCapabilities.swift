import UsageCore

struct AccountCapabilities {
    enum Action: String, CaseIterable {
        case login, logout, remove, use, hold, limits, verify, clear, order, strategy, share
    }

    private let actions: Set<String>
    let hasProfiles: Bool
    let hasNativeAccount: Bool

    init(_ tool: ToolAccounts) {
        let isMeter = tool.kind == "meter"
        let profileActions: Set<String> = ["login", "logout", "remove", "use", "hold"]
        // CLI tool entries predate capabilities. Meter entries advertise their profile commands.
        actions = tool.capabilities ?? (isMeter ? [] : Set(Action.allCases.map(\.rawValue)))
        hasProfiles = actions.contains("profiles") || !actions.isDisjoint(with: profileActions)
            || !tool.profiles.isEmpty
        hasNativeAccount = isMeter && hasProfiles && tool.profiles.isEmpty
    }

    func allows(_ action: Action) -> Bool { actions.contains(action.rawValue) }

    // Profiled meters implement add --existing and create new profiles through login.
    var canKeepNativeLogin: Bool { hasNativeAccount && allows(.login) }
}
