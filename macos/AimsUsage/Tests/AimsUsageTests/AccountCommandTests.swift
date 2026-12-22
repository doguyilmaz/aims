import Foundation
import Testing
@testable import AimsUsage

@Test @MainActor func accountActionsUseExplicitCLITargets() {
    #expect(AccountCommand.makeDefault("claude", "work") == ["use", "--global", "claude", "work"])
    #expect(AccountCommand.makeDefault("grok", "work", global: false) == ["use", "grok", "work"])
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
    #expect(AccountCommand.setOnwardTools(["codex", "grok"]) == ["failover", "tools", "codex", "grok", "--cached"])
    #expect(AccountCommand.setOnwardTools([]) == ["failover", "tools", "--off"])
}

@Test @MainActor func accountLoginAndRemovalUseExplicitFlags() {
    #expect(AccountCommand.login("codex", "work") == ["login", "codex", "work"])
    #expect(AccountCommand.login("grok", "work") == ["login", "grok", "work"])
    #expect(AccountCommand.adopt("grok", "personal") == ["add", "grok", "personal", "--existing"])
    for option in AccountShare.allCases {
        #expect(AccountCommand.login("codex", "work", share: option)
            == ["login", "codex", "work", "--share", option.rawValue])
    }
    #expect(AccountCommand.remove("claude", "work", purge: false) == ["rm", "claude", "work", "--yes"])
    #expect(AccountCommand.remove("claude", "work", purge: true) == ["rm", "claude", "work", "--purge", "--yes"])
}

@Test @MainActor func loginCommandQuotesPathsAndArguments() throws {
    let command = AccountTerminalCommand(
        executable: URL(fileURLWithPath: "/tmp/Aim's App/aims"),
        arguments: AccountCommand.login("claude", "work", share: .settings),
        configHome: "/tmp/Aim's data", additionalPaths: "/tmp/Provider binaries")
    let line = try command.shellCommand()
    #expect(line.hasPrefix("/usr/bin/env AIMS_HOME='/tmp/Aim'\\''s data' PATH='/tmp/Provider binaries:"))
    #expect(line.hasSuffix(" '/tmp/Aim'\\''s App/aims' 'login' 'claude' 'work' '--share' 'settings'"))
}
