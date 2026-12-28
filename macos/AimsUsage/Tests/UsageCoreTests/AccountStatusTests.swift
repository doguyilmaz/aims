import Foundation
import Testing

@testable import UsageCore

@Test func readsAccountsAndWhatTheProviderSaid() throws {
    let tools = try ToolAccounts.decode(
        Data(
            #"""
            [{"tool":"claude","title":"Claude Code","installed":true,"active":"personal","profiles":[
              {"name":"personal","active":true,"pinned":false,"existing":false,"share":"all","dir":"/p","email":"a@example.com","plan":"pro","method":"claude.ai","loggedIn":true,"usable":true,"lastUsed":"2026-12-05T17:22:48.557313Z",
               "verified":{"email":"a@example.com","plan":"free","match":true}},
              {"name":"work","active":false,"pinned":true,"existing":true,"share":"all","dir":"/w","loggedIn":true,"needsLogin":true,"usable":false,"reasons":["needs login"],"readyAt":"2026-12-06T04:00:00Z",
               "verified":{"match":false,"error":"not logged in"}}]},
             {"tool":"codex","title":"Codex","installed":false}]
            """#.utf8))
    #expect(tools.map(\.id) == ["claude", "codex"])
    #expect(tools.allSatisfy { $0.kind == nil && $0.capabilities == nil })
    let personal = tools[0].profiles[0]
    #expect(personal.active && personal.verified?.plan == "free" && personal.lastUsed != nil)
    let work = tools[0].profiles[1]
    #expect(work.needsLogin && work.pinned && work.email == nil && work.verified?.error == "not logged in")
    #expect(tools[1].profiles.isEmpty)
}

@Test func statusWithMetersReadsProfileFieldsWithoutARequiredStrategy() throws {
    let tools = try ToolAccounts.decode(Data(#"""
        [{"tool":"codex","title":"Codex","kind":"tool","installed":true,"strategy":"order","profiles":null},
         {"tool":"grok","title":"Grok","kind":"meter","installed":true,"active":"personal",
          "capabilities":["login","logout","remove","use","hold"],"profiles":[
            {"name":"personal","active":true,"pinned":false,"existing":true,"dir":"/native/grok",
             "email":"personal@example.com","loggedIn":true,"usable":true,"held":false},
            {"name":"work","active":false,"pinned":false,"existing":false,"dir":"/profiles/grok/work",
             "email":"personal@example.com","loggedIn":true,"usable":false,"sameAs":"personal","held":true,
             "reasons":["on hold"],"thresholds":{"5h":95,"7d":95}}
          ]}]
        """#.utf8))
    #expect(tools[0].kind == "tool" && tools[0].strategy == "order" && tools[0].capabilities == nil)
    let grok = tools[1]
    #expect(grok.kind == "meter" && grok.strategy == nil)
    #expect(grok.capabilities == ["login", "logout", "remove", "use", "hold"])
    #expect(grok.profiles.map(\.name) == ["personal", "work"])
    let personal = grok.profiles[0], work = grok.profiles[1]
    #expect(personal.active && personal.existing && personal.usable && personal.email == "personal@example.com")
    #expect(work.held == true && !work.usable && work.sameAs == "personal" && work.reasons == ["on hold"])
}

@Test func readsModelLimitsUntilTheyEnd() throws {
    let account = try #require(ToolAccounts.decode(Data(#"""
        [{"tool":"claude","title":"Claude Code","installed":true,"profiles":[
          {"name":"work","active":true,"pinned":false,"dir":"/w","loggedIn":true,"usable":true,"modelLimits":[
            {"model":"Fable","readyAt":"2026-12-06T04:00:00Z","markedBy":"a session","detail":"out of Fable"},
            {"model":"Opus"}]}]}]
        """#.utf8)).first?.profiles.first)
    let end = try #require(account.modelLimits?.first?.readyAt)
    #expect(account.usable)
    #expect(account.modelLimits(at: end - 1).map(\.model) == ["Fable", "Opus"])
    #expect(account.modelLimits(at: end - 1).first?.detail == "out of Fable")
    #expect(account.modelLimits(at: end).map(\.model) == ["Opus"])
}

@Test func shortensPlansLikeTheCLI() {
    #expect(AccountStatus.shortPlan("self_serve_business_prolite") == "business")
    #expect(AccountStatus.shortPlan("claude_max") == "max")
    #expect(AccountStatus.shortPlan("Free") == "free")
    #expect(AccountStatus.shortPlan("some_plan") == "some plan")
}

@Test func readsHoldAndThresholds() throws {
    let tools = try ToolAccounts.decode(
        Data(
            #"""
            [{"tool":"claude","title":"Claude Code","installed":true,"profiles":[
              {"name":"personal","active":true,"pinned":false,"dir":"/p","loggedIn":true,"usable":true,
               "thresholds":{"5h":95,"7d":98},"held":false},
              {"name":"work","active":false,"pinned":false,"dir":"/w","loggedIn":true,"usable":false,"reasons":["on hold"],
               "thresholds":{"5h":95,"7d":80},"ownThresholds":{"5h":0,"7d":80},"held":true}]}]
            """#.utf8))
    let personal = tools[0].profiles[0], work = tools[0].profiles[1]
    #expect(personal.held == false && personal.thresholds == FailoverThresholds(short: 95, weekly: 98))
    #expect(personal.ownThresholds == FailoverThresholds(short: 0, weekly: 0))
    #expect(work.held == true && work.thresholds?.weekly == 80 && work.ownThresholds == FailoverThresholds(short: 0, weekly: 80))
    #expect(try FailoverThresholds.decode(Data(#"{"5h":90,"7d":98}"#.utf8)) == FailoverThresholds(short: 90, weekly: 98))
}

@Test func readsAnOlderCLIWithoutHoldOrThresholds() throws {
    let tools = try ToolAccounts.decode(
        Data(
            #"""
            [{"tool":"codex","title":"Codex","installed":true,"profiles":[
              {"name":"personal","active":true,"pinned":false,"dir":"/p","loggedIn":true,"usable":true}]}]
            """#.utf8))
    let personal = tools[0].profiles[0]
    #expect(personal.held == nil && personal.thresholds == nil)
    #expect(personal.ownThresholds == FailoverThresholds(short: 0, weekly: 0))
}

@Test func thePreviewFixtureShowsAHeldAccountAndAnOwnThreshold() throws {
    let fixture = URL(fileURLWithPath: #filePath).deletingLastPathComponent()
        .appendingPathComponent("../../Fixtures/status.json")
    let accounts = try ToolAccounts.decode(Data(contentsOf: fixture)).flatMap(\.profiles)
    #expect(accounts.contains { $0.held == true })
    #expect(accounts.contains { $0.ownThresholds.weekly != 0 })
}

@Test func strategyIsReadWhenTheCLIReportsIt() throws {
    let fixture = URL(fileURLWithPath: #filePath).deletingLastPathComponent()
        .appendingPathComponent("../../Fixtures/status.json")
    let tools = try ToolAccounts.decode(Data(contentsOf: fixture))
    #expect(tools.map(\.strategy) == ["reset-first", "order"])
    let old = try ToolAccounts.decode(Data(#"[{"tool":"claude","title":"Claude Code","installed":true}]"#.utf8))
    #expect(old[0].strategy == nil)
}

@Test func previewShiftsOnlyExampleDatesAndKeepsTheOriginalDuration() throws {
    let fixture = URL(fileURLWithPath: #filePath).deletingLastPathComponent()
        .appendingPathComponent("../../Fixtures/status.json")
    let data = try Data(contentsOf: fixture)
    let now = Date(timeIntervalSince1970: 2_000_000_000)
    let accounts = try ToolAccounts.decodePreview(data, now: now).flatMap(\.profiles)
    #expect(accounts.first { $0.name == "studio" }?.readyAt == now.addingTimeInterval(14 * 3600))
    #expect(accounts.first?.lastUsed == now.addingTimeInterval(-20 * 60))
    #expect(try ToolAccounts.decode(data).first?.profiles.first?.lastUsed != accounts.first?.lastUsed)
}
