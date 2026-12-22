import Foundation
import Testing
import UsageCore

@testable import AimsUsage

@MainActor private func splitSnapshot() throws -> UsageSnapshot {
    try UsageSnapshot.decodePreview(Data(#"""
        {"schemaVersion":1,"generatedAt":"2026-12-01T12:00:00Z","providers":[
          {"id":"claude","name":"Claude","installed":true,"rows":[{"id":"solo","name":"Solo"},{"id":"solo/model","name":"Model"}]},
          {"id":"codex","name":"Codex","installed":true,"rows":[
            {"id":"west","name":"West","observedAt":"2026-12-01T11:59:00Z","windows":[{"label":"5h","pct":44},{"label":"7d","pct":78}]},
            {"id":"west/model","name":"Model","windows":[{"label":"5h","pct":7}]},
            {"id":"well","name":"Well","observedAt":"2026-12-01T11:59:00Z","windows":[{"label":"5h","pct":22},{"label":"7d","pct":10}]},
            {"id":"warm","name":"Warm","observedAt":"2026-12-01T11:59:00Z","windows":[{"label":"5h","pct":55},{"label":"7d","pct":100}]}
          ]},
          {"id":"agy","name":"Antigravity","installed":true,"rows":[{"id":"gemini","name":"Gemini Models"},{"id":"3p","name":"Claude and GPT models"}]},
          {"id":"opencode","name":"OpenCode","installed":true,"rows":[
            {"id":"first/go","name":"First","profile":"first"},{"id":"first/team","name":"First","profile":"first"},
            {"id":"second/go","name":"Second","profile":"second"}]}
        ]}
        """#.utf8), now: .now)
}

@MainActor @Test func splitFollowsReportedAccountsProfilesAndPools() throws {
    let providers = try splitSnapshot().providers
    #expect(!DockAccountFocus.options(for: providers[0], including: .split).contains(.split))
    let accounts = DockTile.tiles(for: providers[1], split: true)
    #expect(accounts.map(\.id.account) == [.account("west"), .account("well"), .account("warm")])
    #expect(accounts.map(\.monogram) == ["WE", "WL", "WA"])
    let pools = DockTile.tiles(for: providers[2], split: true)
    #expect(pools.map(\.monogram) == ["G", "C"])
    #expect(pools.map(\.id.account) == [.account("gemini"), .account("3p")])
    #expect(DockAccountFocus.splittable(in: providers[3]) == [.account("first"), .account("second")])
    #expect(DockAccountFocus.split.rows(in: providers[3]).count == 3)
}

@MainActor @Test func splitSurvivesTemporaryLossOfAnAccountAndWorksWithQuotaOrder() throws {
    let defaults = TestDefaults()
    let model = UsageModel(configHomeOverride: "", pathDefaults: defaults)
    let snapshot = try splitSnapshot()
    model.snapshot = snapshot
    let provider = snapshot.providers[1]
    model.setDockAccount(.split, for: provider)
    let restored = UsageModel(configHomeOverride: "", pathDefaults: defaults)
    let solo = try UsageSnapshot.decode(Data(#"""
        {"schemaVersion":1,"generatedAt":"2026-12-01T12:00:00Z","providers":[
          {"id":"codex","name":"Codex","installed":true,"rows":[{"id":"west","name":"West"}]}]}
        """#.utf8)).providers[0]
    #expect(restored.dockAccount(for: solo) == .all)
    #expect(restored.dockAccount(for: provider) == .split)
    #expect(DockAccountFocus(savedValue: "account:split") == .account("split"))
    model.edgeDockSecondLimit = .bar
    for order in [QuotaOrder.least, .most, .manual] {
        model.quotaOrder = order
        let group = try #require(model.dockTiles.groups.first { $0.split })
        let readings = group.tiles.map { model.dockSummary(for: provider, now: model.summaryDate, tile: $0) }
        #expect(readings.map(\.monogram) == ["WE", "WL", "WA"])
        #expect(readings.map(\.percent) == [44, 22, 55])
        #expect(readings.allSatisfy { $0.usedUp.isEmpty })
        #expect(readings.last?.secondaryExhausted == true)
        #expect(model.dockSummary(for: provider, now: model.summaryDate).monogram == "W")
    }
    let tile = try #require(model.dockTiles.groups.first { $0.split }?.tiles.last)
    model.switchDockAccount(on: tile)
    #expect(model.dockAccount(for: provider) == .account("warm"))
    #expect(model.dockTiles.slotCount == 4)
    model.setDockAccount(.all, for: provider)
    model.cycleDockAccount(for: provider)
    #expect(model.dockAccount(for: provider) == .account("west"))
}

@MainActor @Test func openTileFollowsItsProviderWhenAccountsAreSplitOrMerged() throws {
    let model = UsageModel(configHomeOverride: "", pathDefaults: TestDefaults())
    let snapshot = try splitSnapshot()
    model.snapshot = snapshot
    let whole = DockTile.ID(providerID: "codex")
    #expect(model.dockTiles.current(whole)?.id == whole)

    model.setDockAccount(.split, for: snapshot.providers[1])
    let warm = DockTile.ID(providerID: "codex", account: .account("warm"))
    #expect(model.dockTiles.current(whole)?.id.account == .account("west"))
    #expect(model.dockTiles.current(warm)?.id == warm)

    model.setDockAccount(.all, for: snapshot.providers[1])
    #expect(model.dockTiles.current(warm)?.id == whole)
    #expect(model.dockTiles.current(DockTile.ID(providerID: "removed")) == nil)
}

@MainActor @Test func splitTileCardShowsOnlyItsAccount() throws {
    let providers = try splitSnapshot().providers
    let shown = { (provider: UsageProvider) in
        DockTile.tiles(for: provider, split: true).map { $0.id.shown(in: provider).rows.map(\.id) }
    }
    #expect(shown(providers[0]) == [["solo", "solo/model"]])
    #expect(shown(providers[1]) == [["west", "west/model"], ["well"], ["warm"]])
    #expect(shown(providers[2]) == [["gemini"], ["3p"]])
    #expect(shown(providers[3]) == [["first/go", "first/team"], ["second/go"]])
    let gone = DockTile.ID(providerID: "codex", account: .account("removed"))
    #expect(gone.shown(in: providers[1]).rows.count == 4)
}

@MainActor @Test func accountMenusNameWhatTheProviderReports() throws {
    let providers = try splitSnapshot().providers
    #expect(DockAccountFocus.all.menuTitle(in: providers[1]) == "All accounts")
    #expect(DockAccountFocus.all.menuTitle(in: providers[2]) == "All groups")
    #expect(DockAccountFocus.account("west").menuTitle(in: providers[1]) == "West")
}

@MainActor @Test(arguments: EdgeDockStyle.allCases) func splitTileGeometry(style: EdgeDockStyle) throws {
    let model = UsageModel(configHomeOverride: "", pathDefaults: TestDefaults())
    let snapshot = try splitSnapshot()
    model.snapshot = snapshot
    model.edgeDockStyle = style
    model.setDockAccount(.split, for: snapshot.providers[1])
    let layout = model.dockTiles
    let metrics = layout.metrics
    let grid = style == .grid
    #expect(layout.groups.map(\.start) == (grid ? [0, 2, 6] : [0, 1, 4]))
    #expect(layout.slotCount == (grid ? 8 : 6))
    let screen = CGRect(x: -1500, y: 50, width: 1400, height: 950)
    let dock = model.dockFrame(in: screen)
    let chrome = style == .rings ? metrics.size.chromeHeight : metrics.header + metrics.footer + metrics.grip + 2 * metrics.inset
    let extent = (grid ? 4 : 6) * metrics.stride + chrome + 2 * metrics.groupGap
    #expect((style.horizontal ? dock.width : dock.height) == extent)
    let split = layout.groups[1]
    let first = try #require(layout.index(of: split.tiles[0].id))
    let second = try #require(layout.index(of: split.tiles[1].id))
    let a = metrics.anchor(in: dock, index: first)
    let b = metrics.anchor(in: dock, index: second)
    #expect(layout.focused(split.tiles[1].id)?.id == split.tiles[1].id)
    #expect(dock.contains(a) && dock.contains(b))
    let origin = metrics.anchor(in: dock, index: 0)
    #expect((style.horizontal ? a.x - origin.x : origin.y - a.y) == metrics.stride + metrics.groupGap)
    if grid {
        #expect(a.y == b.y && b.x - a.x == dock.width / 2)
        #expect(metrics.anchor(in: dock, index: first + 2).y == a.y - metrics.stride)
    } else if style.horizontal {
        #expect(b.x - a.x == metrics.stride)
        #expect(metrics.anchor(in: dock, index: second, scrollOffset: metrics.stride) == a)
    } else {
        #expect(a.y - b.y == metrics.stride)
        #expect(metrics.anchor(in: dock, index: second, scrollOffset: metrics.stride) == a)
    }
    let small = CGRect(x: 0, y: 0, width: 220, height: 210)
    #expect(small.contains(model.dockFrame(in: small)))
}
