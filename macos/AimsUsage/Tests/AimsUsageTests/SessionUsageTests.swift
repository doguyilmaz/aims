import Foundation
import Testing
import UsageCore

@testable import AimsUsage

@MainActor @Test func sessionPageCoversAllRowsAndClampsAfterClosures() {
    for n in [0, 1, 3, 4, 5, 9, 100, 201] {
        let last = SessionPage(count: n, requested: 999)
        let pages = (0...last.last).map { SessionPage(count: n, requested: $0) }
        #expect(pages.flatMap { Array($0.range) } == Array(0..<n))
        #expect(pages.allSatisfy { $0.range.count <= 4 })
        #expect(last.index == last.last)
        #expect(pages.allSatisfy { $0.heightInRows - $0.range.count <= 1 })
        if n == 9 { #expect(pages.map { $0.range.count } == [3, 3, 3]) }
    }
    #expect(SessionPage(count: 3, requested: 5).index == 0)
}

@MainActor @Test func sessionRequiresMatchingLaunchAndConversation() throws {
    let session = SessionStatus(pid: 17, tool: "codex", profile: "personal", mode: .watched,
                               started: Date(timeIntervalSince1970: 1700000000.123987), conversation: "abc")
    var report = TokenReport()
    report.Settings.Enabled = true
    let original = TokenReport.Session(Provider: "codex", Account: "personal", Session: "ba7816bf8f01cfea414140de5dae2223",
        State: "running", Started: 1700000000123, Context: 0, Window: 0, Agents: 0, PID: 17, Tokens: 7350, Partial: true)
    report.Live = [original]
    #expect(report.reading(for: session, preview: false)?.tokenLabel?.hasSuffix("*") == true)
    for field in ["PID", "Started", "Session", "Account", "Provider"] {
        var mismatch = original
        switch field {
        case "PID": mismatch.PID = 18
        case "Started": mismatch.Started -= 2
        case "Session": mismatch.Session = ""
        case "Account": mismatch.Account = "work"
        default: mismatch.Provider = "claude"
        }
        report.Live = [mismatch]
        #expect(report.reading(for: session, preview: false) == nil)
    }
    report.Live = [original]
    report.Live[0].Tokens = nil
    #expect(report.reading(for: session, preview: false)?.tokenLabel == nil)
    report.Settings.Enabled = false
    #expect(report.reading(for: session, preview: false) == nil)
}

@MainActor @Test func fixtureSessionTotalsAndCapacityUseTheSameScope() async throws {
    let url = URL(filePath: #filePath).deletingLastPathComponent().appending(path: "../../Fixtures/sessions.json")
    let sessions = SessionsModel.preview(sessions: url, status: nil)
    await sessions.load()
    let report = TokenReport.sample(days: 7, group: "provider", provider: "", preferences: .init(Enabled: true))
    #expect(sessions.sessions.compactMap { report.reading(for: $0, preview: true)?.Tokens } == [28500, 73400])
    #expect(report.sessions(for: "codex").count == 1)
    #expect(report.sessions(for: "claude").count == 2)
    #expect(report.timeline(for: "claude").isEmpty)
    #expect(report.timeline(for: "codex").count == 2)
    #expect(report.sessions(for: "agy").isEmpty)
    #expect(report.sessions(for: "").count == 3)
}

@MainActor @Test func visibleRefreshThrottlesFailuresAndSkipsDisabledCollection() async {
    var calls = [[String]]()
    let model = UsageModel(pathDefaults: TestDefaults(), commandRunner: { args in
        calls.append(args)
        throw CocoaError(.fileReadCorruptFile)
    })
    let store = model.analytics
    let instant = Date.now
    await store.refreshVisible(model, now: instant)
    #expect(calls.isEmpty)
    store.report = .sample(days: 30, group: "provider", provider: "", preferences: .init(Enabled: true))
    store.measuredAt = instant
    for offset in [0, 59, 60, 61, 119, 120] {
        await store.refreshVisible(model, now: instant.addingTimeInterval(Double(offset)))
    }
    #expect(calls.count == 2)
    #expect(calls.allSatisfy { $0 == ["tokens", "--json", "--days", "30", "--group", "provider"] })
    store.reset()
    await store.refreshVisible(model, now: instant.addingTimeInterval(600))
    #expect(calls.count == 2)
}
