import Foundation
import Testing
import UsageCore

@testable import AimsUsage

@Test @MainActor func supportedMeterActionsComeFromCapabilitiesForAnyProvider() throws {
    for id in ["grok", "opencode"] {
        let tool = try #require(ToolAccounts.decode(Data("""
            [{"tool":"\(id)","title":"Provider","kind":"meter","installed":true,
              "capabilities":["login","logout","remove","use","hold","future-action"],"profiles":[]}]
            """.utf8)).first)
        let capabilities = AccountCapabilities(tool)
        #expect(capabilities.hasProfiles && capabilities.canKeepNativeLogin)
        #expect(AccountCapabilities.Action.allCases.filter(capabilities.allows) == [.login, .logout, .remove, .use, .hold])
    }
}

@Test @MainActor func partialCapabilitiesAndPlainToolStatusKeepTheirOwnActions() throws {
    let tools = try ToolAccounts.decode(Data(#"""
        [{"tool":"opencode","title":"OpenCode","kind":"meter","installed":true,
          "capabilities":["profiles","use","verify","strategy"],"strategy":"order","profiles":[]},
         {"tool":"kiro","title":"Kiro","kind":"meter","installed":true,"capabilities":[],"profiles":[]},
         {"tool":"codex","title":"Codex","installed":true,"strategy":"order","profiles":null}]
        """#.utf8))
    let meter = AccountCapabilities(tools[0])
    #expect(meter.hasProfiles && meter.hasNativeAccount && !meter.canKeepNativeLogin)
    #expect(AccountCapabilities.Action.allCases.filter(meter.allows) == [.use, .verify, .strategy])
    #expect(!AccountCapabilities(tools[1]).hasProfiles)
    let codex = AccountCapabilities(tools[2])
    #expect(codex.hasProfiles && !codex.hasNativeAccount)
    #expect(AccountCapabilities.Action.allCases.allSatisfy(codex.allows))
}
