import AppKit
import SwiftUI
import Testing
import UsageCore

@testable import AimsUsage

@MainActor private func profiles(_ filter: ProfileFilter) throws -> ProfileDirectory {
    let tools = try ToolAccounts.decode(Data(#"""
        [
          {"tool":"claude","title":"Claude Code","installed":true,"profiles":[
            {"name":"home","active":true,"pinned":false,"dir":"","usable":true,"email":"home@example.org"},
            {"name":"work","active":false,"pinned":false,"dir":"","usable":false,"loggedIn":false},
            {"name":"old","active":false,"pinned":false,"dir":"","usable":true,"stale":true},
            {"name":"wrong","active":false,"pinned":false,"dir":"","usable":true,"verified":{"match":false}}
          ]},
          {"tool":"grok","title":"Grok","installed":true,"kind":"meter","capabilities":["profiles"]},
          {"tool":"codex","title":"Codex","installed":true}
        ]
        """#.utf8))
    let snapshot = try UsageSnapshot.decode(Data(#"""
        {"schemaVersion":1,"generatedAt":"2026-12-01T12:00:00Z","providers":[
          {"id":"grok","name":"Grok","installed":true,"rows":[],"error":"Login","errorKind":"signIn"},
          {"id":"kiro","name":"Kiro","installed":true,"rows":[],"error":"Upgrade","errorKind":"update"}
        ]}
        """#.utf8))
    return ProfileDirectory(tools: tools, providers: snapshot.providers, filter: filter) { _, profile in
        profile.verified
    }
}

@Test @MainActor func filteringKeepsTheOriginalToolAndEmptyAddAccountGroups() throws {
    let all = try profiles(ProfileFilter())
    #expect(all.groups.map(\.id) == ["claude", "grok", "codex"])
    #expect(all.singles.map(\.id) == ["kiro"])
    let filtered = try profiles(ProfileFilter(text: "  CLAUDE   @example.org "))
    #expect(filtered.groups.map(\.id) == ["claude"])
    #expect(filtered.groups.first?.profiles.map(\.id) == ["home"])
    #expect(filtered.groups.first?.tool.profiles.count == 4)
    #expect(try profiles(ProfileFilter(text: "kiro-cli")).singles.map(\.id) == ["kiro"])
    #expect(try profiles(ProfileFilter(text: "codex")).groups.map(\.id) == ["codex"])
}

@Test @MainActor func attentionIncludesIdentityProblemsAlongsideLoginsAndNativeAccounts() throws {
    let issues = try profiles(ProfileFilter(onlyAttention: true))
    #expect(issues.attentionCount == 5)
    #expect(issues.groups.map(\.id) == ["claude", "grok"])
    #expect(issues.groups.first?.profiles.map(\.id) == ["work", "old", "wrong"])
    #expect(issues.singles.map(\.id) == ["kiro"])
    let narrowed = try profiles(ProfileFilter(text: "Claude work", onlyAttention: true))
    #expect(narrowed.attentionCount == 1)
    #expect(narrowed.groups.first?.profiles.map(\.id) == ["work"])
    #expect(narrowed.singles.isEmpty)
}

@Test @MainActor func accountColumnReservesOnlyNonOverlayScrollbars() {
    let gutter = NSScroller.scrollerWidth(for: .regular, scrollerStyle: .legacy)
    for style in [NSScroller.Style.legacy, .overlay] {
        let reserved = style == .legacy ? gutter : 0
        let compact = AccountColumn(paneWidth: 588, style: style)
        #expect(compact.leading == 20)
        #expect(compact.width == 548 - reserved)
        let wide = AccountColumn(paneWidth: 848, style: style)
        #expect(wide.width == 704)
        let trailing = 848 - reserved - wide.leading - wide.width
        #expect(abs(wide.leading - trailing) <= 1)
        #expect(AccountColumn(paneWidth: 0, style: style).width == 0)
    }
}

@Test @MainActor func profileFilterKeepsItsSizeAcrossCountsAndSelection() {
    _ = NSApplication.shared
    func size(_ count: Int, selected: Bool) -> CGSize {
        NSHostingView(rootView: ProfileFilterBar(
            filter: .constant(ProfileFilter(onlyAttention: selected)), attentionCount: count)
        ).fittingSize
    }
    let normal = size(3, selected: false)
    #expect(normal.width > 0)
    #expect(size(3, selected: true) == normal)
    #expect(size(0, selected: false) == normal)
    #expect(size(12, selected: true) == normal)
}
