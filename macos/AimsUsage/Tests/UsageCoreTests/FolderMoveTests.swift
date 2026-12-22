import Foundation
import Testing

@testable import UsageCore

@Test func readsAFolderMoveAsTheCLIWritesIt() throws {
    let change = try FolderMove.decode(
        Data(
            #"""
            {"schemaVersion":1,"tool":"claude","conversation":"0f3c9d2e-5b7a","profile":"work","pid":4242,"from":"/src/api","to":"/src/web",
             "drops":[{"kind":"instructions","name":"CLAUDE.md","path":"/src/api/CLAUDE.md"}],
             "loads":[{"kind":"mcp","name":"docs","path":"/src/web/.mcp.json"}],
             "warnings":["Claude Code asks whether to trust the folder"],"memory":["deploy-order"],
             "resume":"cd '/src/web' && aims claude --resume 0f3c9d2e-5b7a","moved":false}
            """#.utf8))
    #expect(change == FolderMove(
        from: "/src/api", to: "/src/web",
        drops: [.init(kind: "instructions", name: "CLAUDE.md", path: "/src/api/CLAUDE.md")],
        loads: [.init(kind: "mcp", name: "docs", path: "/src/web/.mcp.json")],
        warnings: ["Claude Code asks whether to trust the folder"], memory: ["deploy-order"]))
}

@Test func quotesNotesForTheCLI() {
    #expect(FolderMove.arguments(copying: []) == [])
    #expect(FolderMove.arguments(copying: ["deploy-order", "a, b", #"say "hi""#])
        == ["--notes", #""deploy-order""#, "--notes", #""a, b""#, "--notes", #""say ""hi""""#])
}
