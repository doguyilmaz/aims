import Foundation
import UsageCore

struct DoctorReport: Decodable {
    let schemaVersion: String
    let checks: [Check]
    let profileCount: Int?

    var needsAttention: Bool { checks.contains { $0.status.needsAttention } }
    var installedTools: [ToolAccounts] { checks.compactMap(\.tool).filter(\.installed) }

    func check(_ id: String) -> Check? { checks.first { $0.id == id } }

    func showsSetup(skipped: Bool, isPreview: Bool) -> Bool { profileCount == 0 && !skipped && !isPreview }

    struct Check: Decodable {
        let id: String
        let status: Status
        let message: String
        let command: String?
        let tool: ToolAccounts?

        var action: Action? {
            guard let command, command != "aims app install" else { return nil }
            let words = command.split(whereSeparator: \.isWhitespace).map(String.init)
            guard words.first == "aims", words.count > 1 else { return nil }
            let arguments = Array(words.dropFirst())
            switch arguments {
            case ["setup", "--shell"]:
                return .background(arguments + ["--no-skill", "--no-mcp"])
            case ["keepalive", "on"], ["doctor", "--fix"]:
                return .background(arguments)
            default:
                return .terminal(arguments)
            }
        }
    }

    enum Action: Hashable {
        case background([String])
        case terminal([String])
    }

    enum Status: String, Decodable {
        case ok, info, warn, fail

        init(from decoder: any Decoder) throws {
            let container = try decoder.singleValueContainer()
            let value = try container.decode(String.self)
            if let status = Self(rawValue: value) {
                self = status
            } else if value == "problem" {
                self = .fail
            } else {
                throw DecodingError.dataCorruptedError(in: container, debugDescription: "Unknown doctor status: \(value)")
            }
        }

        var needsAttention: Bool { self == .warn || self == .fail }
    }
}
