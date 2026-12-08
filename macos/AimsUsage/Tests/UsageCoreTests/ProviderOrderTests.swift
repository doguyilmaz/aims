import Foundation
import Testing

@testable import UsageCore

@Test func discoveryIncludesInstalledProvidersAndProvidersWithRows() throws {
    let snapshot = try UsageSnapshot.decode(
        Data(
            #"""
            {"schemaVersion":1,"generatedAt":"2026-11-12T00:00:00Z","providers":[
              {"id":"claude","name":"Claude","installed":true,"rows":[]},
              {"id":"codex","name":"Codex","installed":false,"rows":[{"id":"personal","name":"Personal"}]},
              {"id":"kiro","name":"Kiro","installed":false,"rows":[]}
            ]}
            """#.utf8))

    #expect(snapshot.providers.map(\.isDiscovered) == [true, true, false])
    #expect(snapshot.displayProviders.map(\.id) == ["claude", "codex"])
    #expect(snapshot.displayProviders(order: ["kiro"], hidden: ["codex"]).map(\.id) == ["claude"])
}

@Test func displayKeepsProfilesAndFutureProvidersWithOpenCodeLast() throws {
    let ids = ["opencode", "future", "agy", "grok", "codex", "kiro", "claude"]
    let providers = ids.map { #"{"id":""# + $0 + #"","name":""# + $0 + #"","installed":true,"rows":[]}"# }
    let data = Data(
        (#"{"schemaVersion":1,"generatedAt":"2026-11-12T00:00:00Z","providers":["#
            + providers.joined(separator: ",") + "]}").utf8)
    let snapshot = try UsageSnapshot.decode(data)
    #expect(snapshot.displayProviders.map(\.id) == ["claude", "codex", "kiro", "grok", "agy", "future", "opencode"])
    #expect(snapshot.providers.map(\.id) == ids)
}

@Test func userOrderLeadsAndUnnamedProvidersKeepTheDefaultOrder() throws {
    let ids = ["claude", "codex", "kiro", "grok", "agy", "opencode"]
    let providers = ids.map { #"{"id":""# + $0 + #"","name":""# + $0 + #"","installed":true,"rows":[]}"# }
    let snapshot = try UsageSnapshot.decode(
        Data(
            (#"{"schemaVersion":1,"generatedAt":"2026-11-12T00:00:00Z","providers":["#
                + providers.joined(separator: ",") + "]}").utf8))
    #expect(
        snapshot.displayProviders(order: ["grok", "removed", "codex"]).map(\.id)
            == ["grok", "codex", "claude", "kiro", "agy", "opencode"])
}

@Test func hiddenProvidersLeaveTheDisplayAndTheRestKeepTheirOrder() throws {
    let ids = ["claude", "codex", "kiro", "grok", "agy", "opencode"]
    let providers = ids.map { #"{"id":""# + $0 + #"","name":""# + $0 + #"","installed":true,"rows":[]}"# }
    let snapshot = try UsageSnapshot.decode(
        Data(
            (#"{"schemaVersion":1,"generatedAt":"2026-11-12T00:00:00Z","providers":["#
                + providers.joined(separator: ",") + "]}").utf8))
    #expect(
        snapshot.displayProviders(order: ["grok", "codex"], hidden: ["codex", "kiro", "removed"]).map(\.id)
            == ["grok", "claude", "agy", "opencode"])
    #expect(snapshot.displayProviders(order: [], hidden: ["unknown"]).map(\.id) == ids)
    #expect(snapshot.displayProviders(order: ["agy"], hidden: Set(ids)).isEmpty)
    #expect(snapshot.providers.map(\.id) == ids)
}
