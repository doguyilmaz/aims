import AppKit
import Testing
@testable import UsageCore
@testable import AimsUsage

@MainActor @Test func wakeAndPeriodicReadShareTheSameThrottleInEitherOrder() async {
    for wakeFirst in [true, false] {
        var commands: [[String]] = []
        let model = UsageModel(configHomeOverride: "", commandRunner: { args in
            commands.append(args)
            throw CocoaError(.fileReadCorruptFile)
        })
        let store = model.analytics
        store.report = .sample(days: 30, group: "provider", provider: "", preferences: .init(Enabled: true))
        let time = Date()
        store.measuredAt = time.addingTimeInterval(-300)
        if wakeFirst {
            await store.refreshVisible(model, now: time)
            await store.periodicRefresh(model, now: time.addingTimeInterval(1))
        } else {
            await store.periodicRefresh(model, now: time)
            await store.refreshVisible(model, now: time.addingTimeInterval(1))
        }
        #expect(commands == [["tokens", "--json", "--days", "30", "--group", "provider"]])
        #expect(store.error != nil && store.report?.Settings.Enabled == true)
        await store.periodicRefresh(model, now: time.addingTimeInterval(300))
        #expect(commands.count == 2)
    }
}

@MainActor @Test func wakeSignalsOnlyReachTheRunningMonitor() async throws {
    let dir = FileManager.default.temporaryDirectory.appending(path: UUID().uuidString)
    let center = NotificationCenter()
    let monitor = AnalyticsMonitor(center: center)
    defer { monitor.stop() }
    var calls = 0
    let model = UsageModel(configHomeOverride: dir.path, commandRunner: { _ in
        calls += 1
        throw CocoaError(.fileReadNoSuchFile)
    })
    let store = model.analytics
    monitor.start(model)
    monitor.start(model)
    center.post(name: NSWorkspace.didWakeNotification, object: nil)
    try await Task.sleep(for: .milliseconds(50))
    #expect(calls == 0)
    store.report = .sample(days: 7, group: "provider", provider: "", preferences: .init(Enabled: true))
    store.measuredAt = Date.now.addingTimeInterval(-600)
    for _ in 0..<100 { center.post(name: NSWorkspace.didWakeNotification, object: nil) }
    for _ in 0..<100 where calls == 0 { try await Task.sleep(for: .milliseconds(10)) }
    #expect(calls == 1)
    monitor.stop()
    store.reset()
    store.report = .sample(days: 7, group: "provider", provider: "", preferences: .init(Enabled: true))
    center.post(name: NSWorkspace.didWakeNotification, object: nil)
    try await Task.sleep(for: .milliseconds(50))
    #expect(calls == 1)
}

@MainActor @Test func stoppingBeforeAWakeTaskRunsPreventsWork() async throws {
    let center = NotificationCenter()
    let monitor = AnalyticsMonitor(center: center)
    let model = UsageModel(configHomeOverride: "", commandRunner: { _ in
        Issue.record("Cancelled monitor should not start a scan")
        throw CancellationError()
    })
    model.analytics.report = .sample(days: 7, group: "provider", provider: "", preferences: .init(Enabled: true))
    monitor.start(model)
    center.post(name: NSWorkspace.didWakeNotification, object: nil)
    monitor.stop()
    try await Task.sleep(for: .milliseconds(50))
}

/// Integration test against a built CLI. A private wrapper clears the inherited
/// environment before the executable can resolve a single provider directory.
@Test(.enabled(if: ProcessInfo.processInfo.environment["AIMS_TEST_ANALYTICS_CLI"] != nil))
@MainActor func bundledCLIResumesAfterWakeAndAppRestart() async throws {
    let cli = try #require(ProcessInfo.processInfo.environment["AIMS_TEST_ANALYTICS_CLI"])
    let root = FileManager.default.temporaryDirectory.appending(path: "aims-lifecycle-\(UUID().uuidString)")
    let home = root.appending(path: ".aims")
    let logs = root.appending(path: ".claude/projects/test")
    let jsonl = logs.appending(path: "fake.jsonl")
    let wrapper = root.appending(path: "isolated-aims")
    try FileManager.default.createDirectory(at: root, withIntermediateDirectories: false,
                                            attributes: [.posixPermissions: 0o700])
    defer { try? FileManager.default.removeItem(at: root) }
    try FileManager.default.createDirectory(at: logs, withIntermediateDirectories: true)
    try FileManager.default.createSymbolicLink(at: root.appending(path: "cli"), withDestinationURL: URL(filePath: cli))
    let script = """
    #!/bin/sh
    set -eu
    root="${0%/*}"
    cd "$root"
    exec /usr/bin/env -i HOME="$root" AIMS_HOME="$root/.aims" PATH=/usr/bin:/bin TMPDIR="$root" DO_NOT_TRACK=1 "$root/cli" "$@"
    """
    try script.write(to: wrapper, atomically: true, encoding: .utf8)
    try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: wrapper.path)
    func append(_ id: String) throws {
        let stamp = Date().addingTimeInterval(-1).ISO8601Format()
        let row = #"{"type":"assistant","sessionId":"test","timestamp":"\#(stamp)","message":{"id":"\#(id)","model":"claude-sonnet-4-6","usage":{"input_tokens":100,"output_tokens":40,"cache_read_input_tokens":60,"cache_creation_input_tokens":0}}}"#
        let output = Data((row + "\n").utf8)
        if !FileManager.default.fileExists(atPath: jsonl.path) {
            try output.write(to: jsonl)
        } else {
            let file = try FileHandle(forWritingTo: jsonl)
            defer { try? file.close() }
            try file.seekToEnd()
            try file.write(contentsOf: output)
        }
    }
    var calls = 0
    func makeModel() -> UsageModel {
        let model = UsageModel(configHomeOverride: home.path, commandRunner: { args in
            guard args.first == "tokens", args.contains("--json") else { throw CocoaError(.featureUnsupported) }
            calls += 1
            return try await UsageCommand(timeout: .seconds(15)).run(executable: wrapper, arguments: args)
        })
        model.analytics.notify = false
        return model
    }
    let center = NotificationCenter()
    let monitor = AnalyticsMonitor(center: center)
    defer { monitor.stop() }
    try append("m1")
    let original = makeModel()
    await original.analytics.load(original, ["enable"])
    try #require(original.analytics.report?.Total.Tokens == 200)
    let restarted = makeModel()
    monitor.start(restarted)
    for _ in 0..<250 where restarted.analytics.report == nil { try await Task.sleep(for: .milliseconds(20)) }
    try #require(restarted.analytics.report?.Total.Tokens == 200)
    try append("m2")
    try append("m2")
    restarted.analytics.measuredAt = Date().addingTimeInterval(-3600)
    for _ in 0..<10 { center.post(name: NSWorkspace.didWakeNotification, object: nil) }
    for _ in 0..<250 where restarted.analytics.report?.Total.Tokens != 400 {
        try await Task.sleep(for: .milliseconds(20))
    }
    try #require(restarted.analytics.report?.Total.Tokens == 400)
    #expect(restarted.analytics.report?.Total.Records == 2)
    #expect(calls == 3)
    monitor.stop()
    await restarted.analytics.load(restarted, ["disable"])
    try #require(restarted.analytics.report?.Settings.Enabled == false)
    try append("m3")
    let paused = makeModel()
    await paused.analytics.periodicRefresh(paused)
    #expect(paused.analytics.report?.Settings.Enabled == false)
    #expect(paused.analytics.report?.Total.Tokens == 0)
    await paused.analytics.load(paused, ["enable"])
    #expect(paused.analytics.report?.Total.Tokens == 600)
    let sourceBytes = try Data(contentsOf: jsonl)
    await paused.analytics.load(paused, ["clear"])
    #expect(paused.analytics.report?.Settings.Enabled == false)
    #expect(try Data(contentsOf: jsonl) == sourceBytes)
}

@MainActor @Test func remindersRetryOnlyRejectedRequestsAndCleanUpWithoutAuthorization() async {
    let now = Date()
    let delivery = ResetDelivery()
    let day: TimeInterval = 86_400
    let deadline = ResetDeadline(id: "credit", providerID: "codex", rowID: "fixture", title: "Test",
                                 date: now.addingTimeInterval(2 * day), kind: .banked)
    var sent: Set<String> = []
    var permission = false
    var accepted: [String] = []
    var attempts = 0
    var authorizations = 0
    var keep: Set<String> = []
    func update(_ deadlines: [ResetDeadline], _ date: Date) async {
        sent = await delivery.reconcile(deadlines, now: date, sent: sent, authorize: {
            authorizations += 1
            return permission
        }, removeStale: { keep = $0 }, enqueue: { reminder, scheduled in
            attempts += 1
            if scheduled && attempts == 1 { throw CocoaError(.fileWriteUnknown) }
            accepted.append(reminder.id)
        })
    }
    await update([deadline], now)
    #expect(sent.isEmpty && attempts == 0)
    permission = true
    await update([deadline], now)
    #expect(accepted == ["credit#3d"])
    #expect(sent == ["credit#3d"])
    await update([deadline], now)
    await update([deadline], now)
    #expect(accepted == ["credit#3d", "credit#1d"])
    #expect(attempts == 3)
    #expect(keep == ["credit#1d"])
    await update([deadline], now.addingTimeInterval(day + 1))
    #expect(attempts == 3)
    #expect(keep.isEmpty)
    await update([], now.addingTimeInterval(3 * day))
    #expect(sent.isEmpty)
    #expect(authorizations == 3)
}

@MainActor @Test func dueReminderFailureDoesNotPersistAsSent() async {
    let now = Date()
    let delivery = ResetDelivery()
    let deadline = ResetDeadline(id: "custom", providerID: "claude", rowID: "fixture", title: "Test",
                                 date: now.addingTimeInterval(3600), kind: .reminder)
    var sent: Set<String> = []
    var attempts = 0
    for _ in 0..<3 {
        sent = await delivery.reconcile([deadline], now: now, sent: sent, authorize: { true }, removeStale: { _ in },
                                       enqueue: { _, scheduled in
            #expect(!scheduled)
            attempts += 1
            if attempts == 1 { throw CocoaError(.fileWriteNoPermission) }
        })
    }
    #expect(attempts == 2)
    #expect(sent == ["custom#1d"])
}

@MainActor @Test func timelineKeepsItsOwnProviderAndPageAcrossRefreshes() async throws {
    var commands: [[String]] = []
    let model = UsageModel(configHomeOverride: "", commandRunner: { args in
        commands.append(args)
        throw CocoaError(.fileReadCorruptFile)
    })
    let store = model.analytics
    store.provider = "codex"
    store.capacityFilter = "claude"
    store.expandTimeline()
    await store.load(model, cached: true)
    await store.load(model)
    for args in commands {
        #expect(args.contains("codex"))
        #expect(args.contains("claude"))
        #expect(args.contains("400"))
    }
    #expect(commands.count == 2)
    for _ in 0..<60 { store.expandTimeline() }
    #expect(store.timelineLimit == 10_000)
    store.capacityFilter = ""
    await store.load(model)
    let last = try #require(commands.last)
    #expect(last.contains("all"))
    #expect(!last.contains("--event-limit"))
    #expect(store.timelineLimit == 200)
}

@MainActor @Test func capacityNavigationDuringScanLoadsOnlyLatestFilter() async throws {
    let (resume, release) = AsyncStream<Void>.makeStream()
    var commands: [[String]] = []
    let model = UsageModel(configHomeOverride: "", commandRunner: { args in
        commands.append(args)
        if commands.count == 1 {
            for await _ in resume {}
        }
        throw CocoaError(.fileReadCorruptFile)
    })
    let store = model.analytics
    store.report = .sample(days: 7, group: "provider", provider: "", preferences: .init(Enabled: true))
    let scan = Task { await store.load(model) }
    defer { release.finish() }
    for _ in 0..<100 where commands.isEmpty {
        try await Task.sleep(for: .milliseconds(10))
    }
    try #require(commands.count == 1)
    store.capacityFilter = "claude"
    await store.loadCapacity(model)
    store.capacityFilter = "codex"
    await store.loadCapacity(model)
    #expect(commands.count == 1)
    release.finish()
    await scan.value
    for _ in 0..<100 where commands.count < 2 {
        try await Task.sleep(for: .milliseconds(10))
    }
    #expect(commands.count == 2)
    let last = try #require(commands.last)
    #expect(last.contains("--health") && last.contains("--cached"))
    #expect(last.contains("codex") && !last.contains("claude"))
}

@Test func overviewCountsOnlyRoutableProfiles() {
    var r = TokenReport()
    r.Capacity = [.init(Account: "grok/work", Source: "local", State: "measured", Window: "7d",
                        Observed: 0, Reset: 0, Limit: 0)]
    #expect(!r.overviewActivity.contains("ready"))
    r.Capacity[0].Account = "codex/work"
    #expect(r.overviewActivity.hasSuffix("0 ready"))
    r.Ready = 1
    #expect(r.overviewActivity.hasSuffix("1 ready"))
}
