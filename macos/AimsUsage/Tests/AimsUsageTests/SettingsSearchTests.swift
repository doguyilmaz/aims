import Testing

@testable import AimsUsage

@MainActor
private func search(_ query: String) -> [SettingsTopic] {
    SettingsTopic.matches(query, in: SettingsTopic.catalog(loginItem: true, terminal: true, health: true, updates: true))
}

@MainActor @Test func settingsSearchFindsTasksWithoutKnowingTheSection() {
    #expect(search("AIMS_HOME").first?.target == .dataFolder)
    #expect(search("  BasLANGic ").first?.target == .login)
    #expect(search("BAŞLANGIÇ").first?.target == .login)
    #expect(search("kota yenileme").first?.target == .refresh)
    #expect(search("keepalive").first?.target == .renewal)
    #expect(search("failover 7d").first?.page == .switching)
    #expect(search("shell integration").first?.target == .shell)
    #expect(search("RESET alerts").first?.target == .alerts)
    #expect(search("pin dock").first?.target == .pin)
    #expect(search("Dock size").first?.target == .size)
    #expect(search("   ").isEmpty)
    #expect(search("no-such-setting").isEmpty)
}

@MainActor @Test func settingsSearchCombinesProviderAndAction() {
    #expect(search("codex").first?.page == .providers)
    #expect(search("clau").first?.target == .provider("claude"))
    #expect(search("Kiro login").first?.page == .profiles)
    #expect(search("agy upgrade").first?.location == "Health → Tools & updates → Antigravity")
    #expect(search("Claude interval").first?.target == .refresh)
    #expect(search("opencode guncelleme").first?.target == .provider("opencode"))
    #expect(search("codex data folder").isEmpty)
}

@MainActor @Test func settingsSearchRespectsBuildAndCoversEveryPage() {
    let preview = SettingsTopic.catalog(loginItem: false, terminal: false, health: false, updates: false)
    #expect(preview.allSatisfy { $0.page != .terminal && $0.page.section != .health })
    #expect(preview.allSatisfy { $0.target != .login && $0.target != .updates })
    let full = SettingsTopic.catalog(loginItem: true, terminal: true, health: true, updates: true)
    #expect(Set(full.map(\.id)).count == full.count)
    #expect(Set(full.map(\.page)) == Set(SettingsPage.allCases))
    #expect(UsageSettingsSection.allCases.flatMap(\.pages) == SettingsPage.allCases)
    for item in full {
        #expect(item.page.section.pages.contains(item.page))
        #expect(search(item.title).contains(item))
    }
}
