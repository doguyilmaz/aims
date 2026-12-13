import Foundation
import Testing
import UsageCore
@testable import AimsUsage

@MainActor @Test func previewReportPopulatesBothHealthPages() throws {
    let url = URL(filePath: #filePath).deletingLastPathComponent().appending(path: "../../Fixtures/doctor.json")
    let report = try JSONDecoder().decode(DoctorReport.self, from: Data(contentsOf: url))
    #expect(Set(report.providers.map(\.id)) == Set(ProviderInstallation.supported.map(\.id)))
    #expect(report.providers.contains { $0.update?.isAvailable == true })
    #expect(!report.diagnostics.isEmpty)
    #expect(report.integrations.map(\.id) == ["shell", "keepalive"])
    #expect(report.updatesPending != true)
}

@MainActor @Test func groupsDoctorChecksIntoProvidersSetupAndDiagnostics() throws {
    let report = try JSONDecoder().decode(DoctorReport.self, from: Data("""
        {"schemaVersion":"1.0.0","aimsVersion":"0.22.2+local.b062fcd88268","profileCount":3,"repairs":[],"checks":[
          {"id":"aims","status":"ok","message":"aims 0.22.2+local.b062fcd88268"},
          {"id":"claude/binary","status":"ok","message":"Claude Code executable: /demo/bin/claude",
           "tool":{"tool":"claude","title":"Claude Code","installed":true,"kind":"tool"}},
          {"id":"grok/binary","status":"ok","message":"Grok executable",
           "tool":{"tool":"grok","title":"Grok","installed":true,"kind":"meter","capabilities":["login"]}},
          {"id":"codex/binary","status":"ok","message":"Codex executable",
           "tool":{"tool":"codex","title":"Codex","installed":true,"kind":"tool"}},
          {"id":"kiro/binary","status":"ok","message":"Kiro executable",
           "tool":{"tool":"kiro","title":"Kiro","installed":true,"kind":"meter"}},
          {"id":"agy/binary","status":"fail","message":"Antigravity is not installed",
           "tool":{"tool":"agy","title":"Antigravity","installed":false,"kind":"meter","capabilities":["login"]}},
          {"id":"claude/profiles","status":"info","message":"No Claude profiles","command":"aims init","profileNames":[]},
          {"id":"grok/profiles","status":"ok","message":"Grok has 2 profiles","profileNames":["personal","work"]},
          {"id":"codex/profiles","status":"ok","message":"Codex has 1 profile","profileNames":["work"]},
          {"id":"kiro/account","status":"info","message":"Kiro manages its sign-in","command":"kiro-cli login",
           "nativeSignIn":{"executable":"/demo with spaces/bin/kiro-cli","arguments":["login"]}},
          {"id":"grok/work/login","status":"warn","message":"Out of date","command":"aims login grok work"},
          {"id":"grok/work/settings.json","status":"fail","message":"Missing link","command":"aims doctor --fix"},
          {"id":"macos-app","status":"info","message":"Install app","command":"aims app install"},
          {"id":"keepalive","status":"ok","message":"Login keepalive installed"},
          {"id":"shell","status":"info","message":"No shell integration","command":"aims setup --shell"}
        ]}
        """.utf8))

    #expect(report.schemaVersion == "1.0.0")
    #expect(report.aimsVersion == "0.22.2+local.b062fcd88268")
    #expect(report.displayVersion == "0.22.2")
    #expect(report.providers.map(\.id) == ["claude", "grok", "codex", "kiro"])
    #expect(report.providers.map(\.title) == ["Claude", "Grok", "Codex", "Kiro"])
    #expect(report.providers.map(\.summary) == [
        "Installed · No accounts yet", "Installed · 2 accounts", "Installed · 1 account", "Installed",
    ])
    #expect(report.providers.map(\.status) == [.info, .fail, .ok, .info])
    let claude = try #require(report.providers.first)
    #expect(claude.installationDetail.contains("/demo/bin/claude"))
    let grok = try #require(report.providers.first { $0.id == "grok" })
    #expect(grok.accountNames == ["personal", "work"])
    #expect(AccountCapabilities(grok.tool).allows(.login))
    let kiro = try #require(report.providers.first { $0.id == "kiro" })
    #expect(kiro.accountNames == nil)
    #expect(kiro.nativeAccount?.action == .terminal(["login"], executable: "/demo with spaces/bin/kiro-cli"))
    #expect(kiro.nativeAccount?.action?.title == "Sign in")
    #expect(report.check("claude/profiles")?.action == nil)
    #expect(report.integrations.map(\.title) == ["Shell integration", "Provider sign-in renewal"])
    #expect(report.integrations.map(\.summary) == ["Off", "On"])
    #expect(report.integrations.map(\.check.action) == [.background(["setup", "--shell", "--no-skill", "--no-mcp"]), nil])
    #expect(report.integrations.first?.check.action?.title == "Enable shell integration")
    #expect(report.diagnostics.map(\.id) == ["agy/binary", "grok/work/login", "grok/work/settings.json"])
    #expect(report.check("grok/work/login")?.action == .terminal(["login", "grok", "work"]))
    #expect(report.check("grok/work/settings.json")?.action == .background(["doctor", "--fix"]))
}

@MainActor @Test(arguments: [true, false])
func showsConfirmedNativeSignInState(signedIn: Bool) throws {
    let report = try JSONDecoder().decode(DoctorReport.self, from: Data("""
        {"schemaVersion":"1.0.0","profileCount":0,"checks":[
          {"id":"agy/binary","status":"ok","message":"Antigravity executable",
           "tool":{"tool":"agy","title":"Antigravity","installed":true,"kind":"meter"}},
          {"id":"agy/account","status":"\(signedIn ? "ok" : "info")","message":"Sign-in state","signedIn":\(signedIn),
           "command":"agy","nativeSignIn":{"executable":"/demo/bin/agy","arguments":[]}}
        ]}
        """.utf8))

    let provider = try #require(report.providers.first)
    #expect(report.hasNativeAccount == signedIn)
    #expect(report.showsSetup(skipped: false, isPreview: false, inProgress: false) == !signedIn)
    #expect(GettingStartedStage(report) == (signedIn ? .configured : .connect))
    #expect(provider.summary == (signedIn ? "Installed · Signed in" : "Installed · Not signed in"))
    #expect(provider.status == (signedIn ? .ok : .info))
    #expect(provider.nativeAccount?.action == (signedIn ? nil : .terminal([], executable: "/demo/bin/agy")))
}

@MainActor @Test func decodesOlderReportsWithoutPerProviderNames() throws {
    let report = try JSONDecoder().decode(DoctorReport.self, from: Data("""
        {"schemaVersion":"1.0.0","profileCount":1,"checks":[
          {"id":"claude/binary","status":"ok","message":"Claude executable",
           "tool":{"tool":"claude","title":"Claude Code","installed":true,"kind":"tool"}},
          {"id":"grok/binary","status":"ok","message":"Grok executable",
           "tool":{"tool":"grok","title":"Grok","installed":true,"kind":"meter","capabilities":["login"]}},
          {"id":"claude/profiles","status":"info","message":"No Claude profiles","command":"aims init"},
          {"id":"keepalive","status":"info","message":"No keepalive","command":"aims keepalive on"}
        ]}
        """.utf8))

    #expect(report.displayVersion == nil)
    #expect(report.providers.map(\.summary) == ["Installed · No accounts yet", "Installed"])
    #expect(report.integrations.first?.check.action == .background(["keepalive", "on"]))
    #expect(report.integrations.first?.check.action?.title == "Enable renewal")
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
    var nativePaths: [String?] = []
    let health = HealthModel { arguments, statuses in
        calls.append(arguments)
        #expect(statuses == (arguments.first == "doctor" ? [1] : []))
        return Data(#"{"schemaVersion":"1.0.0","checks":[],"profileCount":0}"#.utf8)
    } openInTerminal: { arguments, executable in
        calls.append(arguments)
        nativePaths.append(executable)
    } runProviderUpdate: { _ in
        Issue.record("Unexpected provider update")
    }
    await health.refresh()
    await health.refresh(checkLogins: true)
    await health.perform(.background(["keepalive", "on"]))
    await health.perform(.terminal(["init"]))
    await health.perform(.terminal([], executable: "/demo/bin/agy"))
    #expect(nativePaths == [nil, "/demo/bin/agy"])
    #expect(calls == [
        ["doctor", "--json"], ["doctor", "--json", "--logins"],
        ["keepalive", "on"], ["doctor", "--json"], ["init"], ["doctor", "--json"], [], ["doctor", "--json"],
    ])
}

@MainActor private func decodeReport(profileCount: Int?, status: String = "ok") throws -> DoctorReport {
    let count = profileCount.map { ",\"profileCount\":\($0)" } ?? ""
    return try JSONDecoder().decode(DoctorReport.self, from: Data("""
        {"schemaVersion":"1.0.0"\(count),"checks":[{"id":"check","status":"\(status)","message":"Check"}]}
        """.utf8))
}


@MainActor @Test func providerUpdateRefreshesHealthAndRepairsTheExistingBridge() async throws {
    var calls: [[String]] = []
    var updates = 0
    var finishUpdate: CheckedContinuation<Void, Never>?
    let (started, signal) = AsyncStream<Void>.makeStream()
    func report(current: String, bridge: Bool) -> Data {
        let problem = bridge ? #",{"id":"bridge/codex/native","status":"fail","message":"Old CLI"}"# : ""
        return Data("""
            {"schemaVersion":"1.0.0","checks":[
              {"id":"codex/binary","status":"ok","message":"Codex",
               "tool":{"tool":"codex","title":"Codex","installed":true,"kind":"tool"},
               "update":{"current":"\(current)","latest":"1.10.0","executable":"/demo bin/npm","arguments":["install","@openai/codex@latest"]}}
              \(problem)
            ]}
            """.utf8)
    }
    let health = HealthModel { arguments, _ in
        calls.append(arguments)
        return report(current: updates == 0 ? "1.9.0" : "1.10.0", bridge: updates == 1 && arguments.count == 2)
    } openInTerminal: { _, _ in
        Issue.record("Unexpected terminal command")
    } runProviderUpdate: { update in
        #expect(update.executable == "/demo bin/npm")
        #expect(update.arguments == ["install", "@openai/codex@latest"])
        updates += 1
        await withCheckedContinuation {
            finishUpdate = $0
            signal.yield()
            signal.finish()
        }
    }
    await health.refresh()
    let update = try #require(health.report?.providers.first?.update)
    #expect(update.summary == "Update available · 1.9.0 → 1.10.0")
    #expect(update.command == "'/demo bin/npm' 'install' '@openai/codex@latest'")
    let updating = Task { await health.updateProvider("codex") }
    for await _ in started {
        #expect(health.updatingProviders == ["codex"])
        await health.updateProvider("codex")
        #expect(updates == 1)
        finishUpdate?.resume()
    }
    await updating.value
    #expect(calls == [
        ["doctor", "--json"], ["doctor", "--json"], ["doctor", "--fix", "--bridge-only", "--json"],
    ])
    #expect(health.updatingProviders.isEmpty)
    #expect(health.report?.providers.first?.update?.summary == nil)
    await health.updateProvider("codex")
    #expect(updates == 1)
}

@MainActor @Test func providerUpdateRechecksOnFailureAndShowsOutput() async {
    var reads = 0
    let health = HealthModel { _, _ in
        reads += 1
        return Data(#"""
            {"schemaVersion":"1.0.0","checks":[
              {"id":"claude/binary","status":"ok","message":"Claude",
               "update":{"current":"1.0.0","executable":"/demo/bin/claude","arguments":["update"]}}
            ]}
            """#.utf8)
    } openInTerminal: { _, _ in
        Issue.record("Unexpected terminal command")
    } runProviderUpdate: { _ in
        throw UsageError.commandFailed(1, message: "Couldn’t write to the installation folder.")
    }
    await health.refresh()
    #expect(health.report?.check("claude/binary")?.update?.actionTitle == "Update")
    await health.updateProvider("claude")
    #expect(reads == 2)
    #expect(health.updateErrors["claude"] == "Couldn’t write to the installation folder.")
    #expect(health.updatingProviders.isEmpty)
}

@MainActor @Test func guideDistinguishesInstallationFromAccountAndHealthFailures() async throws {
    let suite = UUID().uuidString
    let defaults = try #require(UserDefaults(suiteName: suite))
    defer { defaults.removePersistentDomain(forName: suite) }
    var calls: [[String]] = []
    let model = UsageModel(configHomeOverride: "", pathDefaults: defaults) { args in
        calls.append(args)
        return Data(#"{"schemaVersion":"1.0.0","profileCount":0,"checks":[]}"#.utf8)
    }
    #expect(GettingStartedStage(model.health.report) == .checking)
    #expect(!model.shouldPresentGuide(firstLaunch: true, pinned: false))
    await model.health.refresh()
    #expect(GettingStartedStage(model.health.report) == .install)
    #expect(GettingStartedStage(model.health.report, failed: true) == .unavailable)
    #expect(GettingStartedStage(nil, failed: true) == .unavailable)
    #expect(model.shouldPresentGuide(firstLaunch: true, pinned: false))
    #expect(!model.shouldPresentGuide(firstLaunch: false, pinned: false))
    #expect(!model.shouldPresentGuide(firstLaunch: true, pinned: true))
    model.skipSetup()
    #expect(!model.shouldPresentGuide(firstLaunch: true, pinned: false))
    #expect(!model.setupInProgress)
    await model.health.refreshForGuide()
    #expect(calls == [["doctor", "--json"]])
    await model.health.refresh()
    #expect(calls.count == 2)
    model.health.reset()
    await model.health.refreshForGuide()
    #expect(calls.count == 3)
    let unknown = try JSONDecoder().decode(DoctorReport.self, from: Data(#"{"schemaVersion":"1.0.0","checks":[]}"#.utf8))
    #expect(GettingStartedStage(unknown) == .unavailable)
    let url = URL(filePath: #filePath).deletingLastPathComponent().appending(path: "../../Fixtures/doctor.json")
    let existing = try JSONDecoder().decode(DoctorReport.self, from: Data(contentsOf: url))
    #expect(GettingStartedStage(existing) == .configured)
    #expect(!GettingStartedStage(existing).shouldIntroduce)
}

@MainActor @Test func documentationPreviewDoesNotChangeAnotherSetupWindow() throws {
    let previewSuite = UUID().uuidString
    let setupSuite = UUID().uuidString
    let previewDefaults = try #require(UserDefaults(suiteName: previewSuite))
    let setupDefaults = try #require(UserDefaults(suiteName: setupSuite))
    defer {
        previewDefaults.removePersistentDomain(forName: previewSuite)
        setupDefaults.removePersistentDomain(forName: setupSuite)
    }
    let fixture = URL(filePath: #filePath).deletingLastPathComponent().appending(path: "../../Fixtures/usage.json")
    let setup = UsageModel(configHomeOverride: "", pathDefaults: setupDefaults)
    let original = setup.fixtureURL
    let preview = UsageModel(configHomeOverride: "", pathDefaults: previewDefaults, previewFixture: fixture)
    preview.edgeDockPinned = true
    #expect(preview.fixtureURL == fixture)
    #expect(setup.fixtureURL == original)
    #expect(previewDefaults.bool(forKey: "edgeDockPinned"))
    #expect(setupDefaults.object(forKey: "edgeDockPinned") == nil)
}
