import Foundation
import Testing
import UsageCore

@testable import AimsUsage

@Test @MainActor func accountsLoadMeterStatusAndAdoptTheNativeLogin() async {
    var calls: [[String]] = []
    var adopted = false
    let model = AccountsModel { arguments in
        calls.append(arguments)
        switch arguments {
        case ["status", "--json", "--meters"]:
            let profiles = adopted
                ? #"[{"name":"personal","active":true,"pinned":false,"existing":true,"dir":"/native/grok","loggedIn":true,"usable":true}]"#
                : "[]"
            return Data("""
                [{"tool":"grok","title":"Grok","kind":"meter","installed":true,
                  "capabilities":["login","logout","remove","use","hold"],"profiles":\(profiles)}]
                """.utf8)
        case ["add", "grok", "personal", "--existing"]:
            adopted = true
            return Data()
        case ["failover", "threshold", "--json"]:
            return Data(#"{"5h":95,"7d":95}"#.utf8)
        default:
            Issue.record("Unexpected command \(arguments)")
            throw CocoaError(.featureUnsupported)
        }
    }
    await model.load()
    #expect(model.tools.first.map { AccountCapabilities($0).canKeepNativeLogin } == true)
    #expect(await model.adopt("grok", "personal"))
    #expect(model.tools.first?.profiles.first?.existing == true)
    #expect(model.tools.first.map { AccountCapabilities($0).hasNativeAccount } == false)
    #expect(calls == [
        ["status", "--json", "--meters"], ["failover", "threshold", "--json"],
        ["add", "grok", "personal", "--existing"], ["status", "--json", "--meters"], ["failover", "threshold", "--json"],
    ])
}

@Test @MainActor func accountsFallBackWhenAnOlderCLIRejectsMeters() async {
    var calls: [[String]] = []
    let model = AccountsModel { arguments in
        calls.append(arguments)
        switch arguments {
        case ["status", "--json", "--meters"]:
            throw UsageError.commandFailed(2, message: "unknown flag: --meters")
        case ["status", "--json"]:
            return Data(#"[{"tool":"claude","title":"Claude Code","installed":true,"profiles":null}]"#.utf8)
        case ["failover", "threshold", "--json"]:
            return Data(#"{"5h":95,"7d":95}"#.utf8)
        default:
            Issue.record("Unexpected command \(arguments)")
            throw CocoaError(.featureUnsupported)
        }
    }
    await model.load()
    #expect(model.error == nil && model.loaded)
    #expect(model.tools.map(\.id) == ["claude"])
    #expect(calls == [["status", "--json", "--meters"], ["status", "--json"], ["failover", "threshold", "--json"]])
}

@Test @MainActor func accountsReportOtherStatusFailures() async {
    var calls: [[String]] = []
    let model = AccountsModel { arguments in
        calls.append(arguments)
        throw UsageError.commandFailed(1, message: "Could not read meter profiles")
    }
    await model.load()
    #expect(model.error == "Could not read meter profiles")
    #expect(calls == [["status", "--json", "--meters"]])
}

@Test @MainActor func openCodeLogsOutInTerminalAndGrokInTheBackground() async {
    var ran: [[String]] = []
    var opened: [[String]] = []
    let model = AccountsModel(
        terminalCommand: { arguments in
            opened.append(arguments)
            throw CocoaError(.featureUnsupported)
        },
        run: { arguments in
            ran.append(arguments)
            return Data("[]".utf8)
        })
    await model.logout("opencode", "work")
    await model.logout("grok", "work")
    #expect(opened == [["logout", "opencode", "work"]])
    #expect(ran.contains(["logout", "grok", "work"]) && !ran.contains(["logout", "opencode", "work"]))
}

@Test @MainActor func toolsToGoOnInAreChosenInOrderAndTurnedOff() async throws {
    var calls: [[String]] = []
    var chosen: [String] = []
    var turnedOff = 0
    let model = AccountsModel { arguments in
        calls.append(arguments)
        if arguments != AccountCommand.onwardTools {
            if arguments.last == "--off" { turnedOff += 1 }
            if turnedOff == 1 { throw UsageError.commandFailed(1, message: "Could not save") }
            chosen = arguments.filter { ["codex", "grok"].contains($0) }
            return Data()
        }
        let list = chosen.map { "\"\($0)\"" }.joined(separator: ",")
        return Data(#"{"tools":[\#(list)],"states":[{"id":"codex","title":"Codex","installed":true,"usable":true}]}"#.utf8)
    }
    await model.loadOnwardTools()
    #expect(model.onward?.tools == [])
    await model.setOnwardTools(["grok", "codex"])
    #expect(model.onward?.tools == ["grok", "codex"])
    #expect(calls.contains(["failover", "tools", "grok", "codex", "--cached"]))
    await model.setOnwardTools([])
    #expect(model.onward?.tools == ["grok", "codex"] && model.changeErrors[AccountsModel.onwardTools] == "Could not save")
    await model.setOnwardTools([])
    #expect(model.onward?.tools == [] && model.changeErrors.isEmpty && model.changing.isEmpty)
}

@Test @MainActor func toolsToGoOnInAreHiddenWithAnOlderCLI() async {
    let model = AccountsModel { _ in throw UsageError.commandFailed(1, message: #"unknown tool "tools""#) }
    await model.loadOnwardTools()
    #expect(model.onward == nil && model.error == nil)
}
