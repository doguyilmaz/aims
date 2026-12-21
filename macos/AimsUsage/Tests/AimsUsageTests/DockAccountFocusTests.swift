import Foundation
import Testing
import UsageCore

@testable import AimsUsage

@Test @MainActor func dockWindowsFollowTheAccountAndKeepAnUnavailablePreference() throws {
    let snapshot = try UsageSnapshot.decode(Data(#"""
        {"schemaVersion":1,"generatedAt":"2026-12-01T12:00:00Z","providers":[
          {"id":"codex","name":"Codex","installed":true,"rows":[
            {"id":"personal","name":"personal","windows":[{"label":"5h","pct":82}]},
            {"id":"work","name":"work","observedAt":"2026-12-01T12:00:00Z","windows":[{"label":"weekly","pct":45}]}
          ]}
        ]}
        """#.utf8))
    let provider = snapshot.providers[0]
    let work = DockAccountFocus.account("work")
    #expect(DockWindowFocus.options(for: provider) == [.automatic, .window("5h"), .window("7d")])
    #expect(DockWindowFocus.options(for: provider, account: work) == [.automatic, .window("7d")])
    #expect(DockWindowFocus.options(for: provider, account: work, including: .window("5h"))
        == [.automatic, .window("7d"), .window("5h")])
    let now = snapshot.generatedAt
    #expect(DockSummary(provider: provider, now: now, account: work).previewLabel == "45% used")
    #expect(DockSummary(provider: provider, now: now, valueMode: .remaining, account: work).previewLabel == "55% remaining")
    let missing = DockSummary(provider: provider, now: now, focus: .window("5h"), account: work)
    #expect(missing.previewLabel == "Limit not reported")
}

@Test @MainActor func grokProfileRowsKeepSeparatePickerValuesAndTrends() throws {
    let fixture = URL(fileURLWithPath: #filePath).deletingLastPathComponent()
        .appendingPathComponent("../../Fixtures/usage-grok-profiles.json")
    let snapshot = try UsageSnapshot.decode(Data(contentsOf: fixture))
    let provider = try #require(snapshot.displayProviders.first)
    #expect(provider.rows.map(\.id) == ["credits", "@credits", "work"])
    #expect(provider.rows.map(\.profile) == [nil, "credits", "work"])
    #expect(DockAccountFocus.all.canChoose(in: provider))
    #expect(DockAccountFocus.options(for: provider, including: .all) == [.all, .account("credits"), .account("work")])
    #expect(DockSummary(provider: provider, now: snapshot.generatedAt).value == "80%")

    let history = try #require(snapshot.history)
    for (name, rowID, points) in [("credits", "@credits", [19.0, 28.0]), ("work", "work", [51.0, 62.0])] {
        let focus = DockAccountFocus(savedValue: "account:\(name)")
        let row = try #require(focus.rows(in: provider).first)
        let window = try #require(row.windows?.first)
        #expect(focus.title(in: provider) == name.capitalized)
        #expect(focus.rows(in: provider).map(\.id) == [rowID])
        #expect(history.trend(provider: provider.id, row: row.id, window: window, now: snapshot.generatedAt)
            .points.map(\.percent) == points)
        #expect(DockSummary(provider: provider, now: snapshot.generatedAt, account: focus).percent == points.last)
    }
}

@Test @MainActor func dockAccountSelectionComposesWithWindowAndValuePreferences() throws {
    let snapshot = try UsageSnapshot.decode(
        Data(
            #"""
            {"schemaVersion":1,"generatedAt":"2026-11-15T00:00:00Z","providers":[{"id":"codex","name":"Codex","installed":true,"rows":[
              {"id":"personal","name":"personal","observedAt":"2026-11-15T00:00:00Z","windows":[{"label":"5h","pct":30},{"label":"7d","pct":90}]},
              {"id":"work","name":"work","observedAt":"2026-11-15T00:00:00Z","windows":[{"label":"5h","pct":10},{"label":"7d","pct":40}]}]}]}
            """#.utf8))
    let provider = snapshot.providers[0]
    #expect(DockSummary(provider: provider, now: snapshot.generatedAt).value == "90%")
    let work = DockSummary(provider: provider, now: snapshot.generatedAt, account: .account("work"))
    #expect(work.value == "40%")
    #expect(work.explanation.contains("Work"))
    #expect(!work.explanation.contains("across accounts"))
    #expect(
        DockSummary(
            provider: provider, now: snapshot.generatedAt, focus: .window("5h"),
            valueMode: .remaining, account: .account("work")
        ).value == "90%")
    #expect(
        DockSummary(
            provider: provider, now: snapshot.generatedAt, focus: .window("5h"),
            account: .account("personal")
        ).value == "30%")
    #expect(MenuSummary.value(snapshot: snapshot, now: snapshot.generatedAt, globalError: nil) == "90%")
    #expect(provider.rows.count == 2 && provider.rows[0].windows?.count == 2)
}

@Test @MainActor func chosenAccountNeverFallsBackToAnotherAccountsFreshOrFailedData() throws {
    let snapshot = try UsageSnapshot.decode(
        Data(
            #"""
            {"schemaVersion":1,"generatedAt":"2026-11-15T00:00:00Z","providers":[{"id":"claude","name":"Claude","installed":true,"rows":[
              {"id":"personal","name":"Personal","observedAt":"2026-11-14T20:00:00Z","windows":[{"label":"7d","pct":71,"resetsAt":"2026-11-16T00:00:00Z"}]},
              {"id":"work","name":"Work","observedAt":"2026-11-15T00:00:00Z","windows":[{"label":"7d","pct":12}]},
              {"id":"failed","name":"Failed","error":"Login unavailable","observedAt":"2026-11-15T00:00:00Z","windows":[{"label":"7d","pct":99}]}]}]}
            """#.utf8))
    let provider = snapshot.providers[0]
    #expect(DockSummary(provider: provider, now: snapshot.generatedAt).value == "12%")
    let personal = DockSummary(provider: provider, now: snapshot.generatedAt, account: .account("personal"))
    #expect(personal.value == "71%" && personal.isCached && personal.currentPercent == nil)
    let failed = DockSummary(provider: provider, now: snapshot.generatedAt, account: .account("failed"))
    #expect(failed.value == "99%" && failed.isCached && failed.currentPercent == nil)
    #expect(failed.badge == .issue(.failed))
    for id in ["missing", "Work"] {
        let unavailable = DockSummary(provider: provider, now: snapshot.generatedAt, account: .account(id))
        #expect(unavailable.value == "—" && unavailable.percent == nil)
    }
    let missing = DockAccountFocus.account("removed")
    #expect(DockAccountFocus.options(for: provider, including: missing).last == missing)
    #expect(missing.title(in: provider) == "Missing")
}

@Test @MainActor func dockAccountIDsRoundTripWithoutConfusingAllOrModelGroups() throws {
    for account in [DockAccountFocus.all, .account("personal"), .account("all"), .account("Work")] {
        #expect(DockAccountFocus(savedValue: account.id) == account)
    }
    #expect(DockAccountFocus(savedValue: nil) == .all)
    #expect(DockAccountFocus(savedValue: "account:") == .all)
    let snapshot = try UsageSnapshot.decode(
        Data(
            #"""
            {"schemaVersion":1,"generatedAt":"2026-11-15T00:00:00Z","providers":[
              {"id":"agy","name":"Antigravity","installed":true,"rows":[{"id":"gemini","name":"Gemini"},{"id":"claude","name":"Claude"}]},
              {"id":"claude","name":"Claude","installed":true,"rows":[{"id":"work","name":"work"}]}
            ]}
            """#.utf8))
    #expect(!DockAccountFocus.all.canChoose(in: snapshot.providers[0]))
    #expect(!DockAccountFocus.all.canChoose(in: snapshot.providers[1]))
    #expect(DockAccountFocus.account("removed").canChoose(in: snapshot.providers[1]))
    #expect(DockAccountFocus.account("work").title(in: snapshot.providers[1]) == "Work")
}

@Test @MainActor func selectedAccountDoesNotInheritAnotherAccountsBlockOrExpiredWindow() throws {
    let snapshot = try UsageSnapshot.decode(
        Data(
            #"""
            {"schemaVersion":1,"generatedAt":"2026-11-15T00:00:00Z","providers":[{"id":"codex","name":"Codex","installed":true,"rows":[
              {"id":"personal","name":"Personal","observedAt":"2026-11-15T00:00:00Z","windows":[{"label":"5h","pct":99,"resetsAt":"2026-11-14T23:00:00Z"},{"label":"7d","pct":12}]},
              {"id":"work","name":"Work","observedAt":"2026-11-15T00:00:00Z","windows":[{"label":"5h","pct":100,"limited":true}]}]}]}
            """#.utf8))
    let provider = snapshot.providers[0]
    #expect(DockSummary(provider: provider, now: snapshot.generatedAt).blocked)
    let personal = DockSummary(
        provider: provider, now: snapshot.generatedAt, valueMode: .remaining, account: .account("personal"))
    #expect(!personal.blocked && personal.value == "88%")
    #expect(
        DockSummary(provider: provider, now: snapshot.generatedAt, focus: .window("5h"), account: .account("personal"))
            .value == "—")
}

@Test @MainActor func focusedAccountFlagsOnlyItsOwnExpiringReset() throws {
    let snapshot = try UsageSnapshot.decode(
        Data(
            #"""
            {"schemaVersion":1,"generatedAt":"2026-12-03T00:00:00Z","providers":[{"id":"codex","name":"Codex","installed":true,"rows":[
              {"id":"personal","name":"personal","observedAt":"2026-12-03T00:00:00Z","windows":[{"label":"7d","pct":35}],
               "bankedResets":{"available":1,"credits":[{"id":"a","kind":"full","status":"available","title":"Full reset","expiresAt":"2026-12-04T08:00:00Z"}]}},
              {"id":"work","name":"work","observedAt":"2026-12-03T00:00:00Z","windows":[{"label":"7d","pct":40}],
               "bankedResets":{"available":1,"credits":[{"id":"b","kind":"full","status":"available","title":"Full reset","expiresAt":"2026-12-08T00:00:00Z"}]}}]}]}
            """#.utf8))
    let codex = snapshot.providers[0]
    let now = snapshot.generatedAt
    let deadlines = snapshot.resetDeadlines
    #expect(DockSummary(provider: codex, now: now, deadlines: deadlines).resetAlert?.deadline.rowID == "personal")
    let work = try #require(
        DockSummary(provider: codex, now: now, account: .account("work"), deadlines: deadlines).resetAlert)
    #expect(work.deadline.rowID == "work" && work.tone == .warning)
    #expect(
        DockSummary(provider: codex, now: now, account: .account("missing"), deadlines: deadlines).resetAlert == nil)
}

@Test @MainActor func openCodeProfileFocusKeepsEveryRowOfThatProfile() throws {
    let snapshot = try UsageSnapshot.decode(
        Data(
            #"""
            {"schemaVersion":1,"generatedAt":"2026-11-15T00:00:00Z","providers":[{"id":"opencode","name":"OpenCode","installed":true,"rows":[
              {"id":"work/go","name":"work · Go","profile":"work","observedAt":"2026-11-15T00:00:00Z","windows":[{"label":"5h","pct":20}]},
              {"id":"work/b1","name":"work · Team","profile":"work","observedAt":"2026-11-15T00:00:00Z","windows":[{"label":"budget","pct":70}]},
              {"id":"personal/go","name":"personal · Go","profile":"personal","observedAt":"2026-11-15T00:00:00Z","windows":[{"label":"5h","pct":5}]}]}]}
            """#.utf8))
    let provider = snapshot.providers[0]
    #expect(DockAccountFocus.supports(provider))
    #expect(DockAccountFocus.options(for: provider, including: .all) == [.all, .account("work"), .account("personal")])
    #expect(DockAccountFocus.account("work").rows(in: provider).map(\.id) == ["work/go", "work/b1"])
    #expect(DockSummary(provider: provider, now: snapshot.generatedAt, account: .account("work")).value == "70%")
}

@Test @MainActor func dockAccountCyclePersistsPickerOrderAndSkipsUnavailableChoices() throws {
    let suite = UUID().uuidString
    let defaults = try #require(UserDefaults(suiteName: suite))
    defer { defaults.removePersistentDomain(forName: suite) }
    let model = UsageModel(configHomeOverride: "", pathDefaults: defaults)
    let snapshot = try UsageSnapshot.decode(Data("""
    {"schemaVersion":1,"generatedAt":"2026-11-15T00:00:00Z","providers":[
      {"id":"codex","name":"Codex","installed":true,"rows":[{"id":"work","name":"work"},{"id":"home","name":"home"}]},
      {"id":"claude","name":"Claude","installed":true,"rows":[{"id":"solo","name":"solo"}]},
      {"id":"agy","name":"Antigravity","installed":true,"rows":[{"id":"a","name":"A"},{"id":"b","name":"B"}]}]}
    """.utf8))
    let codex = snapshot.providers[0]
    #expect(model.dockAccount(for: codex) == .all)
    for expected in [DockAccountFocus.account("work"), .account("home"), .all] {
        model.cycleDockAccount(for: codex)
        #expect(model.dockAccount(for: codex) == expected)
        let restored = UsageModel(configHomeOverride: "", pathDefaults: defaults)
        #expect(restored.dockAccount(for: codex) == expected)
    }
    for provider in snapshot.providers.dropFirst() {
        model.cycleDockAccount(for: provider)
        #expect(model.dockAccount(for: provider) == .all)
    }
    model.setDockAccount(.account("missing"), for: codex)
    model.cycleDockAccount(for: codex)
    #expect(model.dockAccount(for: codex) == .all)
}
