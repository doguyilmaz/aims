import Foundation
import Testing
import UsageCore
@testable import AimsUsage

@Test @MainActor func accountStatusShowsLoginAndIdentityIssuesBeforeRotation() throws {
    #expect(try availability().text == "Ready")
    #expect(try availability(["held": true, "usable": false]).text == "Paused")
    #expect(try availability(["sameAs": "personal", "held": true]).text == "Same account as personal")
    #expect(try availability(["stale": true, "sameAs": "personal"]).text == "Shows an earlier login’s details")
    #expect(try availability(["needsLogin": true, "stale": true]).text == "Needs login")
    #expect(try availability(["loggedIn": false]).text == "Needs login")
    #expect(try availability(["usable": false]).text == "Not checked yet")
}

@Test @MainActor func accountTellsAboutASignInThatEndsSoonWhileItStillWorks() throws {
    let now = Date(timeIntervalSince1970: 0)
    func end(_ days: Double, _ values: [String: Any] = [:]) throws -> Date? {
        let date = now.addingTimeInterval(days * 86_400)
        return try account(["loginEndsAt": date.ISO8601Format()].merging(values) { _, new in new }).loginEnd(at: now)
    }
    #expect(try end(2) == now.addingTimeInterval(2 * 86_400))
    #expect(try end(2, ["held": true, "usable": false]) != nil)
    #expect(try end(4) == nil && end(-1) == nil)
    #expect(try end(2, ["needsLogin": true]) == nil && end(2, ["loggedIn": false]) == nil)
    #expect(try account([:]).loginEnd(at: now) == nil)
}

@Test @MainActor func limitedAccountShowsAFutureResetAndKeepsTheReason() throws {
    let now = Date(timeIntervalSince1970: 0)
    let reset = now.addingTimeInterval(3600)
    let values: [String: Any] = [
        "usable": false, "reasons": ["weekly limit"], "readyAt": reset.ISO8601Format(),
    ]
    let limited = try availability(values, now: now)
    #expect(limited == .limited(until: reset, detail: "weekly limit"))
    #expect(limited.text.hasPrefix("Limited until "))
    #expect(try availability(values, now: reset).text == "Limited")
}

@Test @MainActor func singleAccountStatusUsesProviderAndRowIssues() throws {
    let decoder = JSONDecoder()
    let missing = try decoder.decode(UsageProvider.self, from: Data(#"""
        {"id":"agy","name":"Antigravity","installed":true,"rows":[]}
        """#.utf8))
    #expect(AccountAvailability(missing).text == "Reading unavailable")

    let signedOut = try decoder.decode(UsageProvider.self, from: Data(#"""
        {"id":"kiro","name":"Kiro","installed":true,"rows":[
          {"id":"credits","name":"Credits","error":"Please sign in","errorKind":"signIn"}
        ]}
        """#.utf8))
    #expect(AccountAvailability(signedOut).text == "Needs login")
}

@MainActor private func availability(
    _ values: [String: Any] = [:], now: Date = .now
) throws -> AccountAvailability {
    try AccountAvailability(account(values), now: now)
}

private func account(_ values: [String: Any]) throws -> AccountStatus {
    var fields: [String: Any] = ["name": "work", "active": false, "pinned": false, "dir": "/tmp", "usable": true]
    fields.merge(values) { _, new in new }
    let tool: [String: Any] = ["tool": "claude", "title": "Claude", "installed": true, "profiles": [fields]]
    let data = try JSONSerialization.data(withJSONObject: [tool])
    return try #require(ToolAccounts.decode(data).first?.profiles.first)
}
