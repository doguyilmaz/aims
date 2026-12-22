import AppKit
import SwiftUI
import Testing

@testable import AimsUsage

@MainActor
private func search(_ query: String) -> [SettingsTopic] {
    SettingsTopic.matches(query, in: SettingsTopic.catalog(loginItem: true, terminal: true, health: true, updates: true))
}

@MainActor @Test func settingsSearchFindsTasksWithoutKnowingTheSection() {
    #expect(search("onboarding").first?.page == .welcome)
    #expect(search("ilk kurulum").first?.page == .welcome)
    #expect(search("get started").first?.page == .welcome)
    #expect(search("AIMS_HOME").first?.target == .dataFolder)
    #expect(search("  BasLANGic ").first?.target == .login)
    #expect(search("BAŞLANGIÇ").first?.target == .login)
    #expect(search("kota yenileme").first?.target == .refresh)
    #expect(search("keepalive").first?.target == .renewal)
    #expect(search("failover 7d").first?.page == .switching)
    #expect(search("failover 7d").first?.target == .thresholds)
    #expect(search("another tool").first?.target == .onwardTools)
    #expect(search("başka araç").first?.target == .onwardTools)
    #expect(search("handoff").first?.target == .onwardTools)
    #expect(search("needs attention").first?.target == .profileFilter)
    #expect(search("reorder").first?.page == .providers)
    #expect(search("shell integration").first?.target == .shell)
    #expect(search("RESET alerts").first?.target == .alerts)
    #expect(search("pin dock").first?.target == .pin)
    #expect(search("Dock size").first?.target == .size)
    #expect(search("slim").first?.target == .dockStyle)
    for style in EdgeDockStyle.allCases {
        #expect(search(style.title).contains { $0.target == .dockStyle })
    }
    #expect(search("inner ring").first?.target == .secondLimit)
    #expect(search("Codex split").first?.target == .provider("codex"))
    #expect(search("floating").first?.target == .floating)
    #expect(search("balanced").first?.target == .floating)
    #expect(search("boşluk").first?.target == .floating)
    #expect(search("drag grip").first?.target == .position)
    #expect(search("genişlet").first?.target == .expanded)
    #expect(search("opak").first?.target == .opaque)
    #expect(search("reduce motion").first?.target == .motion)
    #expect(search("   ").isEmpty)
    #expect(search("no-such-setting").isEmpty)
}

@MainActor @Test func settingsSearchCombinesProviderAndAction() {
    #expect(search("codex").first?.page == .providers)
    #expect(search("clau").first?.target == .provider("claude"))
    #expect(search("Kiro login").first?.page == .profiles)
    #expect(search("agy upgrade").first?.location == "Health → CLI updates → Antigravity")
    #expect(search("Claude interval").first?.target == .refresh)
    #expect(search("minimum time between checks").first?.target == .refresh)
    #expect(search("Codex Auto limit").first?.target == .provider("codex"))
    #expect(search("Auto limit").first?.page == .providers)
    #expect(search("highest usage").first?.target == .menuBar)
    #expect(search("opencode guncelleme").first?.target == .provider("opencode"))
    #expect(search("codex data folder").isEmpty)
}

@MainActor @Test func settingsSearchScopesAnalyticsToTheRequestedProvider() {
    #expect(search("Kiro kredi").first?.location == "Analytics → Activity → Kiro")
    #expect(search("Kiro credits").first?.prefersTokens == false)
    #expect(search("Kiro tokens").first?.prefersTokens == true)
    #expect(search("codex tokens").first?.location == "Analytics → Activity → Codex")
    #expect(search("Claude capacity").first?.location == "Analytics → Capacity → Claude")
    #expect(search("agy forecast").first?.target == .provider("agy"))
    #expect(search("Claude credits").allSatisfy { $0.page != .activity })
    #expect(search("kiro").first?.page == .providers)
    #expect(search("codex kiro tokens").isEmpty)
}

@MainActor @Test func sidebarSearchPrioritizesDestinationsAndPreservesSpecificActions() {
    for page in SettingsPage.allCases {
        #expect(search(page.rawValue).first?.page == page)
        #expect(search(page.path).first?.page == page)
    }
    #expect(search("Dock").first?.target == .dock)
    #expect(search("macOS Dock").first?.target == .macDock)
    #expect(search("Dock icon").first?.target == .macDock)
    #expect(search("Kiro kredi").first?.page == .activity)
    #expect(search("Accounts").first?.page == .profiles)
    #expect(search("Dock account").first?.page == .providers)
    #expect(search("refresh providers").first?.target == .refresh)
}

@MainActor @Test func settingsFieldRoutesNavigationAndLeavesTextEditingToAppKit() {
    var events: [String] = []
    var query = "kota"
    let field = SettingsQueryField(
        query: Binding(get: { query }, set: { query = $0 }), focused: .constant(true),
        move: { events.append("move \($0)") },
        submit: { events.append("submit") }, cancel: { events.append("cancel") })
    let coordinator = field.makeCoordinator()
    let control = NSTextField()
    let editor = NSTextView()
    func handle(_ command: Selector) -> Bool {
        coordinator.control(control, textView: editor, doCommandBy: command)
    }
    #expect(handle(#selector(NSResponder.moveDown(_:))))
    #expect(handle(#selector(NSResponder.moveUp(_:))))
    #expect(handle(#selector(NSResponder.insertNewline(_:))))
    #expect(handle(#selector(NSResponder.cancelOperation(_:))))
    #expect(!handle(#selector(NSResponder.moveLeft(_:))))
    control.stringValue = ""
    coordinator.controlTextDidChange(Notification(name: NSControl.textDidChangeNotification, object: control))
    #expect(query.isEmpty)
    #expect(!handle(#selector(NSResponder.moveDown(_:))))
    #expect(events == ["move 1", "move -1", "submit", "cancel"])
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

@MainActor @Test func conversationalSearchPreservesProviderScopeAndUnknownTerms() {
    #expect(search("How do I hide Codex?").first?.target == .provider("codex"))
    #expect(search("Claude nasıl gizlenir?").first?.page == .providers)
    #expect(search("Kiro nasıl güncellerim").first?.page == .tools)
    #expect(search("How often does Claude refresh?").first?.target == .refresh)
    #expect(search("Codex hangi hesapla başlar?").first?.page == .switching)
    #expect(search("Bilgisayar açılınca başlat").first?.target == .login)
    #expect(search("Where is the AIMS_HOME folder?").first?.target == .dataFolder)
    #expect(search("how do I").isEmpty)
    #expect(search("How do I hide an unknown setting?").isEmpty)
}

@MainActor @Test func settingsSizeIsStableUnlessTheDesktopIsSmaller() {
    let standard = CGSize(width: 864, height: 638)
    #expect(SettingsWindowMetrics.size(on: nil) == standard)
    #expect(SettingsWindowMetrics.size(on: .zero) == standard)
    #expect(SettingsWindowMetrics.size(on: CGSize(width: 1280, height: 720)) == standard)
    #expect(SettingsWindowMetrics.size(on: CGSize(width: 3440, height: 1409)) == standard)
    #expect(SettingsWindowMetrics.size(on: CGSize(width: 820, height: 680)) == CGSize(width: 800, height: 608))
}
