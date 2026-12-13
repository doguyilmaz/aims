import Foundation
import Testing
import UsageCore

@testable import AimsUsage

@MainActor @Test func automaticRefreshPreferenceIsRemembered() throws {
    let suite = UUID().uuidString
    let defaults = try #require(UserDefaults(suiteName: suite))
    defer { defaults.removePersistentDomain(forName: suite) }
    defaults.set(false, forKey: "automaticRefresh")
    let model = UsageModel(configHomeOverride: "one", pathDefaults: defaults)
    #expect(!model.automaticRefresh)
    model.automaticRefresh = true
    let reopened = UsageModel(configHomeOverride: "one", pathDefaults: defaults)
    #expect(reopened.automaticRefresh)
}

@MainActor @Test func localChangesReloadWithoutAProviderRequestOrMaskingRefreshFailure() async {
    let fixture = UsageRefreshFixture()
    let model = UsageModel(
        configHomeOverride: "",
        commandRunner: { arguments in
            let live = arguments.contains("--refresh")
            fixture.calls.append(live)
            if live && fixture.failProvider { throw CocoaError(.fileReadUnknown) }
            return fixture.reading()
        })
    await model.reloadCached()
    #expect(model.snapshot?.providers.first?.rows.first?.windows?.first?.pct == 100)
    await model.refresh()
    let failure = model.error
    #expect(failure != nil)
    fixture.percent = 0
    await model.reloadCached()
    #expect(model.snapshot?.providers.first?.rows.first?.windows?.first?.pct == 0)
    #expect(model.error == failure)
    fixture.failProvider = false
    await model.refresh()
    #expect(model.error == nil)
    #expect(fixture.calls == [false, true, false, true])
}

@MainActor @Test func localReloadDoesNotOverlapAnInFlightProviderRefresh() async throws {
    let fixture = UsageRefreshFixture()
    let model = UsageModel(
        configHomeOverride: "",
        commandRunner: { arguments in
            let live = arguments.contains("--refresh")
            fixture.calls.append(live)
            fixture.ready?.resume()
            return try await withCheckedThrowingContinuation { fixture.response = $0 }
        })
    var request: Task<Void, Never>?
    await withCheckedContinuation { continuation in
        fixture.ready = continuation
        request = Task { await model.refresh() }
    }
    #expect(model.isRefreshing)
    await model.reloadCached()
    #expect(fixture.calls == [true])
    let pending = try #require(fixture.response)
    fixture.percent = 0
    pending.resume(returning: fixture.reading())
    await request?.value
    #expect(!model.isRefreshing)
    #expect(model.error == nil)
    #expect(model.snapshot?.providers.first?.rows.first?.windows?.first?.pct == 0)
}

@MainActor @Test func recoveredLocalReadClearsItsOwnFailureWithoutAProviderCall() async {
    let fixture = UsageRefreshFixture()
    fixture.failCache = true
    let model = UsageModel(
        configHomeOverride: "",
        commandRunner: { arguments in
            let live = arguments.contains("--refresh")
            fixture.calls.append(live)
            if fixture.failCache { throw CocoaError(.fileReadUnknown) }
            return fixture.reading()
        })
    await model.reloadCached()
    #expect(model.error != nil)
    fixture.failCache = false
    await model.reloadCached()
    #expect(model.error == nil)
    #expect(model.snapshot != nil)
    #expect(fixture.calls == [false, false])
}

@MainActor @Test func reminderEditsPreserveAFailedProviderRefreshUntilSuccessfulRetry() async {
    let fixture = UsageRefreshFixture()
    let model = UsageModel(
        configHomeOverride: "",
        commandRunner: { arguments in
            if arguments.contains("--refresh") && fixture.failProvider { throw CocoaError(.fileReadUnknown) }
            return fixture.reading()
        })
    await model.refresh()
    let failure = model.error
    #expect(failure != nil)
    let added = await model.addReminder(provider: "codex", row: "work", label: "Check reset", at: Date())
    #expect(added)
    #expect(model.error == failure)
    await model.removeReminder(id: "fixture-reminder")
    #expect(model.error == failure)
    #expect(model.snapshot != nil)
    fixture.failProvider = false
    await model.refresh()
    #expect(model.error == nil)
}

@MainActor @Test func onlyWorkingCLIPathsAreSaved() async throws {
    let suite = UUID().uuidString
    let defaults = try #require(UserDefaults(suiteName: suite))
    defer { defaults.removePersistentDomain(forName: suite) }
    let directory = FileManager.default.temporaryDirectory.appendingPathComponent(suite)
    try FileManager.default.createDirectory(at: directory, withIntermediateDirectories: true)
    defer { try? FileManager.default.removeItem(at: directory) }
    let cli = directory.appendingPathComponent("aims")
    let reading = directory.appendingPathComponent("snapshot")
    try UsageRefreshFixture().reading().write(to: reading)
    try Data(
        """
        #!/bin/sh
        [ "$1" = usage ] && [ "$2" = --json ] && [ "$#" = 2 ] || exit 1
        /bin/cat "$AIMS_HOME/snapshot"
        """.utf8
    ).write(to: cli)
    try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: cli.path)
    let model = UsageModel(configHomeOverride: "", pathDefaults: defaults)
    #expect(
        await model.applyPaths(configHome: directory.path, additionalPaths: directory.path, executablePath: cli.path))
    #expect(model.snapshot != nil)
    for (home, badCLI) in [
        (directory.path, "/usr/bin/false"), (directory.appendingPathComponent("missing").path, cli.path),
    ] {
        #expect(await !model.applyPaths(configHome: home, additionalPaths: "/different", executablePath: badCLI))
        #expect(model.error != nil)
        #expect(model.snapshot != nil)
        #expect(model.configHome == directory.path)
        #expect(model.additionalPaths == directory.path)
        #expect(model.executablePath == cli.path)
        #expect(defaults.string(forKey: "executablePath") == cli.path)
        #expect(defaults.string(forKey: "configHome") == directory.path)
        #expect(defaults.string(forKey: "additionalPaths") == directory.path)
    }
}

@MainActor @Test func providerRefreshAsksOnlyThatProviderThenReadsTheCachedSnapshot() async {
    let fixture = UsageRefreshFixture()
    var calls: [[String]] = []
    let model = UsageModel(
        configHomeOverride: "",
        commandRunner: { arguments in
            calls.append(arguments)
            return fixture.reading()
        })
    await model.refresh(provider: "grok")
    #expect(calls == [["usage", "grok", "--refresh", "--json"], ["usage", "--json", "--history"]])
    #expect(model.snapshot != nil)
}

@MainActor @Test func onlyManualBulkRefreshForcesMeterReads() async {
    let fixture = UsageRefreshFixture()
    var calls: [[String]] = []
    let model = UsageModel(
        configHomeOverride: "",
        commandRunner: { arguments in
            calls.append(arguments)
            return fixture.reading()
        })
    await model.refresh(force: false)
    await model.refresh()
    #expect(calls == [["usage", "--json", "--refresh"], ["usage", "--json", "--refresh", "--force"]])
}

@MainActor @Test func anAimsWithoutForceStillRefreshesUsage() async {
    let fixture = UsageRefreshFixture()
    var calls: [[String]] = []
    let model = UsageModel(
        configHomeOverride: "",
        commandRunner: { arguments in
            calls.append(arguments)
            if arguments.contains("--force") { throw UsageError.commandFailed(2, message: "unknown flag: --force") }
            return fixture.reading()
        })
    await model.refresh()
    #expect(calls == [["usage", "--json", "--refresh", "--force"], ["usage", "--json", "--refresh"]])
    #expect(model.snapshot != nil)
    #expect(model.error == nil)
}

@MainActor @Test func failedProviderRefreshesBackOffUntilOneSucceeds() async {
    let fixture = UsageRefreshFixture()
    let model = UsageModel(
        configHomeOverride: "",
        commandRunner: { arguments in
            if arguments.contains("--refresh") && fixture.failProvider { throw CocoaError(.fileReadUnknown) }
            return fixture.reading()
        })
    await model.reloadCached()
    #expect(model.providerRefreshDue)
    fixture.failProvider = true
    await model.refresh(force: false)
    #expect(model.providerRefreshInterval == .seconds(120))
    #expect(!model.providerRefreshDue)
    await model.reloadCached()
    #expect(!model.providerRefreshDue)
    for seconds in [240, 480, 600, 600] {
        await model.refresh()
        #expect(model.providerRefreshInterval == .seconds(seconds))
    }
    fixture.failProvider = false
    await model.refresh()
    #expect(model.providerRefreshDue)
}

@MainActor @Test func historyIsReadWithACachedReadAtMostEveryFifteenMinutesAndKept() async {
    var calls: [[String]] = []
    let model = UsageModel(
        configHomeOverride: "",
        commandRunner: { arguments in
            calls.append(arguments)
            let history =
                arguments.contains("--history")
                ? #","history":{"codex/work":{"7d":[[1794772800,10],[1794776400,20]]}}"# : ""
            return Data(
                #"{"schemaVersion":1,"generatedAt":"2026-11-15T20:00:00Z","providers":[{"id":"codex","name":"Codex","installed":true,"rows":[{"id":"work","name":"work","windows":[{"label":"7d","pct":20}]}]}]\#(history)}"#
                    .utf8)
        })
    await model.reloadCached()
    await model.refresh()
    await model.reloadCached()
    model.readHistoryIfDue()
    #expect(calls == [["usage", "--json", "--history"], ["usage", "--json", "--refresh", "--force"], ["usage", "--json"]])
    #expect(model.history.rows["codex/work"]?["7d"]?.count == 2)
    #expect(model.snapshot?.history == nil)
}

@MainActor @Test func anAimsWithoutHistoryStillReadsUsage() async {
    var calls: [[String]] = []
    let fixture = UsageRefreshFixture()
    let model = UsageModel(
        configHomeOverride: "",
        commandRunner: { arguments in
            calls.append(arguments)
            if arguments.contains("--history") { throw UsageError.commandFailed(1, message: "unknown flag: --history") }
            return fixture.reading()
        })
    await model.reloadCached()
    #expect(calls == [["usage", "--json", "--history"], ["usage", "--json"]])
    #expect(model.snapshot != nil)
    #expect(model.error == nil)
    #expect(model.history.rows.isEmpty)
}

@MainActor @Test func macDockOptInIsIndependentAndPersistsOnlyWhenAccepted() throws {
    let suite = UUID().uuidString
    let defaults = try #require(UserDefaults(suiteName: suite))
    defer { defaults.removePersistentDomain(forName: suite) }
    func reopen() -> UsageModel { UsageModel(configHomeOverride: "", pathDefaults: defaults) }
    let model = reopen()
    #expect(!model.showInDock)
    model.setDockIcon(true) { $0 }
    #expect(model.showInDock && reopen().showInDock)
    model.setDockIcon(false) { _ in false }
    #expect(model.dockIconFailed && model.showInDock && reopen().showInDock)
    model.setDockIcon(false) { !$0 }
    #expect(!model.dockIconFailed && !reopen().showInDock)
    #expect(defaults.object(forKey: "showDockTokens") == nil)
}
