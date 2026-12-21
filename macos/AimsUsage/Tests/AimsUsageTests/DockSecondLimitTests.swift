import Foundation
import Testing
import UsageCore

@testable import AimsUsage

@MainActor @Test func dockSecondLimitFollowsTheRankedAccountAndPreservesDuo() throws {
    let defaults = TestDefaults()
    func make() -> UsageModel { UsageModel(configHomeOverride: "", pathDefaults: defaults) }
    let model = make()
    #expect(model.edgeDockSecondLimit == .off)
    let snapshot = try UsageSnapshot.decode(Data(#"""
        {"schemaVersion":1,"generatedAt":"2026-12-01T12:00:00Z","providers":[
          {"id":"codex","name":"Codex","installed":true,"rows":[
            {"id":"blue","name":"Blue","observedAt":"2026-12-01T12:00:00Z","windows":[{"label":"5h","pct":90},{"label":"7d","pct":85}]},
            {"id":"red","name":"Red","observedAt":"2026-12-01T12:00:00Z","windows":[
              {"label":"5h","pct":18,"resetsAt":"2026-12-01T14:00:00Z"},{"label":"weekly","pct":75,"resetsAt":"2026-12-03T12:00:00Z"}]}
          ]}]}
        """#.utf8))
    func summary() -> DockSummary { model.dockSummary(for: snapshot.providers[0], now: snapshot.generatedAt) }
    #expect(summary().value == "75%")
    for mode in [DockSecondLimit.bar, .innerRing] {
        model.edgeDockSecondLimit = mode
        #expect(make().edgeDockSecondLimit == mode)
        let reading = summary()
        #expect(reading.value == "18%" && reading.secondaryLimit?.percent == 75)
        #expect(reading.monogram == "R")
        let label = reading.readingLabel(dual: false, now: snapshot.generatedAt)
        #expect(label.contains("5h 18% used · resets") && label.contains("7d 75% used · resets"))
    }
    model.edgeDockStyle = .dual
    #expect(summary().value == "75%" && summary().secondaryLimit == nil)
    #expect(summary().dualLimits.map(\.percent) == [18, 75])
    defaults.set("unknown", forKey: "edgeDockSecondLimit")
    #expect(make().edgeDockSecondLimit == .off)
}

@MainActor @Test func dockSecondLimitKeepsWindowStateAndResetSeparate() throws {
    let short = #"{"label":"daily","pct":25}"#
    let long = #"{"label":"month","pct":100,"limited":true}"#
    func summary(_ windows: String, focus: DockWindowFocus = .automatic, stale: Bool = false) throws -> DockSummary {
        let snapshot = try UsageSnapshot.decode(Data("""
        {"schemaVersion":1,"generatedAt":"2026-12-01T12:00:00Z","providers":[
          {"id":"sample","name":"Sample","installed":true,"rows":[
            {"id":"red","name":"Red","observedAt":"2026-12-01T12:00:00Z","windows":[\(windows)]}]}]}
        """.utf8))
        return DockSummary(provider: snapshot.providers[0], now: snapshot.generatedAt.addingTimeInterval(stale ? 3600 : 0),
                           focus: focus, valueMode: .remaining, secondLimit: .bar)
    }
    let exhausted = try summary(short + "," + long)
    #expect(!exhausted.blocked && exhausted.value == "75%")
    #expect(exhausted.secondaryExhausted && exhausted.secondaryLimit?.percent == 0)
    let full = try summary(short + #",{"label":"7d","pct":100}"#)
    #expect(full.secondaryExhausted)
    let blocked = try summary(#"{"label":"5h","pct":100,"limited":true},{"label":"7d","pct":20}"#)
    #expect(blocked.blocked && blocked.secondaryLimit?.percent == 80)
    let cached = try summary(short + "," + long, stale: true)
    #expect(cached.isCached && !cached.secondaryExhausted && cached.secondaryLimit?.percent == 0)
    let tie = try summary(short + #",{"label":"7d","pct":25}"#)
    #expect(tie.primaryLimit?.label == "1d" && tie.secondaryLimit?.label == "7d")
    let explicit = try summary(short + "," + long, focus: .window("month"))
    #expect(explicit.blocked && explicit.secondLimit == .off)
    let weekly = try summary(#"{"label":"7d","pct":40}"#)
    #expect(weekly.longOnly && weekly.value == "60%" && weekly.secondaryLimit?.percent == 60)
    #expect(weekly.readingLabel(dual: false, now: .now) == "7d 60% remaining")
    let monthly = try summary(long)
    #expect(monthly.longOnly && monthly.blocked && monthly.secondaryExhausted)
    let restarted = try summary(#"{"label":"5h","pct":80,"resetsAt":"2026-12-01T11:00:00Z"},{"label":"7d","pct":40}"#)
    #expect(!restarted.longOnly && restarted.displayPercent == nil && restarted.secondaryLimit?.percent == 60)
    for windows in ["", short, #"{"label":"budget","pct":40}"#, short + #",{"label":"7d","pct":0,"pctUnknown":true}"#,
                    short + #",{"label":"7d","pct":48,"resetsAt":"2026-12-01T11:00:00Z"}"#] {
        #expect(try summary(windows).secondaryLimit == nil)
    }
}
