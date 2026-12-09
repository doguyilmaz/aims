import AppKit
import UsageCore

struct AccountTerminalCommand {
    let executable: URL
    let arguments: [String]
    let configHome: String
    let additionalPaths: String

    func shellCommand() throws -> String {
        let environment = try UsageEnvironment.make(
            base: ProcessInfo.processInfo.environment, homeDirectory: FileManager.default.homeDirectoryForCurrentUser.path,
            aimsHome: configHome, additionalPaths: additionalPaths)
        let home = environment["AIMS_HOME"].map { "AIMS_HOME=" + Self.quote($0) } ?? "-u AIMS_HOME"
        let path = Self.quote(environment["PATH"] ?? "")
        let command = ([executable.path] + arguments).map(Self.quote).joined(separator: " ")
        return "/usr/bin/env \(home) PATH=\(path) AIMS_NO_UPDATE_CHECK=1 \(command)"
    }

    func copy() throws {
        let command = try shellCommand()
        NSPasteboard.general.clearContents()
        NSPasteboard.general.setString(command, forType: .string)
    }

    @discardableResult func open() async throws -> URL {
        let workspace = NSWorkspace.shared
        guard let terminal = workspace.urlForApplication(withBundleIdentifier: "com.apple.Terminal") else {
            throw CocoaError(.fileNoSuchFile, userInfo: [NSLocalizedDescriptionKey: "Terminal could not be found."])
        }

        let command = try shellCommand()
        let files = FileManager.default
        let directory = files.temporaryDirectory.appendingPathComponent(UUID().uuidString, isDirectory: true)
        try files.createDirectory(at: directory, withIntermediateDirectories: false, attributes: [.posixPermissions: 0o700])
        let script = directory.appendingPathComponent("Aims.command")
        do {
            let contents = """
                #!/bin/sh
                trap '/bin/rm -f -- "$0"; /bin/rmdir -- "${0%/*}"' EXIT
                trap 'exit 1' HUP INT TERM
                \(command)

                """
            guard files.createFile(
                atPath: script.path, contents: Data(contents.utf8), attributes: [.posixPermissions: 0o700])
            else { throw CocoaError(.fileWriteUnknown) }
            _ = try await workspace.open([script], withApplicationAt: terminal, configuration: .init())
        } catch {
            try? files.removeItem(at: directory)
            throw error
        }
        return script
    }

    static func waitForExit(_ script: URL) async throws {
        while FileManager.default.fileExists(atPath: script.path) {
            try await Task.sleep(for: .seconds(1))
        }
    }

    private static func quote(_ value: String) -> String {
        "'" + value.replacingOccurrences(of: "'", with: "'\\''") + "'"
    }
}
