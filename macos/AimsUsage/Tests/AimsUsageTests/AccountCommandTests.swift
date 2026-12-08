import Testing
@testable import AimsUsage

@Test @MainActor func accountActionsUseExplicitCLITargets() {
    #expect(AccountCommand.makeDefault("claude", "work") == ["use", "--global", "claude", "work"])
    #expect(AccountCommand.rotation("codex", "work", resume: false) == ["hold", "codex", "work"])
    #expect(AccountCommand.rotation("codex", "work", resume: true) == ["hold", "codex", "work", "--off"])
    #expect(AccountCommand.verify("codex") == ["status", "codex", "--verify", "--json"])
    #expect(AccountCommand.clear("claude", "work") == ["clear", "claude", "work"])
    #expect(AccountCommand.logout("claude", "work") == ["logout", "claude", "work"])
    #expect(AccountCommand.order("codex", ["work", "personal"]) == ["order", "--global", "codex", "work", "personal"])
    #expect(AccountCommand.strategy("claude", "reset-first") == ["failover", "strategy", "claude", "reset-first"])
    #expect(AccountCommand.threshold(.weekly, 80, account: ["claude", "work"])
        == ["failover", "threshold", "claude", "work", "--7d", "80"])
    #expect(AccountCommand.threshold(.short, 95) == ["failover", "threshold", "--5h", "95"])
    #expect(AccountCommand.resetThresholds("claude", "work")
        == ["failover", "threshold", "claude", "work", "--reset"])
}
