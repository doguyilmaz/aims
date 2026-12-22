import Foundation
import Testing

@testable import UsageCore

@Test func readsSessionsAsTheCLIWritesThem() throws {
    // Go writes local offsets and up to nine fractional digits.
    let report = try SessionsReport.decode(
        Data(
            #"""
            {"schemaVersion":1,"generatedAt":"2026-12-06T10:00:00.123456789Z","sessions":[
              {"pid":4242,"tool":"claude","profile":"work","mode":"watched","dir":"/Users/me/src/aims","started":"2026-12-06T10:00:00.5+03:00",
               "lastActivity":"2026-12-06T12:57:00+03:00","state":"waiting","stateSince":"2026-12-06T12:50:00+03:00",
               "waiting":{"on":"personal","at":"2026-12-06T11:05:00Z"},"conversation":"0f3c9d2e-5b7a"},
              {"pid":4243,"tool":"codex","profile":"personal","mode":"watched","started":"2026-12-06T09:00:00Z","state":"moving","moving":{"to":"work","why":"asked","dir":"/Users/me/src/web"},"conversation":"019a-6f2b","canChangeFolder":true},
              {"pid":4244,"tool":"claude","profile":"home","mode":"pinned","started":"2026-12-06T09:30:00Z"},
              {"pid":4245,"tool":"claude","profile":"home","mode":"watched","state":"moving","moving":{"to":"","why":"limit","tool":"grok"},"canChangeTool":true}]}
            """#.utf8))
    #expect(report.sessions.map(\.pid) == [4242, 4243, 4244, 4245])
    let waiting = report.sessions[0]
    #expect(waiting.isWatched && waiting.state == .waiting && waiting.waiting?.on == "personal")
    #expect(waiting.started != nil && waiting.lastActivity != nil && waiting.waiting?.at != nil)
    #expect(waiting.resumeCommand == "cd '/Users/me/src/aims' && aims claude --resume 0f3c9d2e-5b7a")
    #expect(!waiting.canChangeFolder)
    let moving = report.sessions[1]
    #expect(moving.state == .moving && moving.moving == .init(to: "work", why: "asked", dir: "/Users/me/src/web"))
    #expect(moving.canChangeFolder)
    #expect(moving.resumeCommand == "aims codex resume 019a-6f2b")
    let pinned = report.sessions[2]
    #expect(pinned.mode == .pinned && !pinned.isWatched && pinned.state == nil && pinned.resumeCommand == nil)
    let leaving = report.sessions[3]
    #expect(leaving.moving == .init(to: "", why: "limit", tool: "grok") && leaving.canChangeTool && !moving.canChangeTool)
    #expect(leaving.shifted(by: 60).canChangeTool)
}

@Test func toleratesMissingAndUnknownFields() throws {
    let report = try SessionsReport.decode(
        Data(
            #"""
            {"sessions":[{"pid":1},{"tool":"claude"},{"pid":2,"tool":"grok","mode":"someday","state":"sleeping","started":"not a date","waiting":7,"extra":true}]}
            """#.utf8))
    #expect(report.generatedAt == nil)
    #expect(report.sessions.map(\.pid) == [1, 2])
    #expect(report.sessions[0].mode == .unwatched && report.sessions[0].tool.isEmpty && report.sessions[0].state == nil)
    let odd = report.sessions[1]
    #expect(odd.mode == .other("someday") && odd.state == .other("sleeping") && odd.started == nil && odd.waiting == nil)
    #expect(odd.resumeCommand == nil)
    #expect(try SessionsReport.decode(Data("{}".utf8)).sessions.isEmpty)
}

@Test func copiesOnlyResumeCommandsSafeToPaste() {
    func session(_ id: String, in dir: String? = nil) -> SessionStatus {
        SessionStatus(pid: 1, tool: "claude", profile: "work", mode: .watched, dir: dir, conversation: id)
    }
    #expect(session("abc-123_x.y").resumeCommand == "aims claude --resume abc-123_x.y")
    #expect(session("a", in: "/src/it's $(x)").resumeCommand == #"cd '/src/it'\''s $(x)' && aims claude --resume a"#)
    for unsafe in ["~/src/web", "relative", "/src/a\nrm", "/src/a\u{1B}[201~"] {
        #expect(session("a", in: unsafe).resumeCommand == "aims claude --resume a")
    }
    for bad in ["", "-rf", "a b", "a;rm", "$(x)", "é"] {
        #expect(session(bad).resumeCommand == nil)
    }
}

@Test func describesFoldersAndTimesLikeTheCLI() {
    #expect(SessionStatus.abbreviatedPath("/Users/me/src/aims", home: "/Users/me") == "~/src/aims")
    #expect(SessionStatus.abbreviatedPath("/Users/me", home: "/Users/me/") == "~")
    #expect(SessionStatus.abbreviatedPath("/Users/meet/x", home: "/Users/me") == "/Users/meet/x")
    #expect(SessionStatus.duration(10) == "now")
    #expect(SessionStatus.duration(3 * 60) == "3m")
    #expect(SessionStatus.duration(2 * 3_600) == "2h")
    #expect(SessionStatus.duration(90 * 60) == "1h30m")
    #expect(SessionStatus.duration(3 * 86_400) == "3d")
    let now = Date(timeIntervalSince1970: 1_000_000)
    let s = SessionStatus(
        pid: 1, tool: "claude", profile: "work", mode: .watched, started: now.addingTimeInterval(-7_200),
        lastActivity: now.addingTimeInterval(-180))
    #expect(s.timing(now: now) == "started 2h · active 3m ago")
    let fresh = SessionStatus(pid: 1, tool: "claude", profile: "work", mode: .watched, started: now, lastActivity: now)
    #expect(fresh.timing(now: now) == "started now")
}

@Test func thePreviewFixtureShowsSessionsInDifferentStates() throws {
    let fixture = URL(fileURLWithPath: #filePath).deletingLastPathComponent()
        .appendingPathComponent("../../Fixtures/sessions.json")
    let report = try SessionsReport.decode(Data(contentsOf: fixture))
    #expect(report.sessions.count >= 2)
    #expect(Set(report.sessions.map { "\($0.mode)/\(String(describing: $0.state))" }).count == report.sessions.count)
    let now = Date()
    let rebased = report.rebased(to: now)
    #expect(rebased.generatedAt == now)
    #expect(rebased.sessions.allSatisfy { ($0.started ?? .distantPast) <= now && ($0.started ?? .distantPast) > now.addingTimeInterval(-86_400) })
    #expect(rebased.sessions.compactMap(\.waiting?.at).allSatisfy { $0 > now })
}
