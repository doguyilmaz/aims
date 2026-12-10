import Foundation
import Testing

@testable import AimsUsage

@MainActor @Test func capturesOutputWithoutPipeDeadlock() async throws {
    let command = UsageCommand()
    let data = try await command.run(
        executable: URL(fileURLWithPath: "/usr/bin/printf"), arguments: ["%s", "fixture output"])
    #expect(String(decoding: data, as: UTF8.self) == "fixture output")
}

@MainActor @Test func cancellationStopsTheOwnedProcess() async throws {
    let command = UsageCommand()
    let task = Task { try await command.run(executable: URL(fileURLWithPath: "/bin/sleep"), arguments: ["30"]) }
    // Yield lets the main actor start the command; cancellation is valid before
    // or after launch, and must always complete without waiting for the sleep.
    await Task.yield()
    task.cancel()
    await #expect(throws: CancellationError.self) { try await task.value }
}

@MainActor @Test func selectedDataFolderReachesTheOwnedCLI() async throws {
    let data = try await UsageCommand().run(
        executable: URL(fileURLWithPath: "/usr/bin/printenv"), arguments: ["AIMS_HOME"],
        configHome: "/fixture/work-aims")
    #expect(
        String(decoding: data, as: UTF8.self).trimmingCharacters(in: .whitespacesAndNewlines) == "/fixture/work-aims")
}

@MainActor @Test func aFailureCarriesWhatTheCLISaidWhenAsked() async throws {
    let script = ["-c", "echo 'aims: no claude profile \"nobody\"' >&2; exit 1"]
    do {
        _ = try await UsageCommand(reportsErrors: true).run(executable: URL(fileURLWithPath: "/bin/sh"), arguments: script)
        Issue.record("the command should fail")
    } catch {
        #expect(error.localizedDescription == #"no claude profile "nobody""#)
    }
    do {
        _ = try await UsageCommand().run(executable: URL(fileURLWithPath: "/bin/sh"), arguments: script)
        Issue.record("the command should fail")
    } catch {
        #expect(error.localizedDescription.hasPrefix("aims exited with status 1"))
    }
}


@MainActor @Test func failedUpdaterCapturesStandardOutputAndError() async throws {
    let arguments = ["-c", "printf 'Downloading\\n'; printf 'Could not write file\\n' >&2; exit 1"]
    do {
        _ = try await UsageCommand(combinesOutput: true).run(
            executable: URL(fileURLWithPath: "/bin/sh"), arguments: arguments)
        Issue.record("The fixture updater should fail")
    } catch {
        #expect(error.localizedDescription == "Downloading\nCould not write file")
    }
}
