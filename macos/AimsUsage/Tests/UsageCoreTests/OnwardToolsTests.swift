import Foundation
import Testing

@testable import UsageCore

@Test func readsTheToolsAConversationCanGoOnIn() throws {
    let onward = try OnwardTools.decode(
        Data(
            #"""
            {"tools":["grok","someday","codex"],"states":[
              {"id":"claude","title":"Claude Code","account":"personal","installed":true,"usable":true},
              {"id":"codex","title":"Codex","account":"work","installed":true,"usable":true},
              {"id":"kiro","title":"Kiro","installed":false,"usable":false,"why":"not installed"},
              {"id":"grok","title":"Grok","installed":false,"usable":false,"why":"not installed"}]}
            """#.utf8))
    #expect(onward.chosen.map(\.id) == ["grok", "codex"], "in the user's order, also when one is gone")
    #expect(onward.others.map(\.id) == ["claude"], "only installed ones")
    #expect(onward.chosen.map(\.place) == ["Grok", "Codex on work"])
    #expect(onward.chosen.map(\.target) == ["grok", "codex@work"])
    #expect(onward.chosen[0].why == "not installed" && !onward.chosen[0].usable)
}
