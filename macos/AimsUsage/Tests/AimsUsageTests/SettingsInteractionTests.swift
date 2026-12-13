import Foundation
import Testing
import UsageCore

@testable import AimsUsage

@MainActor @Test func dragReordersBothWaysAndIgnoresCancelledOrStaleDrops() {
    let ids = ["claude", "codex", "kiro"]
    let rows = Dictionary(uniqueKeysWithValues: ids.enumerated().map { index, id in
        (id, CGRect(x: 20, y: 54 * index, width: 340, height: 44))
    })
    let down = ProviderDrag(source: "claude", location: CGPoint(x: 110, y: 130))
    #expect(down.move(in: ids, rows: rows)?.from == 0)
    #expect(down.move(in: ids, rows: rows)?.to == 3)
    let up = ProviderDrag(source: "kiro", location: CGPoint(x: 110, y: 25))
    #expect(up.move(in: ids, rows: rows)?.from == 2)
    #expect(up.move(in: ids, rows: rows)?.to == 0)
    #expect(down.move(in: ["codex", "kiro"], rows: rows) == nil)
    #expect(down.move(in: ["claude", "codex"], rows: rows) == nil)
    #expect(ProviderDrag(source: "claude", location: .zero).move(in: ids, rows: rows) == nil)
    #expect(ProviderDrag(source: "kiro", location: down.location).move(in: ids, rows: rows) == nil)
}

@MainActor @Test func sessionPreviewUsesCLIChoiceAndNeverGuessesFromDefaultOrOrder() throws {
    func choice(_ next: String?, held: Bool = false, usable: Bool = true) throws -> SessionChoice? {
        let payload: [String: Any] = [
            "tool": "codex", "title": "Codex", "installed": true, "strategy": "reset-first",
            "profiles": [
                ["name": "first", "active": true, "pinned": false, "dir": "/first", "usable": true],
                ["name": "work", "active": false, "pinned": false, "dir": "/work", "usable": usable, "held": held, "loggedIn": true],
            ],
        ]
        var data = payload
        data["nextSession"] = next
        let tools = try ToolAccounts.decode(JSONSerialization.data(withJSONObject: [data]))
        return SessionChoice(try #require(tools.first))
    }
    #expect(try choice("work")?.name == "work")
    #expect(try choice("work")?.reason.contains("weekly") == true)
    #expect(try choice(nil) == nil)
    #expect(try choice("removed") == nil)
    #expect(try choice("work", held: true) == nil)
    #expect(try choice("work", usable: false) == nil)
}

@MainActor @Test func checksOfferProfileNavigationOnlyForRelevantIssues() throws {
    let json = #"""
        {"schemaVersion":"1.0.0","checks":[
            {"id":"claude/work/login","status":"fail","message":"Login"},
            {"id":"codex/work/login","status":"ok","message":"Signed in"},
            {"id":"codex/binary","status":"fail","message":"Missing"},
            {"id":"other/work/login","status":"fail","message":"Unknown"}
        ]}
        """#
    let report = try JSONDecoder().decode(DoctorReport.self, from: Data(json.utf8))
    #expect(report.checks.compactMap(\.affectedProfile) == [.profile("claude", "work")])
}

@MainActor @Test func twentyProfilesRemainSearchableIncludingLongNamesAndExpiredLogins() throws {
    let profiles: [[String: Any]] = (0..<20).map { index in
        ["name": "international-engineering-team-\(index)", "dir": "/tmp/\(index)", "active": index == 0,
         "pinned": false, "usable": index != 19, "needsLogin": index == 19]
    }
    let payload: [String: Any] = ["tool": "claude", "title": "Claude", "installed": true, "profiles": profiles]
    let tools = try ToolAccounts.decode(JSONSerialization.data(withJSONObject: [payload]))
    func directory(_ filter: ProfileFilter) -> ProfileDirectory {
        ProfileDirectory(tools: tools, providers: [], filter: filter, verification: { _, _ in nil })
    }
    #expect(directory(ProfileFilter()).groups.first?.profiles.count == 20)
    let filtered = directory(ProfileFilter(text: "claude team-19", onlyAttention: true))
    #expect(filtered.groups.first?.profiles.map(\.name) == ["international-engineering-team-19"])
    #expect(directory(ProfileFilter(text: "no such profile")).isEmpty)
}
