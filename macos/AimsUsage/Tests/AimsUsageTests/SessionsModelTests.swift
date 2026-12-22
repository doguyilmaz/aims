import Foundation
import Testing
import UsageCore

@testable import AimsUsage

private let sessionsJSON = #"""
    {"schemaVersion":1,"generatedAt":"2026-12-06T10:00:00Z","sessions":[
      {"pid":4242,"tool":"claude","profile":"personal","mode":"watched","started":"2026-12-06T09:00:00Z","state":"idle"},
      {"pid":4243,"tool":"claude","profile":"work","mode":"pinned","started":"2026-12-06T09:30:00Z"}]}
    """#

private let statusJSON = #"""
    [{"tool":"claude","title":"Claude Code","installed":true,"profiles":[
      {"name":"personal","active":true,"pinned":false,"dir":"/p","usable":true},
      {"name":"work","active":false,"pinned":false,"dir":"/w","usable":true},
      {"name":"spare","active":false,"pinned":false,"dir":"/s","usable":false,"reasons":["on hold"]}]}]
    """#

@MainActor @Test func readsSessionsAndWhereWatchedOnesCanMove() async {
    var calls: [[String]] = []
    let model = SessionsModel { arguments in
        calls.append(arguments)
        return Data((arguments.first == "status" ? statusJSON : sessionsJSON).utf8)
    }
    await model.load(accounts: true)
    #expect(model.sessions.map(\.pid) == [4242, 4243])
    #expect(calls == [["sessions", "--json"], ["status", "--json"]])
    #expect(model.targets(for: model.sessions[0]).map(\.name) == ["work", "spare"])
    #expect(model.targets(for: model.sessions[1]).isEmpty)
    await model.load()
    #expect(calls.count == 3, "the accounts are read once per opening")
}

@MainActor @Test func aSessionOnTheMoveIsLookedAtAgainSoon() async {
    var looks = 0
    let model = SessionsModel(pause: .milliseconds(1)) { arguments in
        guard arguments.first == "sessions" else { return Data(statusJSON.utf8) }
        looks += 1
        let moving = sessionsJSON.replacingOccurrences(of: #""state":"idle""#, with: #""state":"moving""#)
        return Data((looks < 3 ? moving : sessionsJSON).utf8)
    }
    let watch = Task { await model.watch() }
    for _ in 0..<500 where model.sessions.first?.state != .idle {
        try? await Task.sleep(for: .milliseconds(10))
    }
    watch.cancel()
    #expect(looks == 3 && model.sessions.first?.state == .idle)
}

@MainActor @Test func movesOnlyWatchedSessionsByPid() async {
    var calls: [[String]] = []
    let model = SessionsModel { arguments in
        calls.append(arguments)
        if arguments.first == "move" { throw CocoaError(.fileReadUnknown) }
        return Data((arguments.first == "status" ? statusJSON : sessionsJSON).utf8)
    }
    await model.load()
    await model.move(model.sessions[1], to: .account("personal"))
    #expect(!calls.contains { $0.first == "move" })
    await model.move(model.sessions[0], to: .account("work"))
    #expect(calls.contains(["move", "--session", "4242", "work"]))
    #expect(model.moveErrors[4242] != nil)
    #expect(model.moving.isEmpty)
}

private let onwardJSON = #"""
    {"tools":["codex"],"states":[
      {"id":"claude","title":"Claude Code","account":"personal","installed":true,"usable":true},
      {"id":"codex","title":"Codex","account":"work","installed":true,"usable":true},
      {"id":"grok","title":"Grok","installed":true,"usable":false,"why":"7d at 99% for 2h"},
      {"id":"kiro","title":"Kiro","installed":false,"usable":false,"why":"not installed"}]}
    """#

@MainActor @Test func aConversationMovesToAnotherToolOnTheAccountShown() async throws {
    var calls: [[String]] = []
    let movable = sessionsJSON.replacingOccurrences(of: #""state":"idle""#, with: #""state":"idle","canChangeTool":true"#)
    var reads = 0
    let model = SessionsModel(pause: .zero) { arguments in
        calls.append(arguments)
        switch arguments.first {
        case "move": return Data()
        case "status": return Data(statusJSON.utf8)
        case "failover": return Data(onwardJSON.utf8)
        default:
            reads += 1
            let state = reads < 4 ? movable : movable.replacingOccurrences(
                of: #""tool":"claude","profile":"personal""#, with: #""tool":"codex","profile":"personal""#)
            return Data(state.utf8)
        }
    }
    await model.load()
    #expect(calls.last == ["failover", "tools", "--cached", "--json"])
    let session = try #require(model.sessions.first)
    let tools = model.otherTools(for: session)
    #expect(tools.map(\.id) == ["codex", "grok"], "installed ones, without its own")
    #expect(model.otherTools(for: model.sessions[1]).isEmpty, "a pinned session stays")
    await model.move(session, to: .tool(tools[0]))
    #expect(calls.contains(["move", "--session", "4242", "codex@work"]))
    #expect(model.sessions.first?.tool == "codex" && reads == 4, "looks until the tool has changed")
}

private let folderMoveJSON = #"""
    {"from":"/src/api","to":"/src/web","drops":[],"loads":[],"warnings":[],"memory":["deploy-order","style"]}
    """#

@MainActor @Test func aFolderMoveIsPreviewedThenAskedFor() async throws {
    var moves: [[String]] = []
    let movable = sessionsJSON.replacingOccurrences(of: #""state":"idle""#, with: #""state":"idle","canChangeFolder":true"#)
    var reads = 0
    let model = SessionsModel(pause: .zero) { arguments in
        switch arguments.first {
        case "move":
            moves.append(arguments)
            return Data(folderMoveJSON.utf8)
        case "status": return Data(statusJSON.utf8)
        default:
            reads += 1
            let state = reads < 4 ? movable : reads < 6
                ? movable.replacingOccurrences(of: #""state":"idle""#, with: #""state":"moving","moving":{"to":"personal","why":"asked","dir":"/src/web"}"#)
                : movable.replacingOccurrences(of: #""state":"idle""#, with: #""state":"idle","dir":"/src/web""#)
            return Data(state.utf8)
        }
    }
    await model.load()
    let session = try #require(model.sessions.first)
    #expect(model.canChangeFolder(of: session) && !model.canChangeFolder(of: model.sessions[1]))
    let change = try #require(await model.preview(session, in: "/src/web"))
    #expect(moves == [["move", "4242", "/src/web", "--check", "--json"]])
    #expect(change.memory == ["deploy-order", "style"])
    await model.move(session, by: change, copying: ["style"])
    #expect(moves.last == ["move", "4242", "/src/web", "--json", "--notes", #""style""#])
    #expect(model.sessions.first?.dir == "/src/web" && reads == 6, "looks until the session has moved")
    #expect(model.moving.isEmpty && model.moveErrors.isEmpty)
}

@MainActor @Test func aRefusedFolderMoveSaysWhyAndAnOlderSessionIsNotAsked() async throws {
    var moves = 0
    var json = sessionsJSON
    let model = SessionsModel { arguments in
        switch arguments.first {
        case "move":
            moves += 1
            throw CocoaError(.fileReadUnknown)
        case "status": return Data(statusJSON.utf8)
        default: return Data(json.utf8)
        }
    }
    await model.load()
    #expect(await model.preview(model.sessions[0], in: "/src/web") == nil)
    #expect(moves == 0)
    json = sessionsJSON.replacingOccurrences(of: #""state":"idle""#, with: #""state":"idle","canChangeFolder":true"#)
    await model.load()
    #expect(await model.preview(model.sessions[0], in: "/src/web") == nil)
    #expect(moves == 1 && model.moveErrors[4242] != nil && model.moving.isEmpty)
}

@MainActor @Test func thePreviewChangesNothingAndReadsAsFresh() async throws {
    let dir = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
    try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
    defer { try? FileManager.default.removeItem(at: dir) }
    let sessions = dir.appendingPathComponent("sessions.json")
    try Data(sessionsJSON.utf8).write(to: sessions)
    let model = SessionsModel.preview(sessions: sessions, status: nil)
    await model.load()
    #expect(model.readOnly && model.sessions.count == 2)
    let started = try #require(model.sessions[0].started)
    #expect(abs(started.timeIntervalSinceNow + 3_600) < 60)
    await model.move(model.sessions[0], to: .account("work"))
    #expect(model.moveErrors.isEmpty)
}

@MainActor @Test func stateChipsSayWhatASessionDoes() {
    let now = Date()
    func chip(_ s: SessionStatus) -> String { SessionStateChip.label(s, now: now).0 }
    #expect(chip(.init(pid: 1, tool: "claude", profile: "a", mode: .watched, state: .running)) == "Running")
    #expect(chip(.init(pid: 1, tool: "claude", profile: "a", mode: .watched, state: .idle)) == "Idle")
    #expect(
        chip(.init(pid: 1, tool: "claude", profile: "a", mode: .watched, state: .moving, moving: .init(to: "b", why: "limit")))
            == "Moving to b")
    func moving(_ to: SessionStatus.Moving?) -> String {
        chip(.init(pid: 1, tool: "claude", profile: "a", mode: .watched, state: .moving, moving: to))
    }
    #expect(moving(nil) == "Restarting")
    #expect(moving(.init(to: "a", why: "hold")) == "Restarting")
    #expect(moving(.init(to: "a", why: "asked", dir: "/src/web")) == "Moving to web")
    #expect(moving(.init(to: "b", why: "limit", dir: "/src/web")) == "Moving to b in web")
    #expect(moving(.init(to: "a", why: "limit", tool: "codex")) == "Moving to Codex on a")
    #expect(moving(.init(to: "", why: "asked", tool: "agy")) == "Moving to Antigravity")
    #expect(chip(.init(pid: 1, tool: "claude", profile: "a", mode: .watched, state: .waiting, waiting: .init(on: "b", at: nil))) == "Waits for b")
    #expect(chip(.init(pid: 1, tool: "claude", profile: "a", mode: .watched, state: .waiting, waiting: .init(on: "a", at: nil))) == "Waits")
    #expect(chip(.init(pid: 1, tool: "claude", profile: "a", mode: .pinned)) == "Pinned")
    #expect(chip(.init(pid: 1, tool: "claude", profile: "a", mode: .unwatched)) == "Auto off")
}

@MainActor @Test func aMoveIsExplainedBeforeItIsAskedFor() throws {
    let session = SessionStatus(pid: 1, tool: "claude", profile: "a", mode: .watched)
    let account = SessionsSection.moveExplanation(session, to: .account("b"))
    #expect(account.hasPrefix("aims restarts Claude Code on b and resumes") && account.contains("not sent yet is lost"))
    let states = try OnwardTools.decode(Data(onwardJSON.utf8)).states
    let tool = SessionsSection.moveExplanation(session, to: .tool(states[1]))
    #expect(tool.hasPrefix("Claude Code ends after the current turn and Codex starts in the same folder"))
    #expect(tool.contains("so does its provider") && tool.contains("did not send is lost"))
}

@MainActor @Test func moveDoesNotTargetAReplacedOrStaleSession() async throws {
    let responses = [
        Data(sessionsJSON.utf8),
        Data(sessionsJSON.replacingOccurrences(of: "09:00:00", with: "10:00:00").utf8),
        Data("invalid".utf8)
    ]
    var index = 0
    var moves = 0
    let model = SessionsModel { args in
        if args.first == "move" { moves += 1 }
        if args.first == "status" { return Data(statusJSON.utf8) }
        defer { index += 1 }
        return responses[min(index, responses.count - 1)]
    }
    await model.load()
    let previous = try #require(model.sessions.first)
    await model.load()
    await model.move(previous, to: .account("work"))
    let current = try #require(model.sessions.first)
    await model.load()
    await model.move(current, to: .account("work"))
    #expect(moves == 0)
}
