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
    let personal = tools[0].profiles[0]
    #expect(personal.active && personal.verified?.plan == "free" && personal.lastUsed != nil)
    let work = tools[0].profiles[1]
    #expect(work.needsLogin && work.pinned && work.email == nil && work.verified?.error == "not logged in")
    #expect(tools[1].profiles.isEmpty)
}

@Test func shortensPlansLikeTheCLI() {
    #expect(AccountStatus.shortPlan("self_serve_business_prolite") == "business")
    #expect(AccountStatus.shortPlan("claude_max") == "max")
    #expect(AccountStatus.shortPlan("Free") == "free")
    #expect(AccountStatus.shortPlan("some_plan") == "some plan")
}
