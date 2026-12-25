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

private let codexAtWeeklyLimit = #"""
    {"schemaVersion":1,"generatedAt":"2026-12-03T00:00:00Z","providers":[{"id":"codex","name":"Codex","installed":true,"rows":[
      {"id":"personal","name":"personal","observedAt":"2026-12-03T00:00:00Z","windows":[{"label":"5h","pct":15,"resetsAt":"2026-12-03T03:00:00Z"},{"label":"7d","pct":35,"resetsAt":"2026-12-08T20:00:00Z"}],
       "bankedResets":{"available":2,"credits":[
         {"id":"a","kind":"full","status":"available","title":"Full reset (Weekly + 5 hr)","expiresAt":"2026-12-09T08:00:00Z"},
         {"id":"b","kind":"full","status":"available","title":"Full reset (Weekly + 5 hr)","expiresAt":"2026-12-20T00:00:00Z"}]}},
      {"id":"work","name":"work","observedAt":"2026-12-03T00:00:00Z","windows":[{"label":"5h","pct":20,"resetsAt":"2026-12-03T02:00:00Z"},{"label":"7d","pct":100,"resetsAt":"2026-12-07T00:00:00Z"}]}]}]}
    """#

@Test @MainActor func resetAlertTurnsYellowThenRedAtTheThresholds() {
    let now = Date(timeIntervalSince1970: 0)
    func tone(_ seconds: Double, _ thresholds: DockResetThresholds = .standard) -> BadgeTone? {
        DockResetAlert(
            deadlines: [
                ResetDeadline(
                    id: "x", providerID: "codex", rowID: "work", title: "Full reset",
                    date: now.addingTimeInterval(seconds), kind: .banked)
            ], providerID: "codex", account: .all, now: now, thresholds: thresholds)?.tone
    }
    #expect(tone(7 * 86_400) == nil)
    #expect(tone(7 * 86_400 - 60) == .warning)
    #expect(tone(5 * 86_400) == .warning)
    #expect(tone(5 * 86_400 + 2 * 3_600) == .warning)
    #expect(tone(3 * 86_400) == .warning)
    #expect(tone(3 * 86_400 - 60) == .critical)
    #expect(tone(3_600) == .critical)
    #expect(tone(-60) == nil)
    let custom = DockResetThresholds(yellowDays: 10, redDays: 4)
    #expect(tone(11 * 86_400, custom) == nil)
    #expect(tone(9 * 86_400, custom) == .warning)
    #expect(tone(4 * 86_400, custom) == .warning)
    #expect(tone(4 * 86_400 - 60, custom) == .critical)
}

@Test @MainActor func unsetResetThresholdPreferencesFallBackToSevenAndThreeDays() {
    let defaults = TestDefaults()
    #expect(DockResetThresholds.remembered(in: defaults) == .standard)
    defaults.set(9, forKey: "edgeDockResetYellowDays")
    defaults.set(2, forKey: "edgeDockResetRedDays")
    let stored = DockResetThresholds.remembered(in: defaults)
    #expect(stored.yellowDays == 9 && stored.redDays == 2)
    defaults.set("nope", forKey: "edgeDockResetYellowDays")
    defaults.set(4.5, forKey: "edgeDockResetRedDays")
    #expect(DockResetThresholds.remembered(in: defaults) == .standard)
}

@Test @MainActor func resetThresholdsStayWholeDaysWithinRangeAndRedNoLaterThanYellow() {
    #expect(DockResetThresholds.standard == DockResetThresholds(yellowDays: 7, redDays: 3))
    let low = DockResetThresholds(yellowDays: 0, redDays: -3)
    #expect(low.yellowDays == 1 && low.redDays == 1)
    let high = DockResetThresholds(yellowDays: 45, redDays: 40)
    #expect(high.yellowDays == 30 && high.redDays == 30)
    let crossed = DockResetThresholds(yellowDays: 3, redDays: 5)
    #expect(crossed.yellowDays == 3 && crossed.redDays == 3)
}

@Test @MainActor func dockFlagsTheSoonestBankedResetInTheFocusedScopeWithAnIconOnly() throws {
    let snapshot = try UsageSnapshot.decode(Data(codexAtWeeklyLimit.utf8))
    let codex = snapshot.providers[0]
    let deadlines = snapshot.resetDeadlines
    let now = snapshot.generatedAt
    let all = try #require(DockSummary(provider: codex, now: now, deadlines: deadlines).resetAlert)
    #expect(all.deadline == deadlines[0] && all.tone == .warning)
    #expect(DockResetBadge(alert: all, mini: false).symbol == "arrow.counterclockwise")
    let date = deadlines[0].date.formatted(.dateTime.day().month(.abbreviated).hour().minute())
    #expect(all.note(now: now) == "Full reset (Weekly + 5 hr) · expires \(date) (6d 8h)")
    let personal = DockSummary(provider: codex, now: now, account: .account("personal"), deadlines: deadlines)
    #expect(personal.resetAlert == all)
    #expect(personal.deadlineNote == "personal · Full reset (Weekly + 5 hr) · expires \(date) (6d 8h)")
    let red = DockSummary(
        provider: codex, now: now.addingTimeInterval(5 * 86_400), account: .account("personal"),
        deadlines: deadlines)
    #expect(red.resetAlert?.tone == .critical)
    let tighter = DockSummary(
        provider: codex, now: now, deadlines: deadlines,
        resetThresholds: DockResetThresholds(yellowDays: 5, redDays: 1))
    #expect(tighter.resetAlert == nil && tighter.deadlineNote == nil)
}

@Test @MainActor func accountAtItsLimitGetsNoRingBadge() throws {
    let snapshot = try UsageSnapshot.decode(Data(codexAtWeeklyLimit.utf8))
    let summary = DockSummary(
        provider: snapshot.providers[0], now: snapshot.generatedAt, account: .account("work"),
        deadlines: snapshot.resetDeadlines)
    #expect(summary.percent == 100)
    #expect(summary.resetAlert == nil && summary.deadlineNote == nil && summary.badge == nil)
}

@Test @MainActor func aSignInEndHasItsOwnThresholdsAndHidesNoOtherDeadline() throws {
    let snapshot = try UsageSnapshot.decode(Data(codexAtWeeklyLimit.utf8))
    let now = snapshot.generatedAt
    func summary(_ days: Double, _ others: [ResetDeadline] = []) -> DockSummary {
        let end = ResetDeadline(
            id: "login:codex/personal", providerID: "codex", rowID: "personal", title: "Sign-in ends",
            date: now.addingTimeInterval(days * 86_400), kind: .signIn)
        return DockSummary(
            provider: snapshot.providers[0], now: now, account: .account("personal"), deadlines: [end] + others,
            resetThresholds: DockResetThresholds(yellowDays: 30, redDays: 20))
    }
    #expect(summary(3).resetAlert == nil)
    #expect(summary(5, snapshot.resetDeadlines).resetAlert?.deadline.kind == .banked)
    let soon = try #require(summary(2, snapshot.resetDeadlines).resetAlert)
    #expect(soon.deadline.kind == .signIn && soon.tone == .warning)
    #expect(DockResetBadge(alert: soon, mini: false).symbol == "key.fill")
    #expect(soon.note(now: now).hasPrefix("Sign-in ends ") && soon.note(now: now).hasSuffix(" (2d 0h)"))
    #expect(summary(0.5).resetAlert?.tone == .critical)
    let text = ResetReminderNotifier.text(soon.deadline, provider: "Codex", left: "in 2 days")
    #expect(text.title == "Codex sign-in ends in 2 days" && text.body.hasPrefix("personal · "))
}

@Test @MainActor func remindersUseABellAndTheSameThresholds() throws {
    let snapshot = try UsageSnapshot.decode(Data(codexAtWeeklyLimit.utf8))
    let now = snapshot.generatedAt
    let reminder = ResetDeadline(
        id: "custom:r", providerID: "codex", rowID: "work", title: "Switch plan",
        date: now.addingTimeInterval(86_400), kind: .reminder)
    let summary = DockSummary(
        provider: snapshot.providers[0], now: now, account: .account("work"),
        deadlines: [reminder] + snapshot.resetDeadlines)
    let alert = try #require(summary.resetAlert)
    #expect(alert.deadline == reminder && alert.tone == .critical)
    #expect(DockResetBadge(alert: alert, mini: true).symbol == "bell.fill")
    #expect(alert.note(now: now).hasPrefix("Switch plan · due "))
    #expect(alert.note(now: now).hasSuffix(" (1d 0h)"))
    let far = ResetDeadline(
        id: "custom:f", providerID: "codex", rowID: "work", title: "Switch plan",
        date: now.addingTimeInterval(8 * 86_400), kind: .reminder)
    #expect(
        DockSummary(provider: snapshot.providers[0], now: now, account: .account("work"), deadlines: [far]).resetAlert
            == nil)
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

@Test @MainActor func automaticDockAccountSkipsExhaustedWindowsAndKeepsBlockedFallback() throws {
    let model = UsageModel(configHomeOverride: "", pathDefaults: TestDefaults())
    let snapshot = try UsageSnapshot.decode(Data("""
    {"schemaVersion":1,"generatedAt":"2026-11-13T00:00:00Z","providers":[
      {"id":"codex","name":"Codex","installed":true,"rows":[
        {"id":"home","name":"home","observedAt":"2026-11-13T00:00:00Z","windows":[{"label":"5h","pct":100},{"label":"7d","pct":2}]},
        {"id":"work","name":"work","observedAt":"2026-11-13T00:00:00Z","windows":[{"label":"5h","pct":0},{"label":"7d","pct":21}]}]},
      {"id":"claude","name":"Claude","installed":true,"rows":[
        {"id":"one","name":"one","observedAt":"2026-11-13T00:00:00Z","windows":[{"label":"7d","pct":100,"limited":true}]},
        {"id":"two","name":"two","observedAt":"2026-11-13T00:00:00Z","windows":[{"label":"7d","pct":100,"limited":true}]}]}]}
    """.utf8))
    let codex = snapshot.providers[0]
    let best = model.dockSummary(for: codex, now: snapshot.generatedAt)
    #expect(best.value == "21%")
    #expect(best.usedUp == ["Home"])
    #expect(best.explanation.contains("Work"))
    model.setDockAccount(.account("home"), for: codex)
    let home = model.dockSummary(for: codex, now: snapshot.generatedAt)
    #expect(home.value == "100%")
    #expect(home.monogram == "H")
    #expect(home.usedUp.isEmpty)
    let blocked = model.dockSummary(for: snapshot.providers[1], now: snapshot.generatedAt)
    #expect(blocked.blocked)
    #expect(blocked.usedUp.isEmpty)
    #expect(blocked.value == "Blocked")
}

@Test @MainActor func automaticDockPoolNamesOnlyOtherActiveLimits() throws {
    let model = UsageModel(configHomeOverride: "", pathDefaults: TestDefaults())
    let snapshot = try UsageSnapshot.decode(Data("""
    {"schemaVersion":1,"generatedAt":"2026-11-13T00:00:00Z","providers":[
      {"id":"agy","name":"Antigravity","installed":true,"rows":[
        {"id":"third","name":"Claude and GPT models","observedAt":"2026-11-13T00:00:00Z","windows":[
          {"label":"5h","pct":99,"limited":true,"resetsAt":"2026-11-13T00:01:00Z"},{"label":"7d","pct":15}]},
        {"id":"gemini","name":"Gemini Models","observedAt":"2026-11-13T00:00:00Z","windows":[{"label":"7d","pct":37}]}]}]}
    """.utf8))
    let provider = snapshot.providers[0]
    let best = model.dockSummary(for: provider, now: snapshot.generatedAt)
    #expect(best.value == "37%")
    #expect(best.monogram == "G")
    #expect(best.explanation.contains("Gemini"))
    #expect(best.usedUp == ["Claude / GPT"])
    #expect(best.explanation.contains("Claude / GPT used up"))
    let reset = model.dockSummary(for: provider, now: snapshot.generatedAt.addingTimeInterval(60))
    #expect(reset.value == "37%")
    #expect(reset.usedUp.isEmpty)
}
