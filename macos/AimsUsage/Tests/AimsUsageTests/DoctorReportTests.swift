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
    #expect(report.check("claude/profiles")?.action?.title == "Add accounts")
    #expect(report.check("keepalive")?.action?.title == "Enable keepalive")
    #expect(report.check("shell")?.action?.title == "Enable shell integration")
    #expect(report.check("links")?.action?.title == "Fix")
}

@MainActor @Test(arguments: ["ok", "info", "warn", "fail", "problem"])
func showsHealthDotForAttentionStatuses(status: String) throws {
    let report = try decodeReport(profileCount: 0, status: status)
    #expect(report.needsAttention == ["warn", "fail", "problem"].contains(status))
}

@MainActor @Test func setupAppearsForAKnownEmptyConfigurationAndCanContinueAfterAnAccountIsAdded() throws {
    let empty = try decodeReport(profileCount: 0)
    let hasProfile = try decodeReport(profileCount: 1)
    let unknown = try decodeReport(profileCount: nil)
    #expect(empty.showsSetup(skipped: false, isPreview: false, inProgress: false))
    #expect(!empty.showsSetup(skipped: true, isPreview: false, inProgress: false))
    #expect(!empty.showsSetup(skipped: false, isPreview: true, inProgress: false))
    #expect(!hasProfile.showsSetup(skipped: false, isPreview: false, inProgress: false))
    #expect(hasProfile.showsSetup(skipped: false, isPreview: false, inProgress: true))
    #expect(!hasProfile.showsSetup(skipped: true, isPreview: false, inProgress: true))
    #expect(!unknown.showsSetup(skipped: false, isPreview: false, inProgress: true))
    #expect(!empty.accountsAdded)
    #expect(hasProfile.accountsAdded)
}

@MainActor @Test func skippingSetupPersistsAcrossAppModels() throws {
    let suite = UUID().uuidString
    let defaults = try #require(UserDefaults(suiteName: suite))
    defer { defaults.removePersistentDomain(forName: suite) }
    let model = UsageModel(configHomeOverride: "", pathDefaults: defaults)
    #expect(!model.setupSkipped)
    #expect(model.skippedSetupSteps.isEmpty)
    model.setupInProgress = true
    model.skippedSetupSteps.insert(.shell)
    let reopened = UsageModel(configHomeOverride: "", pathDefaults: defaults)
    #expect(reopened.setupInProgress)
    #expect(reopened.skippedSetupSteps == [.shell])
    model.setupSkipped = true
    let skipped = UsageModel(configHomeOverride: "", pathDefaults: defaults)
    #expect(skipped.setupSkipped)
    #expect(skipped.skippedSetupSteps == [.shell])
    skipped.resetSetup()
    let reset = UsageModel(configHomeOverride: "", pathDefaults: defaults)
    #expect(!reset.setupSkipped)
    #expect(!reset.setupInProgress)
    #expect(reset.skippedSetupSteps.isEmpty)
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
