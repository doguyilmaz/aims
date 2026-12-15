import Foundation
import Testing
import UsageCore

@testable import AimsUsage

@Test @MainActor func menuDropsFailedAndExpiredReadingsWithoutWaitingForAnotherSnapshot() throws {
    let snapshot = try UsageSnapshot.decode(
        Data(
            #"""
            {"schemaVersion":1,"generatedAt":"2026-11-13T00:00:00Z","providers":[{"id":"codex","name":"Codex","installed":true,"rows":[{"id":"personal","name":"Personal","observedAt":"2026-11-13T00:00:00Z","windows":[{"label":"5h","pct":91,"resetsAt":"2026-11-13T00:01:00Z"},{"label":"7d","pct":36,"resetsAt":"2026-11-14T00:00:00Z"}]}]}]}
            """#.utf8))
    #expect(MenuSummary.highest(snapshot: snapshot, now: snapshot.generatedAt, globalError: nil)?.provider.id == "codex")
    #expect(MenuSummary.value(snapshot: snapshot, now: snapshot.generatedAt, globalError: nil) == "91%")
    #expect(MenuSummary.value(snapshot: snapshot, now: snapshot.generatedAt, globalError: "CLI failed") == nil)
    #expect(
        MenuSummary.value(snapshot: snapshot, now: snapshot.generatedAt.addingTimeInterval(60), globalError: nil)
            == "36%")
    #expect(
        MenuSummary.value(snapshot: snapshot, now: snapshot.generatedAt.addingTimeInterval(7_201), globalError: nil)
            == nil)
    #expect(snapshot.providers[0].rows[0].windows?.first?.pct == 91)
}

@Test @MainActor func menuIncludesCurrentRowsWithoutAnInstalledCLI() throws {
    let snapshot = try UsageSnapshot.decode(
        Data(
            #"""
            {"schemaVersion":1,"generatedAt":"2026-11-13T00:00:00Z","providers":[
              {"id":"unknown","name":"Unknown","installed":true,"rows":[{"id":"a","name":"A","observedAt":"2026-11-13T00:00:00Z","windows":[{"label":"budget","pct":0,"pctUnknown":true}]}]},
              {"id":"removed","name":"Removed","installed":false,"rows":[{"id":"a","name":"A","observedAt":"2026-11-13T00:00:00Z","windows":[{"label":"7d","pct":99}]}]},
              {"id":"failed","name":"Failed","installed":true,"error":"refresh failed","rows":[{"id":"a","name":"A","observedAt":"2026-11-13T00:00:00Z","windows":[{"label":"7d","pct":77}]}]}
            ]}
            """#.utf8))
    #expect(MenuSummary.value(snapshot: snapshot, now: snapshot.generatedAt, globalError: nil) == "99%")
    #expect(MenuSummary.value(snapshot: snapshot, now: snapshot.generatedAt, globalError: nil, hidden: ["removed"]) == nil)
    #expect(MenuSummary.value(snapshot: nil, now: snapshot.generatedAt, globalError: nil) == nil)
}

@Test @MainActor func menuAndDockNeverWarnOnStaleOrFailedReadings() throws {
    let snapshot = try UsageSnapshot.decode(
        Data(
            #"""
            {"schemaVersion":1,"generatedAt":"2026-11-13T00:00:00Z","providers":[
              {"id":"codex","name":"Codex","installed":true,"rows":[{"id":"a","name":"A","observedAt":"2026-11-12T23:14:00Z","windows":[{"label":"5h","pct":99,"limited":true,"resetsAt":"2026-11-13T02:00:00Z"}]}]},
              {"id":"claude","name":"Claude","installed":true,"rows":[{"id":"a","name":"A","observedAt":"2026-11-12T23:50:00Z","error":"timeout","windows":[{"label":"5h","pct":98,"limited":true,"resetsAt":"2026-11-13T02:00:00Z"}]}]}
            ]}
            """#.utf8))
    #expect(MenuSummary.value(snapshot: snapshot, now: snapshot.generatedAt, globalError: nil) == nil)
    for provider in snapshot.providers {
        let summary = DockSummary(provider: provider, now: snapshot.generatedAt)
        #expect(!summary.blocked)
        #expect(summary.isCached)
        #expect(summary.value != "Blocked")
    }
    #expect(
        MenuSummary.value(snapshot: snapshot, now: snapshot.generatedAt.addingTimeInterval(-15 * 60), globalError: nil)
            == "99%")
}

@Test @MainActor func hidingGrokPreservesItsReadingsAndSavedPositionAcrossLaunches() throws {
    let suite = UUID().uuidString
    let defaults = try #require(UserDefaults(suiteName: suite))
    defer { defaults.removePersistentDomain(forName: suite) }
    let model = UsageModel(configHomeOverride: "", pathDefaults: defaults)
    let snapshot = try UsageSnapshot.decode(Data("""
        {"schemaVersion":1,"generatedAt":"2026-11-13T00:00:00Z","providers":[
          {"id":"codex","name":"Codex","installed":true,"rows":[{"id":"work","name":"Work",
           "observedAt":"2026-11-13T00:00:00Z","windows":[{"label":"7d","pct":64}]}]},
          {"id":"grok","name":"Grok","installed":true,"rows":[{"id":"work","name":"Work",
           "observedAt":"2026-11-13T00:00:00Z","windows":[{"label":"7d","pct":91}]}]}
        ]}
        """.utf8))
    model.snapshot = snapshot
    model.providerOrder = ["grok", "codex"]
    let menu = { @MainActor (model: UsageModel) in
        MenuSummary.highest(snapshot: model.snapshot, now: snapshot.generatedAt,
                            globalError: nil, hidden: model.hiddenProviders)?.provider.id
    }
    #expect(menu(model) == "grok")
    var changed = 0
    model.presentationDidChange = { changed += 1 }
    model.setProvider("grok", hidden: true)
    #expect(changed == 1)
    #expect(model.displayProviders.map(\.id) == ["codex"])
    #expect(model.orderedProviders.map(\.id) == ["grok", "codex"])
    #expect(menu(model) == "codex")
    let restarted = UsageModel(configHomeOverride: "", pathDefaults: defaults)
    restarted.snapshot = snapshot
    #expect(restarted.displayProviders.map(\.id) == ["codex"])
    #expect(restarted.snapshot?.providers.last?.rows.first?.windows?.first?.pct == 91)
    restarted.setProvider("grok", hidden: false)
    #expect(restarted.displayProviders.map(\.id) == ["grok", "codex"])
    #expect(menu(restarted) == "grok")
}

@Test @MainActor func menuFollowsSavedModeWithoutChangingTheSelectedProvider() throws {
    let suite = UUID().uuidString
    let defaults = try #require(UserDefaults(suiteName: suite))
    defer { defaults.removePersistentDomain(forName: suite) }
    let model = UsageModel(configHomeOverride: "", pathDefaults: defaults)
    let fixture = URL(fileURLWithPath: #filePath).deletingLastPathComponent()
        .appending(path: "../../Fixtures/usage.json")
    model.snapshot = try UsageSnapshot.decodePreview(Data(contentsOf: fixture), now: model.summaryDate)
    let reading = try #require(model.menuReading)
    #expect(model.menuSummary == DockSummary.formatted(reading.percent))
    model.edgeDockValueMode = .remaining
    #expect(model.menuSummary == DockSummary.formatted(max(0, 100 - reading.percent)))
    #expect(model.menuReading?.provider.id == reading.provider.id)
    #expect(UsageModel(configHomeOverride: "", pathDefaults: defaults).edgeDockValueMode == .remaining)
}
