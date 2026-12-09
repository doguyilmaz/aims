import Foundation
import Testing
@testable import AimsUsage

@MainActor @Test func decodesHealthChecksAndTheirActions() throws {
    let data = Data("""
        {"schemaVersion":"1.0.0","profileCount":0,"repairs":[],"checks":[
          {"id":"claude/binary","status":"ok","message":"Claude executable",
           "tool":{"tool":"claude","title":"Claude Code","installed":true,"kind":"tool"}},
          {"id":"grok/binary","status":"ok","message":"Grok executable",
           "tool":{"tool":"grok","title":"Grok","installed":true,"kind":"meter","capabilities":["login"]}},
          {"id":"claude/profiles","status":"info","message":"No Claude profiles","command":"aims init"},
          {"id":"macos-app","status":"info","message":"Install app","command":"aims app install"},
          {"id":"shell","status":"info","message":"No shell integration","command":"aims setup --shell"},
          {"id":"keepalive","status":"info","message":"No keepalive","command":"aims keepalive on"},
          {"id":"links","status":"fail","message":"Missing link","command":"aims doctor --fix"}
        ]}
        """.utf8)
    let report = try JSONDecoder().decode(DoctorReport.self, from: data)
    #expect(report.schemaVersion == "1.0.0")
    #expect(report.installedTools.map(\.id) == ["claude", "grok"])
    #expect(report.check("claude/binary")?.action == nil)
    #expect(report.check("claude/profiles")?.action == .terminal(["init"]))
    #expect(report.check("macos-app")?.action == nil)
    #expect(report.check("keepalive")?.action == .background(["keepalive", "on"]))
    #expect(report.check("shell")?.action == .background(["setup", "--shell", "--no-skill", "--no-mcp"]))
    #expect(report.check("links")?.action == .background(["doctor", "--fix"]))
}

@MainActor @Test(arguments: ["ok", "info", "warn", "fail", "problem"])
func showsHealthDotForAttentionStatuses(status: String) throws {
    let report = try decodeReport(profileCount: 0, status: status)
    #expect(report.needsAttention == ["warn", "fail", "problem"].contains(status))
}

@MainActor @Test func setupAppearsOnlyForAKnownEmptyConfiguration() throws {
    let empty = try decodeReport(profileCount: 0)
    let hasProfile = try decodeReport(profileCount: 1)
    let unknown = try decodeReport(profileCount: nil)
    #expect(empty.showsSetup(skipped: false, isPreview: false))
    #expect(!empty.showsSetup(skipped: true, isPreview: false))
    #expect(!empty.showsSetup(skipped: false, isPreview: true))
    #expect(!hasProfile.showsSetup(skipped: false, isPreview: false))
    #expect(!unknown.showsSetup(skipped: false, isPreview: false))
}

@MainActor @Test func skippingSetupPersistsAcrossAppModels() throws {
    let suite = UUID().uuidString
    let defaults = try #require(UserDefaults(suiteName: suite))
    defer { defaults.removePersistentDomain(forName: suite) }
    let model = UsageModel(configHomeOverride: "", pathDefaults: defaults)
    #expect(!model.setupSkipped)
    model.setupSkipped = true
    #expect(UsageModel(configHomeOverride: "", pathDefaults: defaults).setupSkipped)
}

@MainActor @Test func healthOnlyChecksLoginsOnRequestAndRechecksAfterActions() async {
    var calls: [[String]] = []
    let health = HealthModel { arguments, statuses in
        calls.append(arguments)
        #expect(statuses == (arguments.first == "doctor" ? [1] : []))
        return Data(#"{"schemaVersion":"1.0.0","checks":[],"profileCount":0}"#.utf8)
    } openInTerminal: { arguments in
        calls.append(arguments)
    }
    await health.refresh()
    await health.refresh(checkLogins: true)
    await health.perform(.background(["keepalive", "on"]))
    await health.perform(.terminal(["init"]))
    #expect(calls == [
        ["doctor", "--json"], ["doctor", "--json", "--logins"],
        ["keepalive", "on"], ["doctor", "--json"], ["init"], ["doctor", "--json"],
    ])
}

@MainActor private func decodeReport(profileCount: Int?, status: String = "ok") throws -> DoctorReport {
    let count = profileCount.map { ",\"profileCount\":\($0)" } ?? ""
    return try JSONDecoder().decode(DoctorReport.self, from: Data("""
        {"schemaVersion":"1.0.0"\(count),"checks":[{"id":"check","status":"\(status)","message":"Check"}]}
        """.utf8))
}
