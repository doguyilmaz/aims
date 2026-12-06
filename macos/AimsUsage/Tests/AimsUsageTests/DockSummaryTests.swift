import Foundation
import Testing

@testable import AimsUsage
@testable import UsageCore

@Test @MainActor func dockUsesOnlyCurrentReadingsWithoutChangingStoredWindows() throws {
    let snapshot = try UsageSnapshot.decode(
        Data(
            #"""
            {"schemaVersion":1,"generatedAt":"2026-11-13T00:00:00Z","providers":[{"id":"codex","name":"Codex","installed":true,"rows":[
              {"id":"old","name":"Old","observedAt":"2026-11-12T00:00:00Z","windows":[{"label":"7d","pct":99}]},
              {"id":"fresh","name":"Fresh","observedAt":"2026-11-12T23:59:00Z","windows":[{"label":"passed","pct":100,"resetsAt":"2026-11-12T23:00:00Z"},{"label":"7d","pct":41,"resetsAt":"2026-11-14T00:00:00Z"}]}]}]}
            """#.utf8))
    let provider = snapshot.providers[0]
    let summary = DockSummary(provider: provider, now: snapshot.generatedAt)
    #expect(summary.percent == 41)
    #expect(summary.value == "41%")
    #expect(!summary.isCached)
    #expect(summary.currentPercent == 41)
    #expect(DockSummary(provider: provider, now: snapshot.generatedAt, globalError: "CLI failed").percent == nil)
    #expect(provider.rows[0].windows?.first?.pct == 99)
    #expect(provider.rows[1].windows?.first?.pct == 100)
}

@Test @MainActor func unknownOrFailedDockReadingsNeverBecomeZeroAndBlockingStaysExplicit() throws {
    let snapshot = try UsageSnapshot.decode(
        Data(
            #"""
            {"schemaVersion":1,"generatedAt":"2026-11-13T00:00:00Z","providers":[
              {"id":"unknown","name":"Unknown","installed":true,"rows":[{"id":"a","name":"A","observedAt":"2026-11-12T23:59:00Z","windows":[{"label":"budget","pct":0,"pctUnknown":true}]}]},
              {"id":"blocked","name":"Blocked","installed":true,"rows":[{"id":"a","name":"A","observedAt":"2026-11-12T23:59:00Z","windows":[{"label":"budget","pct":0,"pctUnknown":true,"limited":true}]}]},
              {"id":"error","name":"Error","installed":true,"error":"refresh failed","rows":[{"id":"a","name":"A","observedAt":"2026-11-12T23:59:00Z","windows":[{"label":"7d","pct":77}]}]}
            ]}
            """#.utf8))
    #expect(DockSummary(provider: snapshot.providers[0], now: snapshot.generatedAt).value == "—")
    let blocked = DockSummary(provider: snapshot.providers[1], now: snapshot.generatedAt)
    #expect(blocked.percent == nil)
    #expect(blocked.value == "Blocked")
    let failed = DockSummary(provider: snapshot.providers[2], now: snapshot.generatedAt)
    #expect(failed.percent == 77)
    #expect(failed.isCached)
    #expect(failed.currentPercent == nil)
    #expect(failed.explanation.hasPrefix("refresh failed · "))
}

@Test @MainActor func failedRefreshWithoutAnActiveWindowExplainsTheFailure() throws {
    let snapshot = try UsageSnapshot.decode(
        Data(
            #"""
            {"schemaVersion":1,"generatedAt":"2026-11-13T00:00:00Z","providers":[
              {"id":"grok","name":"Grok","installed":true,"error":"Grok is signed out. Run grok login to sign in.","rows":[{"id":"credits","name":"credits","observedAt":"2026-11-10T00:00:00Z","windows":[{"label":"7d","pct":100,"resetsAt":"2026-11-11T00:00:00Z"}]}]}
            ]}
            """#.utf8))
    let summary = DockSummary(provider: snapshot.providers[0], now: snapshot.generatedAt)
    #expect(summary.value == "—")
    #expect(summary.explanation == "Grok is signed out. Run grok login to sign in.")
}

@Test @MainActor func staleClaudeKeepsLastKnownUsageInsteadOfBecomingMissing() throws {
    let snapshot = try UsageSnapshot.decode(
        Data(
            #"""
            {"schemaVersion":1,"generatedAt":"2026-11-14T12:45:00Z","providers":[{"id":"claude","name":"Claude","installed":true,"rows":[
              {"id":"personal","name":"personal","observedAt":"2026-11-13T10:31:00Z","windows":[{"label":"5h","pct":100,"resetsAt":"2026-11-13T11:20:00Z"},{"label":"7d","pct":41,"resetsAt":"2026-11-16T17:00:00Z"}]},
              {"id":"work","name":"work","observedAt":"2026-11-14T10:19:00Z","windows":[{"label":"5h","pct":5,"resetsAt":"2026-11-14T14:10:00Z"},{"label":"7d","pct":80,"resetsAt":"2026-11-15T04:00:00Z"}]}]}]}
            """#.utf8))
    let summary = DockSummary(provider: snapshot.providers[0], now: snapshot.generatedAt)
    #expect(summary.percent == 80)
    #expect(summary.value == "80%")
    #expect(summary.isCached)
    #expect(summary.currentPercent == nil)
    #expect(MenuSummary.value(snapshot: snapshot, now: snapshot.generatedAt, globalError: nil) == nil)
    #expect(snapshot.providers[0].rows[0].windows?.first?.pct == 100)
}

@Test @MainActor func cachedZeroIsKnownButUnknownExpiredAndFutureReadingsStayUnavailable() throws {
    let snapshot = try UsageSnapshot.decode(
        Data(
            #"""
            {"schemaVersion":1,"generatedAt":"2026-11-14T12:45:00Z","providers":[
              {"id":"zero","name":"Zero","installed":true,"rows":[{"id":"a","name":"A","observedAt":"2026-11-13T10:00:00Z","windows":[{"label":"7d","pct":0,"resetsAt":"2026-11-15T00:00:00Z"}]}]},
              {"id":"unknown","name":"Unknown","installed":true,"rows":[{"id":"a","name":"A","observedAt":"2026-11-13T10:00:00Z","windows":[{"label":"7d","pct":0,"pctUnknown":true,"resetsAt":"2026-11-15T00:00:00Z"}]}]},
              {"id":"expired","name":"Expired","installed":true,"rows":[{"id":"a","name":"A","observedAt":"2026-11-13T10:00:00Z","windows":[{"label":"5h","pct":100,"resetsAt":"2026-11-14T12:45:00Z"}]}]},
              {"id":"future","name":"Future","installed":true,"rows":[{"id":"a","name":"A","observedAt":"2026-11-15T00:00:00Z","windows":[{"label":"7d","pct":99,"resetsAt":"2026-11-16T00:00:00Z"}]}]}
            ]}
            """#.utf8))
    let zero = DockSummary(provider: snapshot.providers[0], now: snapshot.generatedAt)
    #expect(zero.value == "0%")
    #expect(zero.isCached)
    for provider in snapshot.providers.dropFirst() {
        let summary = DockSummary(provider: provider, now: snapshot.generatedAt)
        #expect(summary.percent == nil)
        #expect(summary.value == "—")
        #expect(!summary.isCached)
    }
}

@Test @MainActor func cardShowsTheProviderErrorOnlyWhenNoWindowIsCurrent() throws {
    let snapshot = try UsageSnapshot.decode(
        Data(
            #"""
            {"schemaVersion":1,"generatedAt":"2026-11-13T00:00:00Z","providers":[
              {"id":"grok","name":"Grok","installed":true,"error":"Grok is signed out. Run grok login to sign in.","rows":[{"id":"credits","name":"credits","windows":[{"label":"7d","pct":100,"resetsAt":"2026-11-11T00:00:00Z"}]}]},
              {"id":"kiro","name":"Kiro","installed":true,"error":"refresh failed","rows":[{"id":"credits","name":"credits","windows":[{"label":"month","pct":0,"resetsAt":"2026-12-01T00:00:00Z"}]}]},
              {"id":"agy","name":"Antigravity","installed":true,"error":"Antigravity is signed out. Run agy to sign in.","rows":[]},
              {"id":"opencode","name":"OpenCode","installed":true,"rows":[]}
            ]}
            """#.utf8))
    let notices = snapshot.providers.map { CompactProviderCard.notice($0, now: snapshot.generatedAt) }
    #expect(
        notices == [
            "Grok is signed out. Run grok login to sign in.", nil, "Antigravity is signed out. Run agy to sign in.",
            "No reading yet",
        ])
}

@Test @MainActor func dockBadgeNamesWhatTheFocusedReadingNeeds() throws {
    let snapshot = try UsageSnapshot.decode(
        Data(
            #"""
            {"schemaVersion":1,"generatedAt":"2026-11-13T00:00:00Z","providers":[
              {"id":"claude","name":"Claude","installed":true,"rows":[
                {"id":"personal","name":"personal","observedAt":"2026-11-12T23:59:00Z","windows":[{"label":"7d","pct":41,"resetsAt":"2026-11-14T00:00:00Z"}]},
                {"id":"work","name":"work","observedAt":"2026-11-12T23:00:00Z","error":"login","errorKind":"signIn","windows":[{"label":"7d","pct":80,"resetsAt":"2026-11-14T00:00:00Z"}]}]},
              {"id":"agy","name":"Antigravity","installed":true,"error":"Update Antigravity","errorKind":"update","rows":[]},
              {"id":"grok","name":"Grok","installed":true,"error":"Not here","errorKind":"unsupported","rows":[{"id":"credits","name":"credits","observedAt":"2026-11-12T23:59:00Z","windows":[{"label":"plan","pct":5,"resetsAt":"2026-11-20T00:00:00Z"}]}]},
              {"id":"kiro","name":"Kiro","installed":true,"error":"boom","errorKind":"somethingNew","rows":[]},
              {"id":"opencode","name":"OpenCode","installed":true,"rows":[{"id":"a","name":"A","observedAt":"2026-11-12T00:00:00Z","windows":[{"label":"7d","pct":9,"resetsAt":"2026-11-20T00:00:00Z"}]}]}
            ]}
            """#.utf8))
    let now = snapshot.generatedAt
    let claude = snapshot.providers[0]
    let all = DockSummary(provider: claude, now: now)
    #expect(all.badge == .issue(.signIn))
    #expect(all.value == "41%")
    let personal = DockSummary(provider: claude, now: now, account: .account("personal"))
    #expect(personal.badge == nil)
    let work = DockSummary(provider: claude, now: now, account: .account("work"))
    #expect(work.badge == .issue(.signIn))
    #expect(work.value == "80%")
    #expect(work.isCached)
    #expect(work.explanation.hasPrefix("Work needs to sign in again · "))
    #expect(DockSummary(provider: snapshot.providers[1], now: now).badge == .issue(.update))
    #expect(DockSummary(provider: snapshot.providers[2], now: now).badge == .cached)
    #expect(DockSummary(provider: snapshot.providers[3], now: now).badge == .issue(.failed))
    #expect(DockSummary(provider: snapshot.providers[4], now: now).badge == .cached)
    #expect(DockSummary(provider: claude, now: now, globalError: "CLI failed").badge == .issue(.failed))
}

@Test @MainActor func accountMonogramShowsOnlyForAFocusedAccount() throws {
    let snapshot = try UsageSnapshot.decode(
        Data(
            #"""
            {"schemaVersion":1,"generatedAt":"2026-11-13T00:00:00Z","providers":[
              {"id":"claude","name":"Claude","installed":true,"rows":[{"id":"personal","name":"personal"},{"id":"work","name":"work"},{"id":"work/fable","name":"work · Fable"}]}
            ]}
            """#.utf8))
    let claude = snapshot.providers[0]
    #expect(DockAccountFocus.all.monogram(in: claude) == nil)
    #expect(DockAccountFocus.account("missing").monogram(in: claude) == nil)
    #expect(DockAccountFocus.account("personal").monogram(in: claude) == "P")
    #expect(DockAccountFocus.account("work").monogram(in: claude) == "W")
}

@Test @MainActor func dockFlagsOnlyBankedResetsDueWithinThreeDaysForTheFocusedAccount() throws {
    let snapshot = try UsageSnapshot.decode(
        Data(
            #"""
            {"schemaVersion":1,"generatedAt":"2026-12-03T00:00:00Z","providers":[
              {"id":"claude","name":"Claude","installed":true,"rows":[
                {"id":"personal","name":"personal","bankedResets":{"available":1,"credits":[{"id":"p","kind":"full","status":"available","expiresAt":"2026-12-06T01:00:00Z"}]}},
                {"id":"work","name":"work","bankedResets":{"available":1,"credits":[{"id":"w","kind":"full","status":"available","expiresAt":"2026-12-05T00:00:00Z"}]}}]}]}
            """#.utf8))
    let claude = snapshot.providers[0]
    let deadlines = snapshot.resetDeadlines
    let now = snapshot.generatedAt
    let all = DockSummary(provider: claude, now: now, deadlines: deadlines)
    #expect(all.deadline == DockDeadline(limit: false, rowID: "work", date: deadlines[0].date))
    let badge = DockResetBadge(deadline: try #require(all.deadline), now: now, mini: false)
    #expect(badge.text == "2d" && badge.tone == .warning)
    #expect(
        DockSummary(provider: claude, now: now, account: .account("work"), deadlines: deadlines).deadlineNote
            == "Banked reset (work) expires in 2d")
    #expect(
        DockSummary(provider: claude, now: now, account: .account("personal"), deadlines: deadlines).deadline == nil)
}

private let codexAtWeeklyLimit = #"""
    {"schemaVersion":1,"generatedAt":"2026-12-03T00:00:00Z","providers":[{"id":"codex","name":"Codex","installed":true,"rows":[
      {"id":"personal","name":"personal","observedAt":"2026-12-03T00:00:00Z","windows":[{"label":"5h","pct":15,"resetsAt":"2026-12-03T03:00:00Z"},{"label":"7d","pct":35,"resetsAt":"2026-12-08T20:00:00Z"}],
       "bankedResets":{"available":2,"credits":[
         {"id":"a","kind":"full","status":"available","title":"Full reset (Weekly + 5 hr)","expiresAt":"2026-12-09T08:00:00Z"},
         {"id":"b","kind":"full","status":"available","title":"Full reset (Weekly + 5 hr)","expiresAt":"2026-12-20T00:00:00Z"}]}},
      {"id":"work","name":"work","observedAt":"2026-12-03T00:00:00Z","windows":[{"label":"5h","pct":20,"resetsAt":"2026-12-03T02:00:00Z"},{"label":"7d","pct":100,"resetsAt":"2026-12-07T00:00:00Z"}]}]}]}
    """#

@Test @MainActor func dockShowsWhenAnAccountAtItsLimitIsBackInsteadOfAFarBankedReset() throws {
    let snapshot = try UsageSnapshot.decode(Data(codexAtWeeklyLimit.utf8))
    let codex = snapshot.providers[0]
    let deadlines = snapshot.resetDeadlines
    let now = snapshot.generatedAt
    for focus in [DockWindowFocus.automatic, .window("7d")] {
        let summary = DockSummary(provider: codex, now: now, focus: focus, deadlines: deadlines)
        let deadline = try #require(summary.deadline)
        #expect(deadline.limit && deadline.rowID == "work")
        let badge = DockResetBadge(deadline: deadline, now: now, mini: false)
        #expect(badge.text == "4d" && badge.tone == .info)
        #expect(summary.deadlineNote == "work weekly limit resets in 4d")
    }
    #expect(DockSummary(provider: codex, now: now, focus: .window("5h"), deadlines: deadlines).deadline == nil)
}

@Test @MainActor func dockShowsTheEarlierOfALimitResetAndAnExpiringReset() throws {
    let snapshot = try UsageSnapshot.decode(Data(codexAtWeeklyLimit.utf8))
    let codex = snapshot.providers[0]
    let deadlines = snapshot.resetDeadlines
    let now = snapshot.generatedAt
    let reminder = ResetDeadline(
        id: "custom:r", providerID: "codex", rowID: "work", title: "Switch plan",
        date: now.addingTimeInterval(86_400), banked: false)
    let sooner = DockSummary(provider: codex, now: now, deadlines: [reminder] + deadlines)
    #expect(sooner.deadline == DockDeadline(limit: false, rowID: "work", date: reminder.date))
    #expect(sooner.deadlineNote == "Switch plan (work) reminder due in 1d")
    #expect(DockResetBadge(deadline: try #require(sooner.deadline), now: now, mini: false).tone == .critical)

    let later = now.addingTimeInterval(3.5 * 86_400)
    let limit = DockSummary(provider: codex, now: later, deadlines: deadlines)
    #expect(limit.deadline?.limit == true)
    #expect(DockResetBadge(deadline: try #require(limit.deadline), now: later, mini: false).text == "12h")
    let banked = DockSummary(provider: codex, now: later, account: .account("personal"), deadlines: deadlines)
    #expect(banked.deadline == DockDeadline(limit: false, rowID: "personal", date: deadlines[0].date))
    #expect(banked.deadlineNote == "Full reset (Weekly + 5 hr) (personal) expires in 2d")
}

@Test @MainActor func accountAtSeveralLimitsIsBackWhenTheLastOneResets() throws {
    let snapshot = try UsageSnapshot.decode(
        Data(
            #"""
            {"schemaVersion":1,"generatedAt":"2026-12-03T00:00:00Z","providers":[{"id":"codex","name":"Codex","installed":true,"rows":[
              {"id":"work","name":"work","observedAt":"2026-12-03T00:00:00Z","windows":[{"label":"5h","pct":100,"resetsAt":"2026-12-03T02:00:00Z"},{"label":"7d","pct":40,"limited":true,"resetsAt":"2026-12-05T06:00:00Z"}]}]}]}
            """#.utf8))
    let now = snapshot.generatedAt
    let summary = DockSummary(provider: snapshot.providers[0], now: now, focus: .window("5h"))
    let deadline = try #require(summary.deadline)
    #expect(DockResetBadge(deadline: deadline, now: now, mini: false).text == "2d")
    #expect(summary.deadlineNote == "work weekly limit resets in 2d")
}

@Test @MainActor func resetBadgeRoundsHoursUpOnTheLastDayAndWholeDaysDown() throws {
    let now = Date(timeIntervalSince1970: 0)
    func text(_ seconds: Double) -> String {
        DockResetBadge(
            deadline: DockDeadline(limit: false, rowID: "work", date: now.addingTimeInterval(seconds)), now: now,
            mini: false
        ).text
    }
    #expect(text(5 * 3_600 + 60) == "6h")
    #expect(text(86_400 - 60) == "1d")
    #expect(text(86_400) == "1d")
    #expect(text(2.5 * 86_400) == "2d")
    #expect(text(4 * 86_400) == "4d")
    #expect(text(6 * 86_400 + 8 * 3_600) == "6d")
}

@Test @MainActor func accountNamesStartWithACapitalAndKeepModelGroupNames() throws {
    let snapshot = try UsageSnapshot.decode(
        Data(
            #"""
            {"schemaVersion":1,"generatedAt":"2026-11-13T00:00:00Z","providers":[{"id":"claude","name":"Claude","installed":true,"rows":[
              {"id":"work","name":"work"},{"id":"work/fable","name":"work · Fable"},{"id":"team","name":"team"},{"id":"g","name":"Claude and GPT models"}]}]}
            """#.utf8))
    #expect(
        snapshot.providers[0].rows.map(ProviderStyle.accountName) == ["Work", "Work · Fable", "Team", "Claude / GPT"])
}
